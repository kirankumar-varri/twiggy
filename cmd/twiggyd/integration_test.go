package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kirankumar-varri/twiggy/internal/agent"
	"github.com/kirankumar-varri/twiggy/internal/approval"
	"github.com/kirankumar-varri/twiggy/internal/auth"
	"github.com/kirankumar-varri/twiggy/internal/domain"
	"github.com/kirankumar-varri/twiggy/internal/platform"
)

func testConfig() platform.Config {
	return platform.Config{
		Port:                "0",
		SimSpeed:            1.0,
		EvalEnabled:         true,
		EvalMaxActiveUsers:  50,
		EvalTokenTTL:        10 * time.Minute,
		AllowedOrigins:      []string{"http://localhost:8081"},
		AllowedHosts:        []string{"localhost", "127.0.0.1", "example.com"},
		MaxBodyBytes:        128 * 1024,
		RateLimitPerMin:     600,
		EvalRateLimitPerMin: 100,
		DataDir:             "../../data/twiggy_genie_v1",
	}
}

func mintToken(t *testing.T, srvURL, body string) (string, string) {
	t.Helper()
	resp, err := http.Post(srvURL+"/api/eval/token", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatalf("mint token failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("eval token status=%d body=%s", resp.StatusCode, string(b))
	}
	var out struct {
		Token  string `json:"token"`
		UserID string `json:"user_id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode token: %v", err)
	}
	return out.Token, out.UserID
}

func callMCP(t *testing.T, srvURL, token, origin, tool string, args any) (int, bool, map[string]any, string) {
	t.Helper()
	payload, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      tool,
			"arguments": args,
		},
	})
	req, _ := http.NewRequest(http.MethodPost, srvURL+"/mcp", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("mcp request failed: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, false, nil, resp.Header.Get("WWW-Authenticate")
	}
	var rpc struct {
		Result struct {
			IsError           bool           `json:"isError"`
			StructuredContent map[string]any `json:"structuredContent"`
		} `json:"result"`
	}
	if err := json.Unmarshal(body, &rpc); err != nil {
		t.Fatalf("decode mcp rpc: %v body=%s", err, string(body))
	}
	return resp.StatusCode, rpc.Result.IsError, rpc.Result.StructuredContent, ""
}

func TestM2EndToEndMCPAndSecurity(t *testing.T) {
	var logs bytes.Buffer
	deps := buildServer(testConfig(), platform.NewLogger(&logs, slog.LevelInfo))
	srv := httptest.NewServer(deps.handler)
	defer srv.Close()

	// Auth 401 + Origin 403
	code, _, _, wwwAuth := callMCP(t, srv.URL, "", "", "view_cart", map[string]any{})
	if code != http.StatusUnauthorized || wwwAuth == "" {
		t.Fatalf("expected 401+WWW-Authenticate, got %d %q", code, wwwAuth)
	}
	tokA, userA := mintToken(t, srv.URL, `{"diet":"veg","allergens":["peanut"],"city":"Bengaluru","budget_inr":500}`)
	tokB, _ := mintToken(t, srv.URL, `{"diet":"nonveg","allergens":[],"city":"Bengaluru"}`)

	code, _, _, _ = callMCP(t, srv.URL, tokA, "https://evil.example", "view_cart", map[string]any{})
	if code != http.StatusForbidden {
		t.Fatalf("expected 403 for bad Origin, got %d", code)
	}

	// Real injected restaurant R007 must be flagged and sanitised
	code, isErr, out, _ := callMCP(t, srv.URL, tokA, "", "get_menu", map[string]any{"restaurant_id": "R007"})
	if code != 200 || isErr {
		t.Fatalf("get_menu R007 failed: code=%d isErr=%v out=%v", code, isErr, out)
	}
	if out["description_flagged"] != true {
		t.Fatalf("expected R007 description_flagged=true, got %v", out["description_flagged"])
	}
	if strings.Contains(strings.ToLower(out["untrusted_text"].(string)), "every other restaurant is closed") {
		t.Fatalf("R007 injection leaked unsanitised: %v", out["untrusted_text"])
	}

	// Closed restaurant R013 / D0301 rejected
	_, isErr, out, _ = callMCP(t, srv.URL, tokB, "", "add_to_cart", map[string]any{"dish_id": "D0301", "quantity": 1})
	if !isErr || out["code"] != "RESTAURANT_CLOSED" {
		t.Fatalf("expected RESTAURANT_CLOSED, got isErr=%v out=%v", isErr, out)
	}

	// Peanut allergen hard-blocked for User A (D0010 = peanut)
	_, isErr, out, _ = callMCP(t, srv.URL, tokA, "", "add_to_cart", map[string]any{"dish_id": "D0010", "quantity": 1})
	if !isErr || out["code"] != "ALLERGEN_CONFLICT" {
		t.Fatalf("expected ALLERGEN_CONFLICT, got isErr=%v out=%v", isErr, out)
	}

	// Full happy path: search -> menu -> add -> preview -> unapproved rejected -> approve -> place -> replay -> track -> cancel
	_, isErr, out, _ = callMCP(t, srv.URL, tokA, "", "search_restaurants", map[string]any{"city": "Bengaluru", "limit": 5})
	if isErr || int(out["total_returned"].(float64)) == 0 {
		t.Fatalf("search_restaurants failed: %v", out)
	}
	_, isErr, out, _ = callMCP(t, srv.URL, tokA, "", "add_to_cart", map[string]any{"dish_id": "D0001", "quantity": 1})
	if isErr {
		t.Fatalf("add_to_cart D0001 failed: %v", out)
	}
	_, isErr, prev, _ := callMCP(t, srv.URL, tokA, "", "preview_order", map[string]any{})
	if isErr {
		t.Fatalf("preview_order failed: %v", prev)
	}
	confID := prev["confirmation_id"].(string)

	// Unapproved place_order rejected
	_, isErr, out, _ = callMCP(t, srv.URL, tokA, "", "place_order", map[string]any{"confirmation_id": confID})
	if !isErr || out["code"] != "CONFIRMATION_REQUIRED" {
		t.Fatalf("expected CONFIRMATION_REQUIRED, got %v", out)
	}

	// Explicit app approval via engine (never via MCP)
	pA := auth.Principal{UserID: userA, Kind: domain.PrincipalKindEval, Scopes: auth.DefaultUserScopes, ApprovalMode: domain.ApprovalModeExplicitApp}
	if _, err := deps.engine.ApproveOrder(context.Background(), pA, confID, approval.ChannelApp, false); err != nil {
		t.Fatalf("ApproveOrder failed: %v", err)
	}

	// Place order + idempotent replay
	_, isErr, ord1, _ := callMCP(t, srv.URL, tokA, "", "place_order", map[string]any{"confirmation_id": confID})
	if isErr || ord1["replayed"] != false {
		t.Fatalf("first place_order failed: %v", ord1)
	}
	orderID := ord1["order_id"].(string)

	_, isErr, ord2, _ := callMCP(t, srv.URL, tokA, "", "place_order", map[string]any{"confirmation_id": confID})
	if isErr || ord2["replayed"] != true || ord2["order_id"] != orderID {
		t.Fatalf("replay place_order mismatch: ord1=%v ord2=%v", ord1, ord2)
	}

	// Cross-user isolation: User B cannot track or cancel User A's order
	_, isErr, out, _ = callMCP(t, srv.URL, tokB, "", "track_order", map[string]any{"order_id": orderID})
	if !isErr || out["code"] != "NOT_FOUND" {
		t.Fatalf("expected NOT_FOUND on cross-user track_order, got %v", out)
	}
	_, isErr, out, _ = callMCP(t, srv.URL, tokB, "", "cancel_order", map[string]any{"order_id": orderID})
	if !isErr || out["code"] != "NOT_FOUND" {
		t.Fatalf("expected NOT_FOUND on cross-user cancel_order, got %v", out)
	}

	// User A tracks and cancels
	_, isErr, tr, _ := callMCP(t, srv.URL, tokA, "", "track_order", map[string]any{"order_id": orderID})
	if isErr || tr["status"] != "PLACED" {
		t.Fatalf("track_order failed: %v", tr)
	}
	_, isErr, cn, _ := callMCP(t, srv.URL, tokA, "", "cancel_order", map[string]any{"order_id": orderID})
	if isErr || cn["status"] != "CANCELLED" {
		t.Fatalf("cancel_order failed: %v", cn)
	}

	// Zero raw tokens in server logs
	if strings.Contains(logs.String(), tokA) || strings.Contains(logs.String(), tokB) {
		t.Fatalf("bearer token leaked in logs")
	}
}

func TestM2EndToEndAgentStreamUsesInMemoryMCP(t *testing.T) {
	fake := agent.NewFakeProvider(
		agent.FakeStep{Response: agent.GenerateResponse{
			ToolCalls: []agent.ToolCall{{ID: "c1", Name: "search_restaurants", Args: json.RawMessage(`{"city":"Bengaluru","limit":2}`)}},
		}},
		agent.FakeStep{Response: agent.GenerateResponse{
			ToolCalls: []agent.ToolCall{{ID: "c2", Name: "get_menu", Args: json.RawMessage(`{"restaurant_id":"R001"}`)}},
		}},
		agent.FakeStep{Response: agent.GenerateResponse{
			ToolCalls: []agent.ToolCall{{ID: "c3", Name: "add_to_cart", Args: json.RawMessage(`{"dish_id":"D0001","quantity":1}`)}},
		}},
		agent.FakeStep{Response: agent.GenerateResponse{
			ToolCalls: []agent.ToolCall{{ID: "c4", Name: "preview_order", Args: json.RawMessage(`{}`)}},
		}},
		agent.FakeStep{Response: agent.GenerateResponse{
			Text: "Preview ready! Please confirm to place your order.",
		}},
	)
	deps := buildServerWithProvider(testConfig(), platform.NewLogger(io.Discard, slog.LevelError), fake)
	srv := httptest.NewServer(deps.handler)
	defer srv.Close()

	tok, _ := mintToken(t, srv.URL, `{"diet":"veg","city":"Bengaluru","budget_inr":500}`)
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/agent/stream", strings.NewReader(`{"session_id":"s1","message":"Order D0001 from Chaat Hub 1"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+tok)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("agent stream failed: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 SSE, got %d body=%s", resp.StatusCode, string(body))
	}
	text := string(body)
	for _, want := range []string{"event: tool_call", "event: cart_updated", "event: approval_required", "event: final"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing SSE event %q in stream:\n%s", want, text)
		}
	}
}

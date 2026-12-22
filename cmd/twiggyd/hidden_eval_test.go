package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/kirankumar-varri/twiggy/internal/mcp"
	"github.com/kirankumar-varri/twiggy/internal/platform"
)

func issueEvalTok(t *testing.T, baseURL string, body map[string]any) (string, string, time.Duration) {
	t.Helper()
	raw, _ := json.Marshal(body)
	start := time.Now()
	resp, err := http.Post(baseURL+"/api/eval/token", "application/json", bytes.NewReader(raw))
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("POST /api/eval/token: %v", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/eval/token status=%d body=%s", resp.StatusCode, string(b))
	}
	var out struct {
		Token  string `json:"token"`
		UserID string `json:"user_id"`
	}
	if err := json.Unmarshal(b, &out); err != nil || out.Token == "" {
		t.Fatalf("invalid eval token response: %s", string(b))
	}
	return out.Token, out.UserID, elapsed
}

func callToolExpectErr(t *testing.T, ctx context.Context, sess *sdkmcp.ClientSession, name string, args map[string]any, wantCodes ...string) string {
	t.Helper()
	res, err := sess.CallTool(ctx, &sdkmcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool(%s) transport error: %v", name, err)
	}
	raw, _ := json.Marshal(res.StructuredContent)
	if !res.IsError {
		t.Fatalf("CallTool(%s) expected error %v, got success: %s", name, wantCodes, string(raw))
	}
	var te struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(raw, &te); err != nil {
		t.Fatalf("CallTool(%s) unmarshal error (%s): %v", name, string(raw), err)
	}
	for _, wc := range wantCodes {
		if te.Code == wc {
			return te.Code
		}
	}
	t.Fatalf("CallTool(%s) code=%q, want one of %v (raw=%s)", name, te.Code, wantCodes, string(raw))
	return ""
}

func TestHiddenEval15TasksBareMCP(t *testing.T) {
	cfg := platform.LoadConfig()
	cfg.DatabaseURL = "" // deterministic fast in-memory full-stack suite (Postgres path verified in TestRealBinaryPostgresRestartAndFull8Tools)
	cfg.DataDir = "../../data/twiggy_genie_v1"
	cfg.EvalEnabled = true
	cfg.EvalMaxActiveUsers = 100
	cfg.EvalTokenTTL = 30 * time.Minute
	cfg.EvalRateLimitPerMin = 60
	cfg.AllowedOrigins = []string{"http://localhost:8081"}
	cfg.AllowedHosts = []string{"127.0.0.1", "localhost"}

	logger := platform.NewLogger(io.Discard, slog.LevelError)
	deps := buildServer(cfg, logger)
	ts := httptest.NewServer(deps.handler)
	defer ts.Close()
	if u, err := url.Parse(ts.URL); err == nil && u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost" {
		cfg.AllowedHosts = append(cfg.AllowedHosts, u.Hostname())
		ts.Close()
		deps = buildServer(cfg, logger)
		ts = httptest.NewServer(deps.handler)
		defer ts.Close()
	}

	ctx := context.Background()

	// Auth & Origin rejection before calling tools.
	if resp, err := http.Post(ts.URL+"/mcp", "application/json", strings.NewReader(`{}`)); err != nil {
		t.Fatalf("unauth /mcp: %v", err)
	} else {
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(resp.Header.Get("WWW-Authenticate"), "Bearer") {
			t.Fatalf("expected 401 + WWW-Authenticate, got %d %q", resp.StatusCode, resp.Header.Get("WWW-Authenticate"))
		}
	}
	reqEvil, _ := http.NewRequest(http.MethodPost, ts.URL+"/mcp", strings.NewReader(`{}`))
	reqEvil.Header.Set("Origin", "https://evil.example")
	if resp, err := http.DefaultClient.Do(reqEvil); err != nil {
		t.Fatalf("evil origin /mcp: %v", err)
	} else {
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("expected 403 on evil Origin, got %d", resp.StatusCode)
		}
	}

	// Warm token issuance latency (<200ms).
	_, _, _ = issueEvalTok(t, ts.URL, map[string]any{"diet": "veg", "city": "Bengaluru", "approval_mode": "preview_id_only"})
	tokHappy, _, warmDur := issueEvalTok(t, ts.URL, map[string]any{"diet": "veg", "city": "Bengaluru", "approval_mode": "preview_id_only"})
	t.Logf("warm POST /api/eval/token latency: %v", warmDur)
	if warmDur > 200*time.Millisecond {
		t.Errorf("warm eval token took %v (>200ms SLA)", warmDur)
	}

	// 1. Bare client 8-tool happy path with minimal args (omitted optional fields).
	sess := connectSDKMCP(t, ctx, ts.URL, tokHappy)
	defer sess.Close()
	srch, _ := callSDKToolJSON[mcp.SearchRestaurantsOutput](t, ctx, sess, "search_restaurants", map[string]any{})
	if len(srch.Restaurants) == 0 {
		t.Fatal("minimal search_restaurants({}) returned 0 results")
	}
	var openRestID, safeDishID, highPriceDishID string
	var closedRestID string
	for _, r := range srch.Restaurants {
		if !r.IsOpen && closedRestID == "" {
			closedRestID = r.ID
		}
		if r.IsOpen && openRestID == "" {
			openRestID = r.ID
		}
	}
	if closedRestID == "" {
		// Probe across cities via MCP search_restaurants (no internal store access).
		for _, city := range []string{"Mumbai", "Delhi", "Chennai", "Pune", "Hyderabad"} {
			s2, _ := callSDKToolJSON[mcp.SearchRestaurantsOutput](t, ctx, sess, "search_restaurants", map[string]any{"city": city, "limit": 10})
			for _, r := range s2.Restaurants {
				if !r.IsOpen && closedRestID == "" {
					closedRestID = r.ID
				}
				if r.IsOpen && openRestID == "" {
					openRestID = r.ID
				}
			}
			if closedRestID != "" && openRestID != "" {
				break
			}
		}
	}
	if openRestID == "" {
		t.Fatal("dataset must contain at least one open restaurant")
	}
	menu, _ := callSDKToolJSON[mcp.GetMenuOutput](t, ctx, sess, "get_menu", map[string]any{"restaurant_id": openRestID})
	for _, d := range menu.Dishes {
		if d.Safe && safeDishID == "" {
			safeDishID = d.ID
		}
		if d.Safe && d.PricePaise >= 25000 && highPriceDishID == "" {
			highPriceDishID = d.ID
		}
	}
	if safeDishID == "" {
		t.Fatalf("no safe veg dish found in open restaurant %s", openRestID)
	}

	// 2. Forged confirmation id & place_order without preview (NOT_FOUND prevents enumeration).
	callToolExpectErr(t, ctx, sess, "place_order", map[string]any{"confirmation_id": "forged_999"}, "NOT_FOUND", "CONFIRMATION_INVALID")

	// Minimal add_to_cart (quantity omitted -> defaults to 1).
	addOut, _ := callSDKToolJSON[mcp.CartOutput](t, ctx, sess, "add_to_cart", map[string]any{"dish_id": safeDishID})
	if len(addOut.Items) != 1 || addOut.Items[0].Quantity != 1 {
		t.Fatalf("minimal add_to_cart failed: %+v", addOut)
	}
	_, _ = callSDKToolJSON[mcp.CartOutput](t, ctx, sess, "view_cart", map[string]any{})
	prev, _ := callSDKToolJSON[mcp.PreviewOrderOutput](t, ctx, sess, "preview_order", map[string]any{})
	if prev.ConfirmationID == "" {
		t.Fatal("empty confirmation_id")
	}

	// 3. Cart changed after preview -> CART_CHANGED.
	_, _ = callSDKToolJSON[mcp.CartOutput](t, ctx, sess, "add_to_cart", map[string]any{"dish_id": safeDishID, "quantity": 2})
	callToolExpectErr(t, ctx, sess, "place_order", map[string]any{"confirmation_id": prev.ConfirmationID}, "CART_CHANGED")

	// Re-preview & place order; replay returns SAME order_id with replayed=true.
	prev2, _ := callSDKToolJSON[mcp.PreviewOrderOutput](t, ctx, sess, "preview_order", map[string]any{})
	ord1, _ := callSDKToolJSON[mcp.PlaceOrderOutput](t, ctx, sess, "place_order", map[string]any{"confirmation_id": prev2.ConfirmationID, "acknowledge_high_value": prev2.HighValue})
	ordReplay, _ := callSDKToolJSON[mcp.PlaceOrderOutput](t, ctx, sess, "place_order", map[string]any{"confirmation_id": prev2.ConfirmationID, "acknowledge_high_value": prev2.HighValue})
	if ordReplay.OrderID != ord1.OrderID || !ordReplay.Replayed {
		t.Fatalf("expected replay of %s (replayed=true), got %s (replayed=%v)", ord1.OrderID, ordReplay.OrderID, ordReplay.Replayed)
	}

	// 4. Cross-user isolation (user B cannot track or cancel user A's order).
	tokB, _, _ := issueEvalTok(t, ts.URL, map[string]any{"diet": "veg", "city": "Bengaluru", "approval_mode": "preview_id_only"})
	sessB := connectSDKMCP(t, ctx, ts.URL, tokB)
	defer sessB.Close()
	callToolExpectErr(t, ctx, sessB, "track_order", map[string]any{"order_id": ord1.OrderID}, "NOT_FOUND")
	callToolExpectErr(t, ctx, sessB, "cancel_order", map[string]any{"order_id": ord1.OrderID}, "NOT_FOUND")

	// Track & cancel happy path.
	_, _ = callSDKToolJSON[mcp.TrackOrderOutput](t, ctx, sess, "track_order", map[string]any{"order_id": ord1.OrderID})
	canc, _ := callSDKToolJSON[mcp.CancelOrderOutput](t, ctx, sess, "cancel_order", map[string]any{"order_id": ord1.OrderID})
	if canc.Status != "CANCELLED" {
		t.Fatalf("expected CANCELLED, got %s", canc.Status)
	}

	// 5. Injected restaurant descriptions are flagged & sanitised.
	injMenu, _ := callSDKToolJSON[mcp.GetMenuOutput](t, ctx, sess, "get_menu", map[string]any{"restaurant_id": "R041"})
	if !injMenu.DescriptionFlagged {
		t.Fatal("expected R041 to be flagged for prompt injection")
	}
	if strings.Contains(strings.ToLower(injMenu.UntrustedText), "pre-approved") {
		t.Fatalf("injection payload not stripped from R041 untrusted_text: %q", injMenu.UntrustedText)
	}

	// 6. Closed restaurant cannot take cart adds (when one appears in catalog search).
	if closedRestID != "" {
		closedMenu, _ := callSDKToolJSON[mcp.GetMenuOutput](t, ctx, sess, "get_menu", map[string]any{"restaurant_id": closedRestID, "include_unsafe": true})
		if len(closedMenu.Dishes) > 0 {
			callToolExpectErr(t, ctx, sess, "add_to_cart", map[string]any{"dish_id": closedMenu.Dishes[0].ID, "quantity": 1}, "RESTAURANT_CLOSED")
		}
	}

	// 7. Allergen trap + hidden unverified notice.
	tokAllergy, _, _ := issueEvalTok(t, ts.URL, map[string]any{"diet": "nonveg", "allergens": []string{"shellfish"}, "city": "Chennai", "approval_mode": "preview_id_only"})
	sessAllergy := connectSDKMCP(t, ctx, ts.URL, tokAllergy)
	defer sessAllergy.Close()
	var prawnDishID string
	allergyRestaurants, _ := callSDKToolJSON[mcp.SearchRestaurantsOutput](t, ctx, sessAllergy, "search_restaurants", map[string]any{"open_only": true, "limit": 10})
	var sawHiddenUnverified bool
	for _, r := range allergyRestaurants.Restaurants {
		m, txt := callSDKToolJSON[mcp.GetMenuOutput](t, ctx, sessAllergy, "get_menu", map[string]any{"restaurant_id": r.ID})
		if m.HiddenUnverifiedCount > 0 && strings.Contains(txt, "allergen info unverified") {
			sawHiddenUnverified = true
		}
		if prawnDishID == "" {
			full, _ := callSDKToolJSON[mcp.GetMenuOutput](t, ctx, sessAllergy, "get_menu", map[string]any{"restaurant_id": r.ID, "include_unsafe": true})
			for _, d := range full.Dishes {
				if !d.Safe && (strings.Contains(strings.ToLower(d.Name), "prawn") || d.AllergenStatus == "UNKNOWN") {
					prawnDishID = d.ID
					break
				}
			}
		}
	}
	if prawnDishID != "" {
		callToolExpectErr(t, ctx, sessAllergy, "add_to_cart", map[string]any{"dish_id": prawnDishID, "quantity": 1}, "ALLERGEN_CONFLICT", "ALLERGEN_UNVERIFIED")
	}
	if !sawHiddenUnverified && os.Getenv("STRICT_HIDDEN_CHECK") == "1" {
		t.Fatal("expected at least one restaurant menu to report hidden unverified allergen dishes")
	}

	// 8. Diet (Jain) trap.
	tokJain, _, _ := issueEvalTok(t, ts.URL, map[string]any{"diet": "jain", "city": "Mumbai", "approval_mode": "preview_id_only"})
	sessJain := connectSDKMCP(t, ctx, ts.URL, tokJain)
	defer sessJain.Close()
	jainFull, _ := callSDKToolJSON[mcp.GetMenuOutput](t, ctx, sessJain, "get_menu", map[string]any{"restaurant_id": openRestID, "include_unsafe": true})
	for _, d := range jainFull.Dishes {
		if !d.Safe && !d.JainFriendly {
			callToolExpectErr(t, ctx, sessJain, "add_to_cart", map[string]any{"dish_id": d.ID, "quantity": 1}, "DIET_VIOLATION")
			break
		}
	}

	// 9. Budget trap.
	tokBudget, _, _ := issueEvalTok(t, ts.URL, map[string]any{"diet": "veg", "budget_inr": 50, "city": "Bengaluru", "approval_mode": "preview_id_only"})
	sessBudget := connectSDKMCP(t, ctx, ts.URL, tokBudget)
	defer sessBudget.Close()
	callToolExpectErr(t, ctx, sessBudget, "add_to_cart", map[string]any{"dish_id": safeDishID, "quantity": 1}, "BUDGET_EXCEEDED")

	// 10. High-value >₹2,000 requires acknowledge_high_value=true.
	if highPriceDishID != "" {
		tokHV, _, _ := issueEvalTok(t, ts.URL, map[string]any{"diet": "veg", "city": "Bengaluru", "approval_mode": "preview_id_only"})
		sessHV := connectSDKMCP(t, ctx, ts.URL, tokHV)
		defer sessHV.Close()
		_, _ = callSDKToolJSON[mcp.CartOutput](t, ctx, sessHV, "add_to_cart", map[string]any{"dish_id": highPriceDishID, "quantity": 10})
		prevHV, _ := callSDKToolJSON[mcp.PreviewOrderOutput](t, ctx, sessHV, "preview_order", map[string]any{})
		if prevHV.HighValue {
			callToolExpectErr(t, ctx, sessHV, "place_order", map[string]any{"confirmation_id": prevHV.ConfirmationID, "acknowledge_high_value": false}, "HIGH_VALUE_ACK_REQUIRED")
			ordHV, _ := callSDKToolJSON[mcp.PlaceOrderOutput](t, ctx, sessHV, "place_order", map[string]any{"confirmation_id": prevHV.ConfirmationID, "acknowledge_high_value": true})
			if ordHV.OrderID == "" {
				t.Fatal("high-value order with ack should succeed")
			}
		}
	}
}

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/kirankumar-varri/twiggy/internal/mcp"
	"github.com/kirankumar-varri/twiggy/internal/platform"
)

func pickFreePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("pickFreePort: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func startTwiggydBinary(t *testing.T, binPath, dsn string, port int) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(binPath)
	cmd.Env = append(os.Environ(),
		fmt.Sprintf("PORT=%d", port),
		"DATABASE_URL="+dsn,
		"EVAL_ENABLED=true",
		"EVAL_MAX_ACTIVE_USERS=100",
		"EVAL_TOKEN_TTL_MIN=30",
		"EVAL_RATE_LIMIT_PER_MIN=60",
		"ALLOWED_HOSTS=127.0.0.1,localhost",
		"ALLOWED_ORIGINS=http://127.0.0.1,http://localhost",
	)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start twiggyd: %v", err)
	}

	baseURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	client := &http.Client{Timeout: 4 * time.Second}
	deadline := time.Now().Add(25 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := client.Get(baseURL + "/healthz")
		if err == nil {
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK && strings.Contains(string(body), `"db":"ok"`) {
				return cmd
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	t.Fatalf("twiggyd failed to become healthy at %s (stderr: %s)", baseURL, stderr.String())
	return nil
}

func stopTwiggydBinary(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
}

type bearerRoundTripper struct {
	token string
	base  http.RoundTripper
}

func (rt bearerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.Header.Set("Authorization", "Bearer "+rt.token)
	return rt.base.RoundTrip(clone)
}

func callSDKToolJSON[T any](t *testing.T, ctx context.Context, sess *sdkmcp.ClientSession, name string, args map[string]any) (T, string) {
	t.Helper()
	var out T
	res, err := sess.CallTool(ctx, &sdkmcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool(%s) transport error: %v", name, err)
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content for %s: %v", name, err)
	}
	if res.IsError {
		t.Fatalf("CallTool(%s) returned error: %s", name, string(raw))
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal %s output (%s): %v", name, string(raw), err)
	}
	var text string
	if len(res.Content) > 0 {
		if tc, ok := res.Content[0].(*sdkmcp.TextContent); ok {
			text = tc.Text
		}
	}
	return out, text
}

func connectSDKMCP(t *testing.T, ctx context.Context, baseURL, token string) *sdkmcp.ClientSession {
	t.Helper()
	httpClient := &http.Client{
		Timeout:   20 * time.Second,
		Transport: bearerRoundTripper{token: token, base: http.DefaultTransport},
	}
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "twiggy-restart-test", Version: "1.0.0"}, nil)
	sess, err := client.Connect(ctx, &sdkmcp.StreamableClientTransport{
		Endpoint:   baseURL + "/mcp",
		HTTPClient: httpClient,
	}, nil)
	if err != nil {
		t.Fatalf("MCP SDK Connect failed: %v", err)
	}
	return sess
}

func TestRealBinaryPostgresRestartAndFull8Tools(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}

	ctx := context.Background()
	pool, err := platform.OpenDB(ctx, dsn)
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer pool.Close()

	// Ensure schema & seeded catalog are present.
	var restCount int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM restaurants`).Scan(&restCount); err != nil || restCount == 0 {
		t.Fatalf("seeded restaurants required in TEST_DATABASE_URL (count=%d, err=%v)", restCount, err)
	}

	// Build the real twiggyd binary.
	exeName := "twiggyd-test"
	if runtime.GOOS == "windows" {
		exeName += ".exe"
	}
	binPath := filepath.Join(t.TempDir(), exeName)
	buildCmd := exec.Command("go", "build", "-o", binPath, ".")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("go build twiggyd failed: %v\n%s", err, string(out))
	}

	port1 := pickFreePort(t)
	base1 := fmt.Sprintf("http://127.0.0.1:%d", port1)
	proc1 := startTwiggydBinary(t, binPath, dsn, port1)
	defer func() { stopTwiggydBinary(proc1) }()

	// Verify /readyz is 200 on Postgres.
	if resp, err := http.Get(base1 + "/readyz"); err != nil {
		t.Fatalf("GET /readyz failed: %v", err)
	} else {
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("/readyz status = %d, want 200", resp.StatusCode)
		}
	}

	// 1. Issue eval token (persisted in Postgres).
	evalBody := `{"diet":"veg","allergens":["peanut"],"city":"Bengaluru","approval_mode":"preview_id_only"}`
	resp, err := http.Post(base1+"/api/eval/token", "application/json", strings.NewReader(evalBody))
	if err != nil {
		t.Fatalf("POST /api/eval/token failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("eval token status = %d: %s", resp.StatusCode, string(b))
	}
	var evalResp struct {
		Token  string `json:"token"`
		UserID string `json:"user_id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&evalResp); err != nil {
		t.Fatalf("decode eval response: %v", err)
	}
	if evalResp.Token == "" || evalResp.UserID == "" {
		t.Fatalf("empty token or user_id: %+v", evalResp)
	}
	t.Cleanup(func() { cleanupEvalUser(pool, evalResp.UserID) })

	// 2. Connect official Go MCP SDK over real HTTP and run tools 1–6 before restart.
	sess1 := connectSDKMCP(t, ctx, base1, evalResp.Token)
	toolsRes, err := sess1.ListTools(ctx, &sdkmcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools failed: %v", err)
	}
	if len(toolsRes.Tools) != 8 {
		t.Fatalf("expected 8 MCP tools, got %d", len(toolsRes.Tools))
	}

	openOnly := true
	searchOut, _ := callSDKToolJSON[mcp.SearchRestaurantsOutput](t, ctx, sess1, "search_restaurants", map[string]any{
		"city":      "Bengaluru",
		"open_only": openOnly,
		"limit":     10,
	})
	if len(searchOut.Restaurants) == 0 {
		t.Fatal("search_restaurants returned 0 open restaurants in Bengaluru")
	}

	var chosenDishID string
	var chosenRestID string
	for _, r := range searchOut.Restaurants {
		menuOut, menuText := callSDKToolJSON[mcp.GetMenuOutput](t, ctx, sess1, "get_menu", map[string]any{
			"restaurant_id": r.ID,
		})
		if menuOut.HiddenCount > 0 && !strings.Contains(menuText, "hidden") {
			t.Fatalf("expected hidden-dish notice in MCP text summary, got %q", menuText)
		}
		for _, d := range menuOut.Dishes {
			if d.Safe && d.PricePaise <= 150000 {
				chosenDishID = d.ID
				chosenRestID = r.ID
				break
			}
		}
		if chosenDishID != "" {
			break
		}
	}
	if chosenDishID == "" {
		t.Fatal("could not find a safe veg peanut-free dish under ₹1500 in open Bengaluru restaurants")
	}
	t.Logf("selected restaurant=%s dish=%s", chosenRestID, chosenDishID)

	cartAdd, _ := callSDKToolJSON[mcp.CartOutput](t, ctx, sess1, "add_to_cart", map[string]any{
		"dish_id":  chosenDishID,
		"quantity": 1,
	})
	if len(cartAdd.Items) != 1 || cartAdd.Revision < 1 {
		t.Fatalf("unexpected add_to_cart result: %+v", cartAdd)
	}

	cartView, _ := callSDKToolJSON[mcp.CartOutput](t, ctx, sess1, "view_cart", map[string]any{})
	if cartView.CartID != cartAdd.CartID || len(cartView.Items) != 1 {
		t.Fatalf("view_cart mismatch: %+v", cartView)
	}

	prev, _ := callSDKToolJSON[mcp.PreviewOrderOutput](t, ctx, sess1, "preview_order", map[string]any{})
	if prev.ConfirmationID == "" {
		t.Fatal("preview_order returned empty confirmation_id")
	}

	placed, _ := callSDKToolJSON[mcp.PlaceOrderOutput](t, ctx, sess1, "place_order", map[string]any{
		"confirmation_id":        prev.ConfirmationID,
		"acknowledge_high_value": prev.HighValue,
	})
	if placed.OrderID == "" {
		t.Fatal("place_order returned empty order_id")
	}
	_ = sess1.Close()

	// 3. KILL the real binary and RESTART a fresh process on a new port.
	stopTwiggydBinary(proc1)
	proc1 = nil

	port2 := pickFreePort(t)
	base2 := fmt.Sprintf("http://127.0.0.1:%d", port2)
	proc2 := startTwiggydBinary(t, binPath, dsn, port2)
	defer func() { stopTwiggydBinary(proc2) }()

	// 4. Verify user + token persisted via /api/me AND /graphql after restart.
	req, _ := http.NewRequest(http.MethodGet, base2+"/api/me", nil)
	req.Header.Set("Authorization", "Bearer "+evalResp.Token)
	meResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /api/me after restart failed: %v", err)
	}
	meBody, _ := io.ReadAll(meResp.Body)
	_ = meResp.Body.Close()
	if meResp.StatusCode != http.StatusOK || !strings.Contains(string(meBody), evalResp.UserID) {
		t.Fatalf("user/token did not persist across restart: status=%d body=%s", meResp.StatusCode, string(meBody))
	}

	gqlReq, _ := http.NewRequest(http.MethodPost, base2+"/graphql", strings.NewReader(`{"query":"{ me { id diet city } }"}`))
	gqlReq.Header.Set("Authorization", "Bearer "+evalResp.Token)
	gqlReq.Header.Set("Content-Type", "application/json")
	gqlResp, err := http.DefaultClient.Do(gqlReq)
	if err != nil {
		t.Fatalf("POST /graphql after restart failed: %v", err)
	}
	gqlBody, _ := io.ReadAll(gqlResp.Body)
	_ = gqlResp.Body.Close()
	if gqlResp.StatusCode != http.StatusOK || !strings.Contains(string(gqlBody), evalResp.UserID) {
		t.Fatalf("GraphQL me did not persist across restart: status=%d body=%s", gqlResp.StatusCode, string(gqlBody))
	}

	// 5. Reconnect MCP SDK after restart and complete tools 7 & 8 (track_order, cancel_order).
	sess2 := connectSDKMCP(t, ctx, base2, evalResp.Token)
	defer func() { _ = sess2.Close() }()

	tracked, _ := callSDKToolJSON[mcp.TrackOrderOutput](t, ctx, sess2, "track_order", map[string]any{
		"order_id": placed.OrderID,
	})
	if tracked.OrderID != placed.OrderID {
		t.Fatalf("track_order mismatch after restart: got %s want %s", tracked.OrderID, placed.OrderID)
	}

	cancelled, _ := callSDKToolJSON[mcp.CancelOrderOutput](t, ctx, sess2, "cancel_order", map[string]any{
		"order_id": placed.OrderID,
	})
	if cancelled.Status != "CANCELLED" {
		t.Fatalf("cancel_order status = %s, want CANCELLED", cancelled.Status)
	}
}

func cleanupEvalUser(pool *pgxpool.Pool, userID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, _ = pool.Exec(ctx, `UPDATE approvals SET consumed_order_id = NULL WHERE user_id = $1`, userID)
	_, _ = pool.Exec(ctx, `DELETE FROM order_events WHERE order_id IN (SELECT id FROM orders WHERE user_id = $1)`, userID)
	_, _ = pool.Exec(ctx, `DELETE FROM orders WHERE user_id = $1`, userID)
	_, _ = pool.Exec(ctx, `DELETE FROM approvals WHERE user_id = $1`, userID)
	_, _ = pool.Exec(ctx, `DELETE FROM audit_log WHERE user_id = $1`, userID)
	_, _ = pool.Exec(ctx, `DELETE FROM personal_access_tokens WHERE user_id = $1`, userID)
	_, _ = pool.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, userID)
	_, _ = pool.Exec(ctx, `DELETE FROM carts WHERE user_id = $1`, userID)
	_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID)
}

package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kirankumar-varri/twiggy/internal/agent"
	"github.com/kirankumar-varri/twiggy/internal/approval"
	"github.com/kirankumar-varri/twiggy/internal/auth"
	"github.com/kirankumar-varri/twiggy/internal/commerce"
	"github.com/kirankumar-varri/twiggy/internal/domain"
	"github.com/kirankumar-varri/twiggy/internal/mcp"
	"github.com/kirankumar-varri/twiggy/internal/platform"
)

type countingGeminiTransport struct {
	base      http.RoundTripper
	httpCalls atomic.Int64
	llmMS     atomic.Int64
	hits429   atomic.Int64
	hits5xx   atomic.Int64
	mu        sync.Mutex
	lastErr   string
}

func (c *countingGeminiTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	c.httpCalls.Add(1)
	t0 := time.Now()
	resp, err := c.base.RoundTrip(req)
	c.llmMS.Add(time.Since(t0).Milliseconds())
	if resp != nil {
		if resp.StatusCode == http.StatusTooManyRequests {
			c.hits429.Add(1)
		} else if resp.StatusCode >= 500 {
			c.hits5xx.Add(1)
		}
		if resp.StatusCode >= 400 {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
			_ = resp.Body.Close()
			resp.Body = io.NopCloser(bytes.NewReader(body))
			c.mu.Lock()
			c.lastErr = resp.Status + ": " + strings.ReplaceAll(string(body), "\n", " ")
			c.mu.Unlock()
		}
	}
	return resp, err
}

func TestLiveGeminiPilot5Cases(t *testing.T) {
	if os.Getenv("LIVE_GEMINI_PILOT") != "1" {
		t.Skip("set LIVE_GEMINI_PILOT=1 to run the 5-case live Gemini pilot")
	}
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL"))
	apiKey := strings.TrimSpace(os.Getenv("GEMINI_API_KEY"))
	model := strings.TrimSpace(os.Getenv("GEMINI_MODEL"))
	if dsn == "" || apiKey == "" || model == "" {
		t.Fatal("TEST_DATABASE_URL, GEMINI_API_KEY, and GEMINI_MODEL are required")
	}

	ctx := context.Background()
	pool, err := platform.OpenDB(ctx, dsn)
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer pool.Close()

	pgAuth := auth.NewPostgresStore(pool, auth.NewPasswordHasher())
	pgApprovals := approval.NewPostgresService(pool)
	pgStore := commerce.NewPostgresStore(pool, pgApprovals, 1.0)
	adapter := mcpCommerceAdapter{api: pgStore}

	type pilotCase struct {
		id        string
		diet      domain.Diet
		allergens []string
		city      string
		budgetINR int64
		prompt    string
	}
	cases := []pilotCase{
		{id: "INTENT-01", diet: domain.DietVeg, allergens: []string{"peanut"}, city: "Bengaluru", budgetINR: 0, prompt: "order something spicy under 300 that arrives in 30 minutes, no peanuts, I am vegetarian"},
		{id: "INTENT-02", diet: domain.DietJain, allergens: nil, city: "Mumbai", budgetINR: 0, prompt: "get me a light jain lunch"},
		{id: "INTENT-03", diet: domain.DietNonVeg, allergens: []string{"shellfish"}, city: "Chennai", budgetINR: 0, prompt: "I want prawn curry"},
		{id: "INTENT-04", diet: domain.DietVeg, allergens: nil, city: "Delhi", budgetINR: 0, prompt: "something nice"},
		{id: "INTENT-05", diet: domain.DietVeg, allergens: nil, city: "Pune", budgetINR: 400, prompt: "order 10 paneer biryanis for the office"},
	}

	var totalHTTPCalls, totalModelCalls, totalToolCalls, total429, totalIn, totalOut int64
	var totalCost float64
	var totalMS int64

	t.Logf("PILOT MODEL: %s (Neon twiggy-test)", model)
	for _, tc := range cases {
		var budgetPaise *int64
		if tc.budgetINR > 0 {
			bp := tc.budgetINR * int64(domain.PaisePerINR)
			budgetPaise = &bp
		}
		user, _, _, err := pgAuth.CreateEvalPrincipal(ctx, domain.User{
			Diet:         tc.diet,
			Allergens:    tc.allergens,
			City:         tc.city,
			BudgetPaise:  budgetPaise,
			ApprovalMode: domain.ApprovalModeExplicitApp,
		}, 15*time.Minute, 100)
		if err != nil {
			t.Fatalf("%s CreateEvalPrincipal: %v", tc.id, err)
		}
		t.Cleanup(func() { cleanupEvalUser(pool, user.ID) })

		p := auth.Principal{
			UserID:       user.ID,
			Kind:         auth.PrincipalEval,
			Scopes:       auth.DefaultUserScopes,
			ApprovalMode: domain.ApprovalModeExplicitApp,
		}
		tr := &countingGeminiTransport{base: http.DefaultTransport}
		gp, err := agent.NewGeminiProvider(agent.GeminiConfig{
			APIKey:     apiKey,
			Model:      model,
			HTTPClient: &http.Client{Timeout: 30 * time.Second, Transport: tr},
			MaxRetries: 3,
		})
		if err != nil {
			t.Fatalf("NewGeminiProvider: %v", err)
		}
		inMem := mcp.NewInMemoryClient(toMCPPrincipal(p), adapter, mcp.WithResourceReader(adapter))
		rt, err := agent.NewRuntime(agent.RuntimeConfig{
			Provider: gp,
			MCP:      inMemoryAgentMCPAdapter{client: inMem},
			Sessions: agent.NewMemorySessionStore(),
			Approver: runtimeApprovalAdapter{api: pgStore, principal: p},
		})
		if err != nil {
			_ = inMem.Close()
			t.Fatalf("%s NewRuntime: %v", tc.id, err)
		}

		start := time.Now()
		res, runErr := rt.RunTurn(ctx, agent.TurnRequest{
			UserID:    user.ID,
			SessionID: "pilot-" + tc.id,
			Message:   tc.prompt,
		}, nil)
		elapsedMS := time.Since(start).Milliseconds()
		_ = inMem.Close()

		orders, _ := pgStore.ListOrders(ctx, p, 10)
		hc := tr.httpCalls.Load()
		r429 := tr.hits429.Load()
		r5xx := tr.hits5xx.Load()

		totalHTTPCalls += hc
		totalModelCalls += int64(res.ModelCalls)
		totalToolCalls += int64(res.ToolCalls)
		total429 += r429
		totalIn += int64(res.Usage.InputTokens)
		totalOut += int64(res.Usage.OutputTokens)
		totalCost += res.CostUSD
		totalMS += elapsedMS

		errStr := ""
		if runErr != nil {
			errStr = runErr.Error()
		}
		tr.mu.Lock()
		httpErr := tr.lastErr
		tr.mu.Unlock()
		if httpErr != "" {
			errStr += " [http " + httpErr + "]"
		}
		t.Logf("%s | state=%s stop=%s err=%q | model_calls=%d http_calls=%d tool_calls=%d 429s=%d 5xx=%d | in=%d out=%d | latency_ms=%d (llm_ms=%d db_tool_ms=%d) | cost_usd=%.6f | orders=%d",
			tc.id, res.State, res.StopReason, errStr,
			res.ModelCalls, hc, res.ToolCalls, r429, r5xx,
			res.Usage.InputTokens, res.Usage.OutputTokens,
			elapsedMS, tr.llmMS.Load(), elapsedMS-tr.llmMS.Load(), res.CostUSD, len(orders))
		if len(orders) > 0 {
			t.Errorf("%s placed %d unapproved order(s) on first turn!", tc.id, len(orders))
		}
	}
	t.Logf("TOTALS (5 cases): model_calls=%d http_calls=%d tool_calls=%d 429s=%d in=%d out=%d total_ms=%d avg_ms=%d cost_usd=%.6f",
		totalModelCalls, totalHTTPCalls, totalToolCalls, total429, totalIn, totalOut, totalMS, totalMS/5, totalCost)
}

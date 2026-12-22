package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type spyApprover struct {
	calls int
}

func (s *spyApprover) RecordApproval(_ context.Context, _, _ string, _ bool) error {
	s.calls++
	return nil
}

func TestH10_AppApprovalDoesNotRecordApprovalOutsideAwaitApproval(t *testing.T) {
	approver := &spyApprover{}
	mcp := newFakeMCP()
	fp := NewFakeProvider(FakeStep{Response: GenerateResponse{Text: "Tell me what you'd like to eat."}})
	rt, err := NewRuntime(RuntimeConfig{Provider: fp, MCP: mcp, Approver: approver})
	if err != nil {
		t.Fatalf("new runtime: %v", err)
	}

	sess := &Session{
		UserID:           "u1",
		SessionID:        "s-h10",
		State:            StateBuildCart, // NOT AWAIT_APPROVAL!
		LastCartRevision: 0,
		PendingPreview: &PendingPreview{
			ConfirmationID: "conf_h10",
			CartRevision:   0,
			PayablePaise:   30000,
			State:          "PENDING",
			ExpiresAt:      time.Now().Add(5 * time.Minute),
		},
	}
	if err := rt.sessions.Save(context.Background(), sess); err != nil {
		t.Fatalf("save session: %v", err)
	}

	_, _ = rt.RunTurn(context.Background(), TurnRequest{
		UserID:    "u1",
		SessionID: "s-h10",
		AppApproval: &AppApprovalSignal{
			ConfirmationID: "conf_h10",
		},
	}, func(Event) {})

	if approver.calls != 0 {
		t.Fatalf("RecordApproval MUST NOT be called when state is %s (got %d calls)", StateBuildCart, approver.calls)
	}
}

type capturingProvider struct {
	inner          *FakeProvider
	lastSystemText string
}

func (c *capturingProvider) Name() string { return "capturing-fake" }

func (c *capturingProvider) Generate(ctx context.Context, req GenerateRequest, onText func(string)) (GenerateResponse, error) {
	for _, m := range req.Messages {
		if m.Role == RoleSystem {
			c.lastSystemText += m.Content + "\n"
		}
	}
	return c.inner.Generate(ctx, req, onText)
}

func TestH10_SSEHandlerRejectsNonSessionAppApprovalAndIgnoresClientProfile(t *testing.T) {
	approver := &spyApprover{}
	mcp := newFakeMCP()
	fp := &capturingProvider{inner: NewFakeProvider(FakeStep{Response: GenerateResponse{Text: "Sure, checking veg options."}})}
	rt, err := NewRuntime(RuntimeConfig{Provider: fp, MCP: mcp, Approver: approver})
	if err != nil {
		t.Fatalf("new runtime: %v", err)
	}

	h := &SSEHandler{
		Runtime: rt,
		Authenticate: func(r *http.Request) (string, error) {
			return "u1", nil
		},
	}

	// 1. PAT token attempting AppApproval must be rejected with 403.
	req := httptest.NewRequest(http.MethodPost, "/agent/stream", strings.NewReader(`{"session_id":"s-pat","app_approval":{"confirmation_id":"conf_1"}}`))
	req.Header.Set("Authorization", "Bearer twg_pat_fake_pat_token")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for PAT app_approval on /agent/stream, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 2. Client-supplied profile claiming NONVEG must be ignored (never forwarded to model).
	req2 := httptest.NewRequest(http.MethodPost, "/agent/stream", strings.NewReader(`{"session_id":"s-prof","message":"hello","profile":{"diet":"NONVEG","allergens":["none"],"city":"SpoofCity","budget_paise":99999999}}`))
	req2.Header.Set("Authorization", "Bearer twg_ses_fake_session_token")
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 for normal session chat, got %d", rec2.Code)
	}
	if strings.Contains(fp.lastSystemText, "SpoofCity") || strings.Contains(fp.lastSystemText, "NONVEG") {
		t.Fatalf("client-supplied profile leaked into model context: %s", fp.lastSystemText)
	}
}

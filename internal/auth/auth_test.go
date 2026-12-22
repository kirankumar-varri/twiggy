package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kirankumar-varri/twiggy/internal/domain"
)

type captureAudit struct {
	entries []domain.AuditEntry
}

func (c *captureAudit) RecordAudit(e domain.AuditEntry) {
	c.entries = append(c.entries, e)
}

func TestSEC_03_AuthAndHashedTokens(t *testing.T) {
	audit := &captureAudit{}
	store := NewMemoryStore(NewPasswordHasher(), audit)
	now := time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC)
	store.SetClock(func() time.Time { return now })

	sess, err := store.RegisterUser("alice@example.com", "strong-pass-123", "Alice", "Bengaluru")
	if err != nil {
		t.Fatalf("RegisterUser failed: %v", err)
	}
	if !strings.HasPrefix(sess.Token, TokenPrefixSession) {
		t.Fatalf("expected session prefix %s, got %q", TokenPrefixSession, sess.Token)
	}

	// Verify only SHA-256 hashes are stored.
	for _, h := range store.TokenHashes() {
		if h == sess.Token || h == sess.RefreshToken || len(h) != 64 {
			t.Fatalf("expected 64-char SHA-256 hex digest only, got %q", h)
		}
	}

	// Authenticate valid token.
	p, err := store.Authenticate(context.Background(), sess.Token)
	if err != nil {
		t.Fatalf("Authenticate failed: %v", err)
	}
	if p.UserID != sess.User.ID || p.Kind != PrincipalUser || p.ApprovalMode != ApprovalModeExplicitApp {
		t.Fatalf("unexpected principal: %+v", p)
	}

	// Create PAT and verify authentication + revocation.
	meta, patRaw, err := store.CreatePAT(sess.User.ID, "CLI", []string{ScopeCatalogRead, ScopeOrderRead}, time.Hour)
	if err != nil {
		t.Fatalf("CreatePAT failed: %v", err)
	}
	if !strings.HasPrefix(patRaw, TokenPrefixPAT) {
		t.Fatalf("expected PAT prefix, got %q", patRaw)
	}
	p2, err := store.Authenticate(context.Background(), patRaw)
	if err != nil || !p2.HasScope(ScopeCatalogRead) || p2.HasScope(ScopeOrderPlace) {
		t.Fatalf("unexpected PAT principal: %+v err=%v", p2, err)
	}

	// Revoke PAT -> 401 with WWW-Authenticate.
	if err := store.RevokeToken(sess.User.ID, meta.ID); err != nil {
		t.Fatalf("RevokeToken failed: %v", err)
	}
	handler := BearerMiddleware(store)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	for _, tc := range []struct {
		name string
		hdr  string
	}{
		{"missing header", ""},
		{"bad prefix", "Bearer fake_123"},
		{"revoked pat", "Bearer " + patRaw},
	} {
		req := httptest.NewRequest(http.MethodGet, "/protected", nil)
		if tc.hdr != "" {
			req.Header.Set("Authorization", tc.hdr)
		}
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("%s: expected 401, got %d", tc.name, rr.Code)
		}
		if !strings.HasPrefix(rr.Header().Get("WWW-Authenticate"), "Bearer") {
			t.Fatalf("%s: missing WWW-Authenticate header", tc.name)
		}
	}

	// Expiry check.
	now = now.Add(25 * time.Hour)
	if _, err := store.Authenticate(context.Background(), sess.Token); err == nil {
		t.Fatal("expected expired session to fail")
	}

	// Audit log must never contain raw tokens or passwords.
	rawAudit, _ := json.Marshal(audit.entries)
	if strings.Contains(string(rawAudit), sess.Token) || strings.Contains(string(rawAudit), patRaw) || strings.Contains(string(rawAudit), "strong-pass-123") {
		t.Fatal("audit log leaked secret or password")
	}
}

func TestSEC_13_NoTokenLeakAndEvalGuards(t *testing.T) {
	audit := &captureAudit{}
	store := NewMemoryStore(NewPasswordHasher(), audit)

	// Disabled endpoint must return 403.
	disabled := EvalTokenHandler(store, EvalTokenConfig{Enabled: false})
	rr := httptest.NewRecorder()
	disabled.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/api/eval/token", bytes.NewBufferString(`{"city":"Bengaluru"}`)))
	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when EVAL_ENABLED=false, got %d", rr.Code)
	}

	// Enabled with active-eval-user cap = 1.
	enabled := EvalTokenHandler(store, EvalTokenConfig{
		Enabled:        true,
		MaxActiveUsers: 1,
		TokenTTL:       10 * time.Minute,
	})
	rr1 := httptest.NewRecorder()
	enabled.ServeHTTP(rr1, httptest.NewRequest(http.MethodPost, "/api/eval/token", bytes.NewBufferString(`{"diet":"jain","allergens":["peanut"],"city":"Pune","budget_inr":350}`)))
	if rr1.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", rr1.Code, rr1.Body.String())
	}
	var resp evalTokenResponse
	if err := json.Unmarshal(rr1.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if !strings.HasPrefix(resp.Token, TokenPrefixEval) || !strings.HasPrefix(resp.UserID, "evl_") {
		t.Fatalf("unexpected eval response: %+v", resp)
	}

	// Second request hits active cap -> 429.
	rr2 := httptest.NewRecorder()
	enabled.ServeHTTP(rr2, httptest.NewRequest(http.MethodPost, "/api/eval/token", bytes.NewBufferString(`{"city":"Pune"}`)))
	if rr2.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on active eval cap, got %d", rr2.Code)
	}

	// Audit log must never contain raw eval token.
	rawAudit, _ := json.Marshal(audit.entries)
	if strings.Contains(string(rawAudit), resp.Token) {
		t.Fatal("audit log leaked eval token")
	}

	// Rate limiter callback blocks caller -> 429.
	limited := EvalTokenHandler(store, EvalTokenConfig{
		Enabled: true,
		AllowIP: func(string) bool { return false },
	})
	rr3 := httptest.NewRecorder()
	limited.ServeHTTP(rr3, httptest.NewRequest(http.MethodPost, "/api/eval/token", bytes.NewBufferString(`{}`)))
	if rr3.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 when rate limited, got %d", rr3.Code)
	}
}

func TestExpiredEvalUsersFreeActiveCap(t *testing.T) {
	audit := &captureAudit{}
	store := NewMemoryStore(NewPasswordHasher(), audit)
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	store.SetClock(func() time.Time { return now })

	if _, _, _, err := store.CreateEvalPrincipal(domain.User{City: "Bengaluru"}, 5*time.Minute, 1); err != nil {
		t.Fatalf("first eval principal failed: %v", err)
	}
	if _, _, _, err := store.CreateEvalPrincipal(domain.User{City: "Pune"}, 5*time.Minute, 1); err == nil {
		t.Fatal("expected active cap error before expiry")
	}

	// Advance clock past TTL -> expired eval user frees up the active cap immediately.
	now = now.Add(6 * time.Minute)
	if store.ActiveEvalUsers() != 0 {
		t.Fatalf("expected 0 active eval users after expiry, got %d", store.ActiveEvalUsers())
	}
	if _, _, _, err := store.CreateEvalPrincipal(domain.User{City: "Mumbai"}, 5*time.Minute, 1); err != nil {
		t.Fatalf("expected eval creation to succeed after prior expiry, got %v", err)
	}
}

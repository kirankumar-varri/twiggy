package agent

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSSEHandlerRejectsInvalidRequests(t *testing.T) {
	h := &SSEHandler{
		Authenticate: func(r *http.Request) (string, error) {
			if r.Header.Get("Authorization") == "Bearer valid-test-token" {
				return "user-1", nil
			}
			return "", http.ErrNoCookie
		},
	}

	t.Run("method not allowed", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/agent/stream", nil)
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("expected 405, got %d", rec.Code)
		}
	})

	t.Run("unauthenticated", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/agent/stream", strings.NewReader(`{"session_id":"s1","message":"hi"}`))
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401, got %d", rec.Code)
		}
		if got := rec.Header().Get("WWW-Authenticate"); got == "" {
			t.Fatalf("expected WWW-Authenticate header")
		}
	})

	t.Run("missing session_id returns 400", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/agent/stream", strings.NewReader(`{"message":"Suggest veg dinner under 300"}`))
		req.Header.Set("Authorization", "Bearer valid-test-token")
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "session_id is required") {
			t.Fatalf("expected session_id is required, got %q", rec.Body.String())
		}
	})

	t.Run("missing message without approval returns 400", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/agent/stream", strings.NewReader(`{"session_id":"s1"}`))
		req.Header.Set("Authorization", "Bearer valid-test-token")
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "message is required") {
			t.Fatalf("expected message is required, got %q", rec.Body.String())
		}
	})
}

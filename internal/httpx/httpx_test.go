package httpx

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kirankumar-varri/twiggy/internal/platform"
)

func TestSEC_12_OriginAndHostValidation(t *testing.T) {
	guard := OriginHostGuard([]string{"localhost", "127.0.0.1"}, []string{"http://localhost:8081"})
	okHandler := guard(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	tests := []struct {
		name   string
		host   string
		origin string
		want   int
	}{
		{"allowed host no origin", "localhost:8080", "", http.StatusOK},
		{"allowed host and origin", "127.0.0.1:8080", "http://localhost:8081", http.StatusOK},
		{"disallowed host rebinding", "evil.example:8080", "", http.StatusForbidden},
		{"disallowed origin csrf", "localhost:8080", "https://evil.example", http.StatusForbidden},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
			req.Host = tc.host
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			rr := httptest.NewRecorder()
			okHandler.ServeHTTP(rr, req)
			if rr.Code != tc.want {
				t.Fatalf("got %d, want %d", rr.Code, tc.want)
			}
		})
	}
}

func TestSEC_16_RateLimitAndHeaders(t *testing.T) {
	var logBuf bytes.Buffer
	logger := platform.NewLogger(&logBuf, slog.LevelInfo)
	limiter := NewRateLimiter(2, time.Minute)

	h := Chain(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/panic" {
				panic("secret db crash")
			}
			w.WriteHeader(http.StatusOK)
		}),
		RequestID,
		Recover(logger),
		SecurityHeaders,
		CORS([]string{"http://localhost:8081"}),
		BodyLimit(128),
		limiter.Middleware,
	)

	// First two requests succeed with security headers.
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodGet, "/ok", nil)
		req.RemoteAddr = "10.0.0.1:1234"
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("req %d expected 200, got %d", i, rr.Code)
		}
		if rr.Header().Get("X-Content-Type-Options") != "nosniff" || rr.Header().Get("X-Frame-Options") != "DENY" {
			t.Fatal("missing security headers")
		}
		if rr.Header().Get("X-Request-Id") == "" {
			t.Fatal("missing X-Request-Id")
		}
	}

	// Third request from same IP -> 429.
	req3 := httptest.NewRequest(http.MethodGet, "/ok", nil)
	req3.RemoteAddr = "10.0.0.1:1234"
	rr3 := httptest.NewRecorder()
	h.ServeHTTP(rr3, req3)
	if rr3.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d", rr3.Code)
	}

	// Panic recovery returns masked 500 without leaking panic string.
	reqP := httptest.NewRequest(http.MethodGet, "/panic", nil)
	reqP.RemoteAddr = "10.0.0.2:1234"
	rrP := httptest.NewRecorder()
	h.ServeHTTP(rrP, reqP)
	if rrP.Code != http.StatusInternalServerError || strings.Contains(rrP.Body.String(), "secret db crash") {
		t.Fatalf("unexpected panic response: code=%d body=%s", rrP.Code, rrP.Body.String())
	}

	// Logger redaction test.
	logger.Info("auth check", "token", "twg_pat_secretvalue", "address", "221B Baker Street", "msg", "Bearer twg_ses_abc123")
	out := logBuf.String()
	if strings.Contains(out, "twg_pat_secretvalue") || strings.Contains(out, "221B Baker Street") || strings.Contains(out, "twg_ses_abc123") {
		t.Fatalf("logger failed to redact secrets: %s", out)
	}
}

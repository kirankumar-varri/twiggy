package main

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/kirankumar-varri/twiggy/internal/platform"
)

func TestServerRoutesAndEvalFlow(t *testing.T) {
	var logs bytes.Buffer
	cfg := platform.Config{
		Port:                "0",
		SimSpeed:            1.0,
		EvalEnabled:         true,
		EvalMaxActiveUsers:  5,
		EvalTokenTTL:        10 * time.Minute,
		AllowedOrigins:      []string{"http://localhost:8081"},
		AllowedHosts:        []string{"localhost", "127.0.0.1", "example.com"},
		MaxBodyBytes:        64 * 1024,
		RateLimitPerMin:     60,
		EvalRateLimitPerMin: 10,
		DataDir:             "../../data/twiggy_genie_v1",
	}
	deps := buildServer(cfg, platform.NewLogger(&logs, slog.LevelInfo))

	// /healthz
	rr := httptest.NewRecorder()
	deps.handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("/healthz expected 200, got %d", rr.Code)
	}

	// /readyz
	rr = httptest.NewRecorder()
	deps.handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("/readyz expected 200, got %d", rr.Code)
	}

	// /api/eval/token -> /api/me
	rr = httptest.NewRecorder()
	deps.handler.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/api/eval/token", bytes.NewBufferString(`{"diet":"veg","city":"Bengaluru","budget_inr":350}`)))
	if rr.Code != http.StatusOK {
		t.Fatalf("/api/eval/token expected 200, got %d body=%s", rr.Code, rr.Body.String())
	}
	var out struct {
		Token  string `json:"token"`
		UserID string `json:"user_id"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil || out.Token == "" {
		t.Fatalf("unexpected token response: %s", rr.Body.String())
	}

	reqMe := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	reqMe.Header.Set("Authorization", "Bearer "+out.Token)
	rr = httptest.NewRecorder()
	deps.handler.ServeHTTP(rr, reqMe)
	if rr.Code != http.StatusOK {
		t.Fatalf("/api/me expected 200, got %d body=%s", rr.Code, rr.Body.String())
	}
}

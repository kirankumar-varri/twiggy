package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealthzDBPing(t *testing.T) {
	cases := []struct {
		name       string
		ping       func(context.Context) error
		wantStatus int
		wantDB     string
	}{
		{name: "memory", ping: nil, wantStatus: http.StatusOK, wantDB: "memory"},
		{name: "db_ok", ping: func(context.Context) error { return nil }, wantStatus: http.StatusOK, wantDB: "ok"},
		{name: "db_error_masked", ping: func(context.Context) error { return errors.New("pq: secret dsn detail") }, wantStatus: http.StatusServiceUnavailable, wantDB: "error"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rr := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
			healthzHandler(tc.ping).ServeHTTP(rr, req)
			if rr.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rr.Code, tc.wantStatus)
			}
			var body map[string]string
			if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode body: %v", err)
			}
			if body["db"] != tc.wantDB {
				t.Fatalf("db = %q, want %q", body["db"], tc.wantDB)
			}
			if tc.name == "db_error_masked" && rr.Body.String() == "pq: secret dsn detail" {
				t.Fatal("raw db error leaked in /healthz response")
			}
		})
	}
}

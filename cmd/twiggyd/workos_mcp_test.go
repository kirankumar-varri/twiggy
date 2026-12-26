package main

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kirankumar-varri/twiggy/internal/agent"
	"github.com/kirankumar-varri/twiggy/internal/auth"
	"github.com/kirankumar-varri/twiggy/internal/domain"
	"github.com/kirankumar-varri/twiggy/internal/platform"
)

func seedMinimalCatalog(deps *serverDeps) {
	deps.store.UpsertRestaurant(domain.Restaurant{
		ID:                   "R001",
		Name:                 "Chaat Hub 1",
		City:                 "Bengaluru",
		Cuisine:              "South Indian",
		UntrustedDescription: "Fresh dosa and idli.",
		Lat:                  12.97,
		Lng:                  77.59,
		Rating:               4.5,
		OpenHours:            "10:00-23:00",
		IsOpen:               true,
		PriceBand:            2,
	})
	deps.store.UpsertDish(domain.Dish{
		ID:             "D0001",
		RestaurantID:   "R001",
		Name:           "Mysore Masala Dosa",
		VegType:        domain.VegTypeVeg,
		JainFriendly:   false,
		SpiceLevel:     3,
		Allergens:      []string{},
		AllergenStatus: domain.AllergenStatusVerified,
		PricePaise:     25000,
		PrepMinutes:    10,
		Rating:         4.4,
	})
	deps.store.UpsertDish(domain.Dish{
		ID:             "D0002",
		RestaurantID:   "R001",
		Name:           "Jeera Rice",
		VegType:        domain.VegTypeVeg,
		JainFriendly:   true,
		SpiceLevel:     1,
		Allergens:      []string{},
		AllergenStatus: domain.AllergenStatusVerified,
		PricePaise:     20000,
		PrepMinutes:    12,
		Rating:         4.3,
	})
}

func startTestWorkOSJWKS(t *testing.T, kid string, pub *rsa.PublicKey) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "public, max-age=300")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"keys": []map[string]string{{
				"kty": "RSA",
				"alg": "RS256",
				"use": "sig",
				"kid": kid,
				"n":   base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
				"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes()),
			}},
		})
	}))
}

func signWorkOSTestToken(t *testing.T, priv *rsa.PrivateKey, kid string, claims map[string]any) string {
	t.Helper()
	hdrJSON, _ := json.Marshal(map[string]string{"alg": "RS256", "kid": kid, "typ": "JWT"})
	payJSON, _ := json.Marshal(claims)
	h := base64.RawURLEncoding.EncodeToString(hdrJSON)
	p := base64.RawURLEncoding.EncodeToString(payJSON)
	signingInput := h + "." + p
	digest := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatalf("sign jwt: %v", err)
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func workOSGQLCall(t *testing.T, srvURL, token, query string, vars map[string]any) (int, map[string]any) {
	t.Helper()
	payload := map[string]any{"query": query}
	if vars != nil {
		payload["variables"] = vars
	}
	b, _ := json.Marshal(payload)
	req, _ := http.NewRequest(http.MethodPost, srvURL+"/graphql", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("graphql call failed: %v", err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestEvalTokenOmitsAllergensKeepsBehavior(t *testing.T) {
	deps := buildServer(testConfig(), platform.NewLogger(io.Discard, slog.LevelError))
	seedMinimalCatalog(deps)
	srv := httptest.NewServer(deps.handler)
	defer srv.Close()

	// Omit "allergens" completely.
	tok, uid := mintToken(t, srv.URL, `{"diet":"veg","approval_mode":"preview_id_only"}`)
	u, ok := deps.store.GetUser(uid)
	if !ok || !u.AllergenProfileCompleted {
		t.Fatalf("eval user must have AllergenProfileCompleted=true even when allergens omitted, got %+v ok=%v", u, ok)
	}

	// Browse, add_to_cart, preview_order, place_order all succeed.
	_, isErr, searchOut, _ := callMCP(t, srv.URL, tok, "", "search_restaurants", map[string]any{})
	if isErr || searchOut["total_returned"].(float64) < 1 {
		t.Fatalf("search_restaurants failed: isErr=%v out=%v", isErr, searchOut)
	}
	_, isErr, menuOut, _ := callMCP(t, srv.URL, tok, "", "get_menu", map[string]any{"restaurant_id": "R001"})
	if isErr || len(menuOut["dishes"].([]any)) < 1 {
		t.Fatalf("get_menu failed: isErr=%v out=%v", isErr, menuOut)
	}
	_, isErr, cartOut, _ := callMCP(t, srv.URL, tok, "", "add_to_cart", map[string]any{"dish_id": "D0001", "quantity": 1})
	if isErr {
		t.Fatalf("add_to_cart failed: %v", cartOut)
	}
	_, isErr, prevOut, _ := callMCP(t, srv.URL, tok, "", "preview_order", map[string]any{})
	if isErr {
		t.Fatalf("preview_order failed: %v", prevOut)
	}
	confID := prevOut["confirmation_id"].(string)
	_, isErr, ordOut, _ := callMCP(t, srv.URL, tok, "", "place_order", map[string]any{"confirmation_id": confID})
	if isErr || ordOut["status"] != "PLACED" {
		t.Fatalf("place_order failed: isErr=%v out=%v", isErr, ordOut)
	}
}

func TestWorkOSDiscoveryAndHeaderToggle(t *testing.T) {
	t.Run("disabled when MCP_OAUTH_ISSUER empty", func(t *testing.T) {
		cfg := testConfig()
		cfg.MCPOAuthIssuer = ""
		cfg.MCPOAuthResourceURL = ""
		deps := buildServer(cfg, platform.NewLogger(io.Discard, slog.LevelError))
		srv := httptest.NewServer(deps.handler)
		defer srv.Close()

		for _, p := range []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp"} {
			resp, err := http.Get(srv.URL + p)
			if err != nil {
				t.Fatalf("GET %s: %v", p, err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusNotFound {
				t.Fatalf("GET %s: expected 404 when disabled, got %d", p, resp.StatusCode)
			}
		}

		code, _, _, wwwAuth := callMCP(t, srv.URL, "", "", "view_cart", map[string]any{})
		if code != http.StatusUnauthorized || wwwAuth != `Bearer realm="twiggy-mcp"` {
			t.Fatalf("expected bare WWW-Authenticate when disabled, got %d %q", code, wwwAuth)
		}
	})

	t.Run("enabled when MCP_OAUTH_ISSUER and resource URL set", func(t *testing.T) {
		cfg := testConfig()
		cfg.MCPOAuthIssuer = "https://auth.example.test"
		cfg.MCPOAuthResourceURL = "https://api.example.test/mcp"
		deps := buildServer(cfg, platform.NewLogger(io.Discard, slog.LevelError))
		srv := httptest.NewServer(deps.handler)
		defer srv.Close()

		for _, p := range []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp"} {
			resp, err := http.Get(srv.URL + p)
			if err != nil {
				t.Fatalf("GET %s: %v", p, err)
			}
			var meta struct {
				Resource               string   `json:"resource"`
				AuthorizationServers   []string `json:"authorization_servers"`
				ScopesSupported        []string `json:"scopes_supported"`
				BearerMethodsSupported []string `json:"bearer_methods_supported"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&meta); err != nil {
				_ = resp.Body.Close()
				t.Fatalf("decode %s: %v", p, err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("GET %s: expected 200, got %d", p, resp.StatusCode)
			}
			if meta.Resource != cfg.MCPOAuthResourceURL {
				t.Fatalf("GET %s: resource=%q want %q", p, meta.Resource, cfg.MCPOAuthResourceURL)
			}
			if len(meta.AuthorizationServers) != 1 || meta.AuthorizationServers[0] != cfg.MCPOAuthIssuer {
				t.Fatalf("GET %s: authorization_servers=%v", p, meta.AuthorizationServers)
			}
			wantScopes := []string{"openid", "profile", "email", "offline_access"}
			if strings.Join(meta.ScopesSupported, ",") != strings.Join(wantScopes, ",") {
				t.Fatalf("GET %s: scopes_supported=%v want %v", p, meta.ScopesSupported, wantScopes)
			}
			if len(meta.BearerMethodsSupported) != 1 || meta.BearerMethodsSupported[0] != "header" {
				t.Fatalf("GET %s: unexpected metadata %+v", p, meta)
			}
		}

		// Preflight OPTIONS and GET on RFC 9728 metadata + OPTIONS on /mcp must allow exact connector origins.
		for _, allowedOrigin := range []string{"https://chatgpt.com", "https://claude.ai"} {
			reqMetaOpt, _ := http.NewRequest(http.MethodOptions, srv.URL+"/.well-known/oauth-protected-resource/mcp", nil)
			reqMetaOpt.Header.Set("Origin", allowedOrigin)
			reqMetaOpt.Header.Set("Access-Control-Request-Method", "GET")
			respMetaOpt, err := http.DefaultClient.Do(reqMetaOpt)
			if err != nil {
				t.Fatalf("OPTIONS metadata origin %s: %v", allowedOrigin, err)
			}
			_ = respMetaOpt.Body.Close()
			if respMetaOpt.StatusCode != http.StatusNoContent || respMetaOpt.Header.Get("Access-Control-Allow-Origin") != allowedOrigin {
				t.Fatalf("OPTIONS metadata origin %s: got status=%d acao=%q, want 204 %q", allowedOrigin, respMetaOpt.StatusCode, respMetaOpt.Header.Get("Access-Control-Allow-Origin"), allowedOrigin)
			}

			reqMetaGet, _ := http.NewRequest(http.MethodGet, srv.URL+"/.well-known/oauth-protected-resource/mcp", nil)
			reqMetaGet.Header.Set("Origin", allowedOrigin)
			respMetaGet, err := http.DefaultClient.Do(reqMetaGet)
			if err != nil {
				t.Fatalf("GET metadata origin %s: %v", allowedOrigin, err)
			}
			_ = respMetaGet.Body.Close()
			if respMetaGet.StatusCode != http.StatusOK || respMetaGet.Header.Get("Access-Control-Allow-Origin") != allowedOrigin {
				t.Fatalf("GET metadata origin %s: got status=%d acao=%q, want 200 %q", allowedOrigin, respMetaGet.StatusCode, respMetaGet.Header.Get("Access-Control-Allow-Origin"), allowedOrigin)
			}

			reqMCPOpt, _ := http.NewRequest(http.MethodOptions, srv.URL+"/mcp", nil)
			reqMCPOpt.Header.Set("Origin", allowedOrigin)
			reqMCPOpt.Header.Set("Access-Control-Request-Method", "POST")
			reqMCPOpt.Header.Set("Access-Control-Request-Headers", "authorization,content-type,mcp-session-id,mcp-protocol-version")
			respMCPOpt, err := http.DefaultClient.Do(reqMCPOpt)
			if err != nil {
				t.Fatalf("OPTIONS /mcp origin %s: %v", allowedOrigin, err)
			}
			_ = respMCPOpt.Body.Close()
			acah := strings.ToLower(respMCPOpt.Header.Get("Access-Control-Allow-Headers"))
			if respMCPOpt.StatusCode != http.StatusNoContent || respMCPOpt.Header.Get("Access-Control-Allow-Origin") != allowedOrigin {
				t.Fatalf("OPTIONS /mcp origin %s: got status=%d acao=%q, want 204 %q", allowedOrigin, respMCPOpt.StatusCode, respMCPOpt.Header.Get("Access-Control-Allow-Origin"), allowedOrigin)
			}
			if !strings.Contains(acah, "mcp-session-id") || !strings.Contains(acah, "mcp-protocol-version") {
				t.Fatalf("OPTIONS /mcp origin %s: Access-Control-Allow-Headers=%q missing mcp-session-id or mcp-protocol-version", allowedOrigin, acah)
			}
		}

		// Lookalike and arbitrary origins remain forbidden on OPTIONS /mcp and metadata.
		for _, blockedOrigin := range []string{"https://chatgpt.com.evil.example", "https://evil.example"} {
			for _, path := range []string{"/mcp", "/.well-known/oauth-protected-resource/mcp"} {
				reqOpt, _ := http.NewRequest(http.MethodOptions, srv.URL+path, nil)
				reqOpt.Header.Set("Origin", blockedOrigin)
				reqOpt.Header.Set("Access-Control-Request-Method", "POST")
				respOpt, err := http.DefaultClient.Do(reqOpt)
				if err != nil {
					t.Fatalf("OPTIONS %s origin %s: %v", path, blockedOrigin, err)
				}
				_ = respOpt.Body.Close()
				if respOpt.StatusCode != http.StatusForbidden {
					t.Fatalf("OPTIONS %s origin %s: expected 403, got %d", path, blockedOrigin, respOpt.StatusCode)
				}
			}
		}

		// Preflight OPTIONS /agent/stream must still reject connector origins.
		reqAgentOpt, _ := http.NewRequest(http.MethodOptions, srv.URL+"/agent/stream", nil)
		reqAgentOpt.Header.Set("Origin", "https://chatgpt.com")
		reqAgentOpt.Header.Set("Access-Control-Request-Method", "POST")
		respAgentOpt, err := http.DefaultClient.Do(reqAgentOpt)
		if err != nil {
			t.Fatalf("OPTIONS /agent/stream origin check: %v", err)
		}
		_ = respAgentOpt.Body.Close()
		if respAgentOpt.StatusCode != http.StatusForbidden {
			t.Fatalf("OPTIONS /agent/stream origin https://chatgpt.com: expected 403, got %d", respAgentOpt.StatusCode)
		}

		// Expo Hosting (*.expo.app) and local Expo web dev origins must pass CORS preflight
		// with credentials, PUT/PATCH/DELETE methods, and Mcp-Session-Id across all routes.
		for _, webOrigin := range []string{
			"https://twiggy-genie.expo.app",
			"https://twiggy-genie--preview123.expo.app",
			"http://localhost:8081",
			"http://localhost:19006",
		} {
			for _, route := range []string{"/graphql", "/mcp", "/agent/stream"} {
				reqWebOpt, _ := http.NewRequest(http.MethodOptions, srv.URL+route, nil)
				reqWebOpt.Header.Set("Origin", webOrigin)
				reqWebOpt.Header.Set("Access-Control-Request-Method", "POST")
				reqWebOpt.Header.Set("Access-Control-Request-Headers", "content-type,authorization,mcp-session-id")
				respWebOpt, err := http.DefaultClient.Do(reqWebOpt)
				if err != nil {
					t.Fatalf("OPTIONS %s origin %s: %v", route, webOrigin, err)
				}
				_ = respWebOpt.Body.Close()
				if respWebOpt.StatusCode != http.StatusNoContent {
					t.Fatalf("OPTIONS %s origin %s: expected 204, got %d", route, webOrigin, respWebOpt.StatusCode)
				}
				if got := respWebOpt.Header.Get("Access-Control-Allow-Origin"); got != webOrigin {
					t.Fatalf("OPTIONS %s origin %s: ACAO=%q", route, webOrigin, got)
				}
				if got := respWebOpt.Header.Get("Access-Control-Allow-Credentials"); got != "true" {
					t.Fatalf("OPTIONS %s origin %s: ACAC=%q want true", route, webOrigin, got)
				}
				acam := respWebOpt.Header.Get("Access-Control-Allow-Methods")
				for _, m := range []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"} {
					if !strings.Contains(acam, m) {
						t.Fatalf("OPTIONS %s origin %s: ACAM=%q missing %s", route, webOrigin, acam, m)
					}
				}
				if !strings.Contains(strings.ToLower(respWebOpt.Header.Get("Access-Control-Allow-Headers")), "mcp-session-id") {
					t.Fatalf("OPTIONS %s origin %s: ACAH missing mcp-session-id", route, webOrigin)
				}
				if !strings.Contains(strings.ToLower(respWebOpt.Header.Get("Access-Control-Expose-Headers")), "mcp-session-id") {
					t.Fatalf("OPTIONS %s origin %s: ACEH missing mcp-session-id", route, webOrigin)
				}
			}
		}

		// Lookalike and HTTP (non-HTTPS) expo.app origins must remain forbidden everywhere.
		for _, badOrigin := range []string{
			"https://evil.expo.app.evil.com",
			"https://expo.app.evil.com",
			"http://twiggy-genie.expo.app",
			"https://twiggy-genie.expo.app:8443",
		} {
			for _, route := range []string{"/graphql", "/mcp", "/agent/stream"} {
				reqBad, _ := http.NewRequest(http.MethodOptions, srv.URL+route, nil)
				reqBad.Header.Set("Origin", badOrigin)
				reqBad.Header.Set("Access-Control-Request-Method", "POST")
				respBad, err := http.DefaultClient.Do(reqBad)
				if err != nil {
					t.Fatalf("OPTIONS %s origin %s: %v", route, badOrigin, err)
				}
				_ = respBad.Body.Close()
				if respBad.StatusCode != http.StatusForbidden {
					t.Fatalf("OPTIONS %s origin %s: expected 403, got %d", route, badOrigin, respBad.StatusCode)
				}
			}
		}

		// Exact-match connector origins are permitted on /mcp when OAuth is enabled.
		for _, allowedOrigin := range []string{"https://chatgpt.com", "https://claude.ai"} {
			req, _ := http.NewRequest(http.MethodPost, srv.URL+"/mcp", strings.NewReader(`{}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", allowedOrigin)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("POST /mcp origin %s: %v", allowedOrigin, err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("POST /mcp origin %s: expected 401 (origin allowed, auth required), got %d", allowedOrigin, resp.StatusCode)
			}
		}
		// Lookalike and arbitrary origins remain forbidden on /mcp.
		for _, blockedOrigin := range []string{"https://chatgpt.com.evil.example", "https://evil.example"} {
			req, _ := http.NewRequest(http.MethodPost, srv.URL+"/mcp", strings.NewReader(`{}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", blockedOrigin)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("POST /mcp origin %s: %v", blockedOrigin, err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusForbidden {
				t.Fatalf("POST /mcp origin %s: expected 403, got %d", blockedOrigin, resp.StatusCode)
			}
		}
		// Non-MCP endpoints (/agent/stream) must NOT accept third-party connector origins.
		reqAgent, _ := http.NewRequest(http.MethodPost, srv.URL+"/agent/stream", strings.NewReader(`{}`))
		reqAgent.Header.Set("Content-Type", "application/json")
		reqAgent.Header.Set("Origin", "https://chatgpt.com")
		respAgent, err := http.DefaultClient.Do(reqAgent)
		if err != nil {
			t.Fatalf("POST /agent/stream origin check: %v", err)
		}
		_ = respAgent.Body.Close()
		if respAgent.StatusCode != http.StatusForbidden {
			t.Fatalf("POST /agent/stream origin https://chatgpt.com: expected 403, got %d", respAgent.StatusCode)
		}

		code, _, _, wwwAuth := callMCP(t, srv.URL, "", "", "view_cart", map[string]any{})
		wantMeta := `resource_metadata="https://api.example.test/.well-known/oauth-protected-resource/mcp"`
		if code != http.StatusUnauthorized || !strings.Contains(wwwAuth, wantMeta) {
			t.Fatalf("expected WWW-Authenticate containing %s, got %d %q", wantMeta, code, wwwAuth)
		}
	})
}

func TestWorkOSJWTRejectedOutsideMCP(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	jwks := startTestWorkOSJWKS(t, "k1", &priv.PublicKey)
	defer jwks.Close()

	cfg := testConfig()
	cfg.MCPOAuthIssuer = "https://auth.example.test"
	cfg.MCPOAuthResourceURL = "https://api.example.test/mcp"
	fake := agent.NewFakeProvider()
	deps := buildServerWithProvider(cfg, platform.NewLogger(io.Discard, slog.LevelError), fake)
	deps.workOSVerifier.SetJWKSURL(jwks.URL)
	seedMinimalCatalog(deps)
	srv := httptest.NewServer(deps.handler)
	defer srv.Close()

	now := time.Now().UTC()
	jwt := signWorkOSTestToken(t, priv, "k1", map[string]any{
		"iss":            cfg.MCPOAuthIssuer,
		"aud":            cfg.MCPOAuthResourceURL,
		"sub":            "workos-sub-outside",
		"email":          "outside@example.com",
		"email_verified": true,
		"iat":            now.Add(-time.Minute).Unix(),
		"exp":            now.Add(10 * time.Minute).Unix(),
	})

	// Accepted on /mcp.
	code, isErr, _, _ := callMCP(t, srv.URL, jwt, "", "view_cart", map[string]any{})
	if code != http.StatusOK || isErr {
		t.Fatalf("expected WorkOS JWT to succeed on /mcp, got code=%d isErr=%v", code, isErr)
	}

	// Rejected on /api/me.
	reqMe, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/me", nil)
	reqMe.Header.Set("Authorization", "Bearer "+jwt)
	respMe, err := http.DefaultClient.Do(reqMe)
	if err != nil {
		t.Fatal(err)
	}
	_ = respMe.Body.Close()
	if respMe.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on /api/me for WorkOS JWT, got %d", respMe.StatusCode)
	}

	// Rejected on /agent/stream.
	reqAgent, _ := http.NewRequest(http.MethodPost, srv.URL+"/agent/stream", strings.NewReader(`{"session_id":"s1","message":"hi"}`))
	reqAgent.Header.Set("Content-Type", "application/json")
	reqAgent.Header.Set("Authorization", "Bearer "+jwt)
	respAgent, err := http.DefaultClient.Do(reqAgent)
	if err != nil {
		t.Fatal(err)
	}
	_ = respAgent.Body.Close()
	if respAgent.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on /agent/stream for WorkOS JWT, got %d", respAgent.StatusCode)
	}

	// Rejected on /graphql (@auth).
	_, gqlOut := workOSGQLCall(t, srv.URL, jwt, `query { me { id } }`, nil)
	errs, _ := gqlOut["errors"].([]any)
	if len(errs) == 0 {
		t.Fatalf("expected GraphQL UNAUTHENTICATED for WorkOS JWT, got %+v", gqlOut)
	}
	ext := errs[0].(map[string]any)["extensions"].(map[string]any)
	if ext["code"] != string(domain.ErrUnauthenticated) {
		t.Fatalf("expected UNAUTHENTICATED code on /graphql, got %+v", ext)
	}
}

func TestWorkOSExistingBearerAuthUnchanged(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	jwks := startTestWorkOSJWKS(t, "k1", &priv.PublicKey)
	defer jwks.Close()

	cfg := testConfig()
	cfg.MCPOAuthIssuer = "https://auth.example.test"
	cfg.MCPOAuthResourceURL = "https://api.example.test/mcp"
	deps := buildServer(cfg, platform.NewLogger(io.Discard, slog.LevelError))
	deps.workOSVerifier.SetJWKSURL(jwks.URL)
	seedMinimalCatalog(deps)
	srv := httptest.NewServer(deps.handler)
	defer srv.Close()

	// twg_evl_* token works on /mcp.
	evlTok, _ := mintToken(t, srv.URL, `{"diet":"veg"}`)
	if code, isErr, _, _ := callMCP(t, srv.URL, evlTok, "", "view_cart", map[string]any{}); code != http.StatusOK || isErr {
		t.Fatalf("twg_evl_ failed on /mcp: code=%d isErr=%v", code, isErr)
	}

	// twg_ses_* token works on /mcp.
	_, su := workOSGQLCall(t, srv.URL, "", `mutation { signUp(email:"ses@example.com",password:"strong-pass-123",name:"Ses",city:"Bengaluru") { token } }`, nil)
	sesTok := su["data"].(map[string]any)["signUp"].(map[string]any)["token"].(string)
	if code, isErr, _, _ := callMCP(t, srv.URL, sesTok, "", "view_cart", map[string]any{}); code != http.StatusOK || isErr {
		t.Fatalf("twg_ses_ failed on /mcp: code=%d isErr=%v", code, isErr)
	}

	// twg_pat_* token works on /mcp.
	_, patOut := workOSGQLCall(t, srv.URL, sesTok, `mutation { createPersonalAccessToken(name:"ide") { secret } }`, nil)
	patTok := patOut["data"].(map[string]any)["createPersonalAccessToken"].(map[string]any)["secret"].(string)
	if code, isErr, _, _ := callMCP(t, srv.URL, patTok, "", "view_cart", map[string]any{}); code != http.StatusOK || isErr {
		t.Fatalf("twg_pat_ failed on /mcp: code=%d isErr=%v", code, isErr)
	}
}

func TestWorkOSApprovalStillEnforced(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	jwks := startTestWorkOSJWKS(t, "k1", &priv.PublicKey)
	defer jwks.Close()

	cfg := testConfig()
	cfg.MCPOAuthIssuer = "https://auth.example.test"
	cfg.MCPOAuthResourceURL = "https://api.example.test/mcp"
	var logs bytes.Buffer
	deps := buildServer(cfg, platform.NewLogger(&logs, slog.LevelInfo))
	deps.workOSVerifier.SetJWKSURL(jwks.URL)
	seedMinimalCatalog(deps)
	srv := httptest.NewServer(deps.handler)
	defer srv.Close()

	// Pre-register an onboarded passwordless explicit_app user with verified email.
	// Verified external-to-external linking is allowed, while silent linking onto
	// password-based accounts is refused (checked below).
	memAuth, ok := deps.authStore.(*auth.MemoryStore)
	if !ok {
		t.Fatal("expected MemoryStore authenticator")
	}
	sess, err := memAuth.SignInExternal(context.Background(), "google", "google-sub-explicit", "explicit@example.com", "Exp", "Bengaluru")
	if err != nil {
		t.Fatalf("SignInExternal failed: %v", err)
	}
	_, _ = workOSGQLCall(t, srv.URL, sess.Token, `mutation { updateProfile(input: { allergens: [] }) { id allergenProfileCompleted } }`, nil)

	// Mint WorkOS JWT with spoofed approval_mode / diet / allergen claims.
	now := time.Now().UTC()
	jwt := signWorkOSTestToken(t, priv, "k1", map[string]any{
		"iss":                        cfg.MCPOAuthIssuer,
		"aud":                        cfg.MCPOAuthResourceURL,
		"sub":                        "workos-sub-explicit",
		"email":                      "explicit@example.com",
		"email_verified":             true,
		"approval_mode":              string(auth.ApprovalModePreviewIDOnly),
		"diet":                       "NONVEG",
		"allergen_profile_completed": true,
		"iat":                        now.Add(-time.Minute).Unix(),
		"exp":                        now.Add(10 * time.Minute).Unix(),
	})

	code, isErr, cartOut, _ := callMCP(t, srv.URL, jwt, "", "add_to_cart", map[string]any{"dish_id": "D0001", "quantity": 1})
	if code != http.StatusOK || isErr {
		t.Fatalf("add_to_cart failed: code=%d out=%v", code, cartOut)
	}
	code, isErr, prevOut, _ := callMCP(t, srv.URL, jwt, "", "preview_order", map[string]any{})
	if code != http.StatusOK || isErr {
		t.Fatalf("preview_order failed: code=%d out=%v", code, prevOut)
	}
	confID, _ := prevOut["confirmation_id"].(string)
	if confID == "" {
		t.Fatalf("missing confirmation_id in preview_order response: %v", prevOut)
	}

	// Must still enforce explicit_app approval despite spoofed JWT claim.
	code, isErr, ordOut, _ := callMCP(t, srv.URL, jwt, "", "place_order", map[string]any{"confirmation_id": confID})
	if code != http.StatusOK || !isErr || ordOut["code"] != "CONFIRMATION_REQUIRED" {
		t.Fatalf("expected CONFIRMATION_REQUIRED for explicit_app user via WorkOS JWT, got code=%d isErr=%v out=%v", code, isErr, ordOut)
	}

	// Password-based accounts must reject silent WorkOS email linking (H-1).
	_, _ = workOSGQLCall(t, srv.URL, "", `mutation { signUp(email:"pw-explicit@example.com",password:"strong-pass-123",name:"PwExp",city:"Bengaluru") { token } }`, nil)
	pwJWT := signWorkOSTestToken(t, priv, "k1", map[string]any{
		"iss":            cfg.MCPOAuthIssuer,
		"aud":            cfg.MCPOAuthResourceURL,
		"sub":            "workos-sub-pw-explicit",
		"email":          "pw-explicit@example.com",
		"email_verified": true,
		"iat":            now.Add(-time.Minute).Unix(),
		"exp":            now.Add(10 * time.Minute).Unix(),
	})
	if code, _, _, _ := callMCP(t, srv.URL, pwJWT, "", "view_cart", map[string]any{}); code != http.StatusUnauthorized {
		t.Fatalf("expected HTTP 401 when WorkOS JWT tries to silently link onto password account, got %d", code)
	}

	// Verify raw JWT never leaked into logs.
	if strings.Contains(logs.String(), jwt) || strings.Contains(logs.String(), pwJWT) {
		t.Fatal("raw WorkOS JWT leaked into server logs")
	}
}

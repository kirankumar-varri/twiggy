package auth

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kirankumar-varri/twiggy/internal/domain"
)

func mustGenerateTestKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rsa key: %v", err)
	}
	return k
}

func startJWKSServer(t *testing.T, keys map[string]*rsa.PublicKey) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		type jwk struct {
			Kty string `json:"kty"`
			Alg string `json:"alg"`
			Use string `json:"use"`
			Kid string `json:"kid"`
			N   string `json:"n"`
			E   string `json:"e"`
		}
		out := make([]jwk, 0, len(keys))
		for kid, pub := range keys {
			out = append(out, jwk{
				Kty: "RSA",
				Alg: "RS256",
				Use: "sig",
				Kid: kid,
				N:   base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
				E:   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes()),
			})
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "public, max-age=300")
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": out})
	}))
}

func signTestJWT(t *testing.T, priv *rsa.PrivateKey, alg, kid string, claims map[string]any) string {
	t.Helper()
	hdrJSON, _ := json.Marshal(map[string]string{"alg": alg, "kid": kid, "typ": "JWT"})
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

func TestGoogleIDTokenVerifierSecurityCases(t *testing.T) {
	goodKey := mustGenerateTestKey(t)
	otherKey := mustGenerateTestKey(t)
	jwks := startJWKSServer(t, map[string]*rsa.PublicKey{"kid-1": &goodKey.PublicKey})
	defer jwks.Close()

	now := time.Unix(1766000000, 0).UTC()
	verifier := NewGoogleIDTokenVerifier([]string{"client-app-1.apps.googleusercontent.com"})
	verifier.SetJWKSURL(jwks.URL)
	verifier.SetClock(func() time.Time { return now })

	baseClaims := func() map[string]any {
		return map[string]any{
			"iss":            "https://accounts.google.com",
			"aud":            "client-app-1.apps.googleusercontent.com",
			"sub":            "google-sub-123",
			"email":          "Asha@Example.com",
			"email_verified": true,
			"name":           "Asha Rao",
			"iat":            now.Add(-time.Minute).Unix(),
			"exp":            now.Add(10 * time.Minute).Unix(),
		}
	}

	t.Run("valid token", func(t *testing.T) {
		tok := signTestJWT(t, goodKey, "RS256", "kid-1", baseClaims())
		got, err := verifier.Verify(context.Background(), tok)
		if err != nil {
			t.Fatalf("expected valid token, got %v", err)
		}
		if got.Subject != "google-sub-123" || got.Email != "asha@example.com" || got.Name != "Asha Rao" {
			t.Fatalf("unexpected claims: %+v", got)
		}
	})

	t.Run("forged signature", func(t *testing.T) {
		tok := signTestJWT(t, otherKey, "RS256", "kid-1", baseClaims())
		if _, err := verifier.Verify(context.Background(), tok); err == nil {
			t.Fatal("expected forged signature rejection")
		}
	})

	t.Run("alg none rejected", func(t *testing.T) {
		tok := signTestJWT(t, goodKey, "none", "kid-1", baseClaims())
		if _, err := verifier.Verify(context.Background(), tok); err == nil {
			t.Fatal("expected alg none rejection")
		}
	})

	t.Run("hs256 downgrade rejected", func(t *testing.T) {
		tok := signTestJWT(t, goodKey, "HS256", "kid-1", baseClaims())
		if _, err := verifier.Verify(context.Background(), tok); err == nil {
			t.Fatal("expected HS256 rejection")
		}
	})

	t.Run("expired token rejected", func(t *testing.T) {
		c := baseClaims()
		c["exp"] = now.Add(-5 * time.Minute).Unix()
		tok := signTestJWT(t, goodKey, "RS256", "kid-1", c)
		if _, err := verifier.Verify(context.Background(), tok); err == nil {
			t.Fatal("expected expired token rejection")
		}
	})

	t.Run("wrong audience rejected", func(t *testing.T) {
		c := baseClaims()
		c["aud"] = "evil-other-app.apps.googleusercontent.com"
		tok := signTestJWT(t, goodKey, "RS256", "kid-1", c)
		if _, err := verifier.Verify(context.Background(), tok); err == nil {
			t.Fatal("expected wrong audience rejection")
		}
	})

	t.Run("wrong issuer rejected", func(t *testing.T) {
		c := baseClaims()
		c["iss"] = "https://evil.example.com"
		tok := signTestJWT(t, goodKey, "RS256", "kid-1", c)
		if _, err := verifier.Verify(context.Background(), tok); err == nil {
			t.Fatal("expected wrong issuer rejection")
		}
	})

	t.Run("unverified email rejected", func(t *testing.T) {
		c := baseClaims()
		c["email_verified"] = false
		tok := signTestJWT(t, goodKey, "RS256", "kid-1", c)
		if _, err := verifier.Verify(context.Background(), tok); err == nil {
			t.Fatal("expected unverified email rejection")
		}
	})

	t.Run("unknown kid rejected", func(t *testing.T) {
		tok := signTestJWT(t, goodKey, "RS256", "kid-missing", baseClaims())
		if _, err := verifier.Verify(context.Background(), tok); err == nil {
			t.Fatal("expected unknown kid rejection")
		}
	})
}

func TestGoogleAuthHandlerIsolationAndNoTokenStorage(t *testing.T) {
	goodKey := mustGenerateTestKey(t)
	jwks := startJWKSServer(t, map[string]*rsa.PublicKey{"kid-1": &goodKey.PublicKey})
	defer jwks.Close()

	now := time.Now().UTC()
	verifier := NewGoogleIDTokenVerifier([]string{"client-app-1.apps.googleusercontent.com"})
	verifier.SetJWKSURL(jwks.URL)

	store := NewMemoryStore(NewPasswordHasher(), nil)

	// Disabled verifier fails closed with 503.
	disabledHandler := GoogleAuthHandler(store, NewGoogleIDTokenVerifier(nil), nil)
	rrDisabled := httptest.NewRecorder()
	disabledHandler.ServeHTTP(rrDisabled, httptest.NewRequest(http.MethodPost, "/api/auth/google", bytes.NewBufferString(`{"id_token":"x"}`)))
	if rrDisabled.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when disabled, got %d", rrDisabled.Code)
	}

	// Rate limit returns 429.
	limitedHandler := GoogleAuthHandler(store, verifier, func(string) bool { return false })
	rrLimited := httptest.NewRecorder()
	limitedHandler.ServeHTTP(rrLimited, httptest.NewRequest(http.MethodPost, "/api/auth/google", bytes.NewBufferString(`{"id_token":"x"}`)))
	if rrLimited.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 when rate limited, got %d", rrLimited.Code)
	}

	// Valid sign-in creates a user session and returns a bearer token accepted by Authenticate.
	idTok := signTestJWT(t, goodKey, "RS256", "kid-1", map[string]any{
		"iss":            "https://accounts.google.com",
		"aud":            "client-app-1.apps.googleusercontent.com",
		"sub":            "sub-happy-1",
		"email":          "priya@example.com",
		"email_verified": true,
		"name":           "Priya",
		"iat":            now.Add(-time.Minute).Unix(),
		"exp":            now.Add(10 * time.Minute).Unix(),
	})
	handler := GoogleAuthHandler(store, verifier, nil)
	reqBody, _ := json.Marshal(map[string]string{"id_token": idTok, "city": "Mumbai"})
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/api/auth/google", bytes.NewReader(reqBody)))
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	var payload SessionPayload
	if err := json.Unmarshal(rr.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode session: %v", err)
	}
	if payload.Token == "" || payload.Token == idTok || strings.Contains(rr.Body.String(), idTok) {
		t.Fatal("raw google id token must never be echoed or reused as session token")
	}
	p, err := store.Authenticate(context.Background(), payload.Token)
	if err != nil || p.Kind != PrincipalUser || p.ApprovalMode != ApprovalModeExplicitApp {
		t.Fatalf("unexpected principal: %+v err=%v", p, err)
	}

	// Same subject maps to same user ID.
	p2, err := store.SignInExternal(context.Background(), "google", "sub-happy-1", "priya@example.com", "Priya", "Mumbai")
	if err != nil || p2.User.ID != payload.User.ID {
		t.Fatalf("expected same user id on repeat sign-in, got %s vs %s err=%v", p2.User.ID, payload.User.ID, err)
	}

	// Cannot link onto an eval account.
	evalUser, _, _, err := store.CreateEvalPrincipal(domain.User{Diet: domain.DietVeg, City: "Bengaluru", ApprovalMode: ApprovalModeExplicitApp}, 30*time.Minute, 10)
	if err != nil {
		t.Fatalf("create eval user: %v", err)
	}
	if _, err := store.SignInExternal(context.Background(), "google", "sub-evil-eval", evalUser.Email, "Evil", "Bengaluru"); err == nil {
		t.Fatal("expected external sign-in to refuse linking onto eval account")
	}
}

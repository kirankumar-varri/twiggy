package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kirankumar-varri/twiggy/internal/domain"
)

func TestH1_NoPreAccountTakeoverOnUnverifiedPasswordAccounts(t *testing.T) {
	store := NewMemoryStore(NewArgon2Hasher(), nil)
	reg, err := store.RegisterUser("victim@example.com", "attacker-chosen-pass", "PreRegistered", "Bengaluru")
	if err != nil {
		t.Fatalf("register user: %v", err)
	}

	// Google verified email matching existing password account MUST NOT silently link.
	if _, err := store.SignInExternal(context.Background(), "google", "google-sub-victim", "victim@example.com", "Real Victim", "Bengaluru"); err == nil {
		t.Fatalf("Google SignInExternal MUST refuse auto-linking onto existing password account %s", reg.User.ID)
	} else if de, ok := domain.AsDomainError(err); !ok || de.Code != domain.ErrForbidden {
		t.Fatalf("expected FORBIDDEN on Google pre-registered password link, got %v", err)
	}

	// WorkOS verified email matching existing password account MUST NOT silently link either.
	if _, err := store.ResolveExternalPrincipal(context.Background(), "workos", WorkOSClaims{
		Subject:       "workos-sub-victim",
		Email:         "victim@example.com",
		EmailVerified: true,
	}, "Bengaluru"); err == nil {
		t.Fatalf("WorkOS ResolveExternalPrincipal MUST refuse auto-linking onto existing password account %s", reg.User.ID)
	} else if de, ok := domain.AsDomainError(err); !ok || de.Code != domain.ErrForbidden {
		t.Fatalf("expected FORBIDDEN on WorkOS pre-registered password link, got %v", err)
	}
}

func TestH2_JWKSCooldownAndRSABounds(t *testing.T) {
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rsa key: %v", err)
	}
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "public, max-age=300")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"keys": []map[string]any{
				{
					"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "good-kid",
					"n": base64.RawURLEncoding.EncodeToString(rsaKey.N.Bytes()),
					"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(rsaKey.E)).Bytes()),
				},
			},
		})
	}))
	defer srv.Close()

	// Google verifier cooldown on unknown kids
	gv := NewGoogleIDTokenVerifier([]string{"client-1"})
	gv.SetJWKSURL(srv.URL)
	for i := 0; i < 5; i++ {
		_, _ = gv.getKey(context.Background(), "unknown-kid-"+string(rune('a'+i)))
	}
	if got := hits.Load(); got > 1 {
		t.Fatalf("Google JWKS cooldown failed: expected <=1 fetch for 5 unknown kids, got %d", got)
	}

	// WorkOS verifier cooldown on unknown kids
	hits.Store(0)
	wv := NewWorkOSJWTVerifier("https://example.authkit.app", "https://api.example/mcp")
	wv.SetJWKSURL(srv.URL)
	for i := 0; i < 5; i++ {
		_, _ = wv.getKey(context.Background(), "unknown-kid-"+string(rune('a'+i)))
	}
	if got := hits.Load(); got > 1 {
		t.Fatalf("WorkOS JWKS cooldown failed: expected <=1 fetch for 5 unknown kids, got %d", got)
	}

	// Reject weak RSA key (1024-bit) & bogus exponent
	weakKey, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatalf("generate weak key: %v", err)
	}
	weakSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"keys": []map[string]any{
				{
					"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "weak",
					"n": base64.RawURLEncoding.EncodeToString(weakKey.N.Bytes()),
					"e": base64.RawURLEncoding.EncodeToString(big.NewInt(65537).Bytes()),
				},
				{
					"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "bade",
					"n": base64.RawURLEncoding.EncodeToString(rsaKey.N.Bytes()),
					"e": base64.RawURLEncoding.EncodeToString([]byte{0x01, 0x00, 0x00, 0x00, 0x01}),
				},
			},
		})
	}))
	defer weakSrv.Close()

	gv2 := NewGoogleIDTokenVerifier([]string{"client-1"})
	gv2.SetJWKSURL(weakSrv.URL)
	gv2.SetClock(time.Now)
	if _, err := gv2.getKey(context.Background(), "weak"); err == nil {
		t.Fatalf("expected 1024-bit RSA key to be rejected")
	}
	if _, err := gv2.getKey(context.Background(), "bade"); err == nil {
		t.Fatalf("expected oversized RSA exponent to be rejected")
	}
}

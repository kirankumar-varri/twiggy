package auth

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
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

func mustGenerateECKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate ec key: %v", err)
	}
	return k
}

func startMixedJWKSServer(t *testing.T, rsaKeys map[string]*rsa.PublicKey, ecKeys map[string]*ecdsa.PublicKey) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		var out []map[string]string
		for kid, pub := range rsaKeys {
			out = append(out, map[string]string{
				"kty": "RSA",
				"alg": "RS256",
				"use": "sig",
				"kid": kid,
				"n":   base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
				"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes()),
			})
		}
		for kid, pub := range ecKeys {
			xb := make([]byte, 32)
			yb := make([]byte, 32)
			pub.X.FillBytes(xb)
			pub.Y.FillBytes(yb)
			out = append(out, map[string]string{
				"kty": "EC",
				"crv": "P-256",
				"alg": "ES256",
				"use": "sig",
				"kid": kid,
				"x":   base64.RawURLEncoding.EncodeToString(xb),
				"y":   base64.RawURLEncoding.EncodeToString(yb),
			})
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "public, max-age=300")
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": out})
	}))
}

func signTestES256JWT(t *testing.T, priv *ecdsa.PrivateKey, alg, kid string, claims map[string]any) string {
	t.Helper()
	hdrJSON, _ := json.Marshal(map[string]string{"alg": alg, "kid": kid, "typ": "JWT"})
	payJSON, _ := json.Marshal(claims)
	h := base64.RawURLEncoding.EncodeToString(hdrJSON)
	p := base64.RawURLEncoding.EncodeToString(payJSON)
	signingInput := h + "." + p
	digest := sha256.Sum256([]byte(signingInput))
	r, s, err := ecdsa.Sign(rand.Reader, priv, digest[:])
	if err != nil {
		t.Fatalf("sign es256 jwt: %v", err)
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func signTestHS256JWT(secret []byte, kid string, claims map[string]any) string {
	hdrJSON, _ := json.Marshal(map[string]string{"alg": "HS256", "kid": kid, "typ": "JWT"})
	payJSON, _ := json.Marshal(claims)
	h := base64.RawURLEncoding.EncodeToString(hdrJSON)
	p := base64.RawURLEncoding.EncodeToString(payJSON)
	signingInput := h + "." + p
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(signingInput))
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func signTestRS256JWT(t *testing.T, priv *rsa.PrivateKey, alg, kid string, claims map[string]any) string {
	t.Helper()
	hdrJSON, _ := json.Marshal(map[string]string{"alg": alg, "kid": kid, "typ": "JWT"})
	payJSON, _ := json.Marshal(claims)
	h := base64.RawURLEncoding.EncodeToString(hdrJSON)
	p := base64.RawURLEncoding.EncodeToString(payJSON)
	signingInput := h + "." + p
	digest := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatalf("sign rs256 jwt: %v", err)
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func TestWorkOSJWTVerifier(t *testing.T) {
	rsaKey := mustGenerateTestKey(t)
	otherRSAKey := mustGenerateTestKey(t)
	ecKey := mustGenerateECKey(t)
	otherECKey := mustGenerateECKey(t)

	jwks := startMixedJWKSServer(t,
		map[string]*rsa.PublicKey{"rsa-1": &rsaKey.PublicKey},
		map[string]*ecdsa.PublicKey{"ec-1": &ecKey.PublicKey},
	)
	defer jwks.Close()

	const issuer = "https://auth.example.test"
	const resource = "https://mcp.example.test/mcp"
	now := time.Unix(1766000000, 0).UTC()

	v := NewWorkOSJWTVerifier(issuer, resource)
	v.SetJWKSURL(jwks.URL)
	v.SetClock(func() time.Time { return now })

	base := func() map[string]any {
		return map[string]any{
			"iss":            issuer,
			"aud":            resource,
			"sub":            "user_01WORKOS",
			"email":          "Riya@Example.com",
			"email_verified": true,
			"name":           "Riya Sen",
			"iat":            now.Add(-time.Minute).Unix(),
			"exp":            now.Add(10 * time.Minute).Unix(),
		}
	}

	t.Run("valid RS256 string aud", func(t *testing.T) {
		tok := signTestRS256JWT(t, rsaKey, "RS256", "rsa-1", base())
		got, err := v.Verify(context.Background(), tok)
		if err != nil {
			t.Fatalf("expected valid RS256 token, got %v", err)
		}
		if got.Subject != "user_01WORKOS" || got.Email != "riya@example.com" || !got.EmailVerified {
			t.Fatalf("unexpected claims: %+v", got)
		}
	})

	t.Run("valid ES256 array aud", func(t *testing.T) {
		c := base()
		c["aud"] = []string{"https://other.example.test", resource}
		tok := signTestES256JWT(t, ecKey, "ES256", "ec-1", c)
		got, err := v.Verify(context.Background(), tok)
		if err != nil {
			t.Fatalf("expected valid ES256 token, got %v", err)
		}
		if got.Subject != "user_01WORKOS" {
			t.Fatalf("unexpected subject: %+v", got)
		}
	})

	t.Run("alg none rejected", func(t *testing.T) {
		tok := signTestRS256JWT(t, rsaKey, "none", "rsa-1", base())
		if _, err := v.Verify(context.Background(), tok); err == nil {
			t.Fatal("expected alg none rejection")
		}
	})

	t.Run("HS256 rejected", func(t *testing.T) {
		tok := signTestHS256JWT([]byte("symmetric-secret-key"), "rsa-1", base())
		if _, err := v.Verify(context.Background(), tok); err == nil {
			t.Fatal("expected HS256 rejection")
		}
	})

	t.Run("wrong RSA signature rejected", func(t *testing.T) {
		tok := signTestRS256JWT(t, otherRSAKey, "RS256", "rsa-1", base())
		if _, err := v.Verify(context.Background(), tok); err == nil {
			t.Fatal("expected wrong RSA signature rejection")
		}
	})

	t.Run("wrong EC signature rejected", func(t *testing.T) {
		tok := signTestES256JWT(t, otherECKey, "ES256", "ec-1", base())
		if _, err := v.Verify(context.Background(), tok); err == nil {
			t.Fatal("expected wrong EC signature rejection")
		}
	})

	t.Run("key type mismatch rejected", func(t *testing.T) {
		tok := signTestRS256JWT(t, rsaKey, "RS256", "ec-1", base())
		if _, err := v.Verify(context.Background(), tok); err == nil {
			t.Fatal("expected key type mismatch rejection")
		}
	})

	t.Run("expired rejected", func(t *testing.T) {
		c := base()
		c["exp"] = now.Add(-2 * time.Minute).Unix()
		tok := signTestRS256JWT(t, rsaKey, "RS256", "rsa-1", c)
		if _, err := v.Verify(context.Background(), tok); err == nil {
			t.Fatal("expected expired rejection")
		}
	})

	t.Run("future iat rejected", func(t *testing.T) {
		c := base()
		c["iat"] = now.Add(5 * time.Minute).Unix()
		tok := signTestRS256JWT(t, rsaKey, "RS256", "rsa-1", c)
		if _, err := v.Verify(context.Background(), tok); err == nil {
			t.Fatal("expected future iat rejection")
		}
	})

	t.Run("wrong iss rejected", func(t *testing.T) {
		c := base()
		c["iss"] = issuer + "/"
		tok := signTestRS256JWT(t, rsaKey, "RS256", "rsa-1", c)
		if _, err := v.Verify(context.Background(), tok); err == nil {
			t.Fatal("expected wrong iss rejection")
		}
	})

	t.Run("wrong aud rejected", func(t *testing.T) {
		c := base()
		c["aud"] = []string{resource + "/extra"}
		tok := signTestRS256JWT(t, rsaKey, "RS256", "rsa-1", c)
		if _, err := v.Verify(context.Background(), tok); err == nil {
			t.Fatal("expected wrong aud rejection")
		}
	})

	t.Run("missing sub rejected", func(t *testing.T) {
		c := base()
		c["sub"] = "   "
		tok := signTestRS256JWT(t, rsaKey, "RS256", "rsa-1", c)
		if _, err := v.Verify(context.Background(), tok); err == nil {
			t.Fatal("expected missing sub rejection")
		}
	})

	t.Run("missing email_verified defaults false", func(t *testing.T) {
		c := base()
		delete(c, "email_verified")
		tok := signTestRS256JWT(t, rsaKey, "RS256", "rsa-1", c)
		got, err := v.Verify(context.Background(), tok)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.EmailVerified {
			t.Fatal("expected EmailVerified=false when claim omitted")
		}
	})
}

func TestWorkOSNoUnverifiedEmailAutoLink(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore(NewPasswordHasher(), nil)
	var created []domain.User
	store.SetUserCreatedHook(func(u domain.User) {
		created = append(created, u)
	})

	reg, err := store.RegisterUser("existing@example.com", "strong-pass-123", "Existing", "Bengaluru")
	if err != nil {
		t.Fatalf("register existing user: %v", err)
	}
	if reg.User.AllergenProfileCompleted {
		t.Fatal("newly registered user must have AllergenProfileCompleted=false")
	}

	// Unverified email matching existing user -> fail closed (FORBIDDEN).
	if _, err := store.ResolveExternalPrincipal(ctx, "workos", WorkOSClaims{
		Subject:       "sub-unverified",
		Email:         "existing@example.com",
		EmailVerified: false,
	}, "Bengaluru"); err == nil {
		t.Fatal("expected unverified email auto-link rejection")
	} else if de, ok := domain.AsDomainError(err); !ok || de.Code != domain.ErrForbidden {
		t.Fatalf("expected FORBIDDEN, got %v", err)
	}

	// Verified email matching existing password account -> fail closed (prevents pre-account takeover, H-1).
	if _, err := store.ResolveExternalPrincipal(ctx, "workos", WorkOSClaims{
		Subject:       "sub-verified-pw",
		Email:         "existing@example.com",
		EmailVerified: true,
	}, "Bengaluru"); err == nil {
		t.Fatal("expected verified email auto-link onto password account to be rejected (H-1)")
	} else if de, ok := domain.AsDomainError(err); !ok || de.Code != domain.ErrForbidden {
		t.Fatalf("expected FORBIDDEN for password account link, got %v", err)
	}

	// Verified email matching existing passwordless external account -> links cleanly.
	pwless, err := store.SignInExternal(ctx, "google", "google-pwless-1", "pwless@example.com", "Pwless User", "Bengaluru")
	if err != nil {
		t.Fatalf("create passwordless google user: %v", err)
	}
	p, err := store.ResolveExternalPrincipal(ctx, "workos", WorkOSClaims{
		Subject:       "sub-verified-1",
		Email:         "pwless@example.com",
		EmailVerified: true,
	}, "Bengaluru")
	if err != nil {
		t.Fatalf("expected verified email link onto passwordless account to succeed, got %v", err)
	}
	if p.UserID != pwless.User.ID || p.Kind != PrincipalUser || p.ApprovalMode != ApprovalModeExplicitApp {
		t.Fatalf("unexpected linked principal: %+v", p)
	}

	// Verified email matching kind='eval' -> fail closed (never link eval account).
	evalUser, _, _, err := store.CreateEvalPrincipal(domain.User{
		Diet:         domain.DietVeg,
		City:         "Bengaluru",
		ApprovalMode: ApprovalModePreviewIDOnly,
	}, 30*time.Minute, 10)
	if err != nil {
		t.Fatalf("create eval principal: %v", err)
	}
	if !evalUser.AllergenProfileCompleted {
		t.Fatal("eval principal must have AllergenProfileCompleted=true")
	}
	if _, err := store.ResolveExternalPrincipal(ctx, "workos", WorkOSClaims{
		Subject:       "sub-evil-eval",
		Email:         evalUser.Email,
		EmailVerified: true,
	}, "Bengaluru"); err == nil {
		t.Fatal("expected eval account link rejection")
	} else if de, ok := domain.AsDomainError(err); !ok || de.Code != domain.ErrForbidden {
		t.Fatalf("expected FORBIDDEN for eval link, got %v", err)
	}

	// New user with no matching email -> created with safe defaults & AllergenProfileCompleted=false.
	pNew, err := store.ResolveExternalPrincipal(ctx, "workos", WorkOSClaims{
		Subject:       "sub-new-user",
		Email:         "newuser@example.com",
		EmailVerified: false,
		Name:          "New User",
	}, "Mumbai")
	if err != nil {
		t.Fatalf("expected new user creation, got %v", err)
	}
	last := created[len(created)-1]
	if last.ID != pNew.UserID || last.Kind != PrincipalUser || last.Diet != domain.DietVeg ||
		last.AllergenProfileCompleted || last.ApprovalMode != ApprovalModeExplicitApp || len(last.Allergens) != 0 {
		t.Fatalf("unexpected newly created user defaults: %+v", last)
	}

	// Repeat login with same (provider, sub) resolves the same user.
	pAgain, err := store.ResolveExternalPrincipal(ctx, "workos", WorkOSClaims{
		Subject: "sub-new-user",
	}, "Bengaluru")
	if err != nil || pAgain.UserID != pNew.UserID {
		t.Fatalf("expected repeat login to resolve %s, got %+v err=%v", pNew.UserID, pAgain, err)
	}

	// Default WorkOS access tokens omit email and email_verified unless a JWT template is configured.
	// Confirm such tokens NEVER silently link to an existing Twiggy account; they create an isolated
	// synthetic @oauth.local user with AllergenProfileCompleted=false and explicit_app approval mode.
	pNoEmail, err := store.ResolveExternalPrincipal(ctx, "workos", WorkOSClaims{
		Subject: "sub-no-email-default",
	}, "Pune")
	if err != nil {
		t.Fatalf("expected isolated user creation when email omitted, got %v", err)
	}
	if pNoEmail.UserID == reg.User.ID {
		t.Fatalf("token without email must never link to existing user %s", reg.User.ID)
	}
	synth := created[len(created)-1]
	if !strings.HasSuffix(synth.Email, "@oauth.local") || synth.AllergenProfileCompleted || synth.ApprovalMode != ApprovalModeExplicitApp {
		t.Fatalf("unexpected synthetic account defaults: %+v", synth)
	}

	// Repeat login with same subject without email keeps resolving the same isolated account.
	pNoEmailAgain, err := store.ResolveExternalPrincipal(ctx, "workos", WorkOSClaims{
		Subject: "sub-no-email-default",
	}, "Pune")
	if err != nil || pNoEmailAgain.UserID != pNoEmail.UserID {
		t.Fatalf("expected repeat no-email login to resolve %s, got %+v err=%v", pNoEmail.UserID, pNoEmailAgain, err)
	}
}

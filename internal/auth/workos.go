package auth

import (
	"context"
	"crypto"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/kirankumar-varri/twiggy/internal/domain"
	"github.com/kirankumar-varri/twiggy/internal/platform"
)

const (
	workOSClockSkew = 60 * time.Second
	ecP256CoordLen  = 32
	es256SigLen     = 64
)

// WorkOSClaims holds the verified subset of claims extracted from a WorkOS AuthKit access token.
// Profile attributes (diet, allergens, budget, approval_mode) are intentionally never read from JWTs.
type WorkOSClaims struct {
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
}

// WorkOSIdentityStore resolves a verified external OAuth identity to an authoritative local Principal.
type WorkOSIdentityStore interface {
	ResolveExternalPrincipal(ctx context.Context, provider string, claims WorkOSClaims, defaultCity string) (Principal, error)
}

// WorkOSJWTVerifier validates RS256 and ES256 WorkOS AuthKit JWTs locally against cached JWKS keys.
type WorkOSJWTVerifier struct {
	issuer      string
	resourceURL string
	jwksURL     string
	client      *http.Client
	now         func() time.Time

	mu          sync.RWMutex
	refreshMu   sync.Mutex
	keys        map[string]any // *rsa.PublicKey or *ecdsa.PublicKey
	expiresAt   time.Time
	lastRefresh time.Time
}

// NewWorkOSJWTVerifier constructs a verifier for the given issuer and canonical resource URL.
func NewWorkOSJWTVerifier(issuer, resourceURL string) *WorkOSJWTVerifier {
	issuer = strings.TrimSpace(issuer)
	resourceURL = strings.TrimSpace(resourceURL)
	jwksURL := ""
	if issuer != "" {
		jwksURL = strings.TrimRight(issuer, "/") + "/oauth2/jwks"
	}
	return &WorkOSJWTVerifier{
		issuer:      issuer,
		resourceURL: resourceURL,
		jwksURL:     jwksURL,
		client:      &http.Client{Timeout: 5 * time.Second},
		now:         time.Now,
		keys:        make(map[string]any),
	}
}

// Enabled reports whether both issuer and canonical resource URL are configured.
func (v *WorkOSJWTVerifier) Enabled() bool {
	return v != nil && v.issuer != "" && v.resourceURL != ""
}

// Issuer returns the configured exact issuer string.
func (v *WorkOSJWTVerifier) Issuer() string {
	if v == nil {
		return ""
	}
	return v.issuer
}

// ResourceURL returns the configured canonical MCP resource URL.
func (v *WorkOSJWTVerifier) ResourceURL() string {
	if v == nil {
		return ""
	}
	return v.resourceURL
}

// ResourceMetadataURL returns the RFC 9728 metadata URL for the configured resource origin.
func (v *WorkOSJWTVerifier) ResourceMetadataURL() string {
	if !v.Enabled() {
		return ""
	}
	u, err := url.Parse(v.resourceURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host + "/.well-known/oauth-protected-resource/mcp"
}

// SetJWKSURL overrides the JWKS endpoint URL and clears cached keys (for tests).
func (v *WorkOSJWTVerifier) SetJWKSURL(rawURL string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.jwksURL = strings.TrimSpace(rawURL)
	v.keys = make(map[string]any)
	v.expiresAt = time.Time{}
}

// SetClock overrides time lookup (for tests).
func (v *WorkOSJWTVerifier) SetClock(fn func() time.Time) {
	if fn != nil {
		v.now = fn
	}
}

// Verify parses and cryptographically verifies a WorkOS AuthKit JWT (RS256 or ES256 only).
// Raw tokens are never included in returned errors.
func (v *WorkOSJWTVerifier) Verify(ctx context.Context, rawToken string) (WorkOSClaims, error) {
	if !v.Enabled() {
		return WorkOSClaims{}, domain.NewError(domain.ErrForbidden, "mcp oauth verification is not configured")
	}
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" || len(rawToken) > maxIDTokenBytes {
		return WorkOSClaims{}, domain.NewError(domain.ErrUnauthenticated, "invalid bearer token")
	}

	parts := strings.Split(rawToken, ".")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return WorkOSClaims{}, domain.NewError(domain.ErrUnauthenticated, "malformed jwt")
	}

	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return WorkOSClaims{}, domain.NewError(domain.ErrUnauthenticated, "malformed jwt header")
	}
	var hdr struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if err := json.Unmarshal(headerBytes, &hdr); err != nil {
		return WorkOSClaims{}, domain.NewError(domain.ErrUnauthenticated, "malformed jwt header")
	}
	// Explicit algorithm allowlist: reject none, HS256, and any other alg.
	if (hdr.Alg != "RS256" && hdr.Alg != "ES256") || strings.TrimSpace(hdr.Kid) == "" {
		return WorkOSClaims{}, domain.NewError(domain.ErrUnauthenticated, "unsupported jwt algorithm")
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return WorkOSClaims{}, domain.NewError(domain.ErrUnauthenticated, "malformed jwt payload")
	}
	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return WorkOSClaims{}, domain.NewError(domain.ErrUnauthenticated, "malformed jwt signature")
	}

	pubKey, err := v.getKey(ctx, hdr.Kid)
	if err != nil {
		return WorkOSClaims{}, err
	}

	signingInput := parts[0] + "." + parts[1]
	digest := sha256.Sum256([]byte(signingInput))

	switch hdr.Alg {
	case "RS256":
		rsaKey, ok := pubKey.(*rsa.PublicKey)
		if !ok {
			return WorkOSClaims{}, domain.NewError(domain.ErrUnauthenticated, "jwt signing key type mismatch")
		}
		if err := rsa.VerifyPKCS1v15(rsaKey, crypto.SHA256, digest[:], sigBytes); err != nil {
			return WorkOSClaims{}, domain.NewError(domain.ErrUnauthenticated, "invalid jwt signature")
		}
	case "ES256":
		ecKey, ok := pubKey.(*ecdsa.PublicKey)
		if !ok || ecKey.Curve != elliptic.P256() {
			return WorkOSClaims{}, domain.NewError(domain.ErrUnauthenticated, "jwt signing key type mismatch")
		}
		if len(sigBytes) != es256SigLen {
			return WorkOSClaims{}, domain.NewError(domain.ErrUnauthenticated, "invalid jwt signature")
		}
		r := new(big.Int).SetBytes(sigBytes[:ecP256CoordLen])
		s := new(big.Int).SetBytes(sigBytes[ecP256CoordLen:])
		if !ecdsa.Verify(ecKey, digest[:], r, s) {
			return WorkOSClaims{}, domain.NewError(domain.ErrUnauthenticated, "invalid jwt signature")
		}
	}

	var claims struct {
		Iss           string          `json:"iss"`
		Aud           json.RawMessage `json:"aud"`
		Sub           string          `json:"sub"`
		Email         string          `json:"email"`
		EmailVerified bool            `json:"email_verified"`
		Name          string          `json:"name"`
		Exp           int64           `json:"exp"`
		Iat           int64           `json:"iat"`
		Nbf           int64           `json:"nbf"`
	}
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return WorkOSClaims{}, domain.NewError(domain.ErrUnauthenticated, "malformed jwt claims")
	}

	if claims.Iss != v.issuer {
		return WorkOSClaims{}, domain.NewError(domain.ErrUnauthenticated, "invalid jwt issuer")
	}
	if !matchExactAudience(claims.Aud, v.resourceURL) {
		return WorkOSClaims{}, domain.NewError(domain.ErrUnauthenticated, "invalid jwt audience")
	}

	now := v.now().UTC()
	if claims.Exp <= 0 || now.Add(-workOSClockSkew).After(time.Unix(claims.Exp, 0)) {
		return WorkOSClaims{}, domain.NewError(domain.ErrUnauthenticated, "jwt expired")
	}
	if claims.Iat > 0 && time.Unix(claims.Iat, 0).After(now.Add(workOSClockSkew)) {
		return WorkOSClaims{}, domain.NewError(domain.ErrUnauthenticated, "jwt issued in the future")
	}
	if claims.Nbf > 0 && time.Unix(claims.Nbf, 0).After(now.Add(workOSClockSkew)) {
		return WorkOSClaims{}, domain.NewError(domain.ErrUnauthenticated, "jwt not yet valid")
	}

	sub := strings.TrimSpace(claims.Sub)
	if sub == "" {
		return WorkOSClaims{}, domain.NewError(domain.ErrUnauthenticated, "missing jwt subject")
	}
	email := strings.ToLower(strings.TrimSpace(claims.Email))
	if email != "" && !strings.Contains(email, "@") {
		email = ""
	}
	name := strings.TrimSpace(claims.Name)
	if name == "" && email != "" {
		name = strings.Split(email, "@")[0]
	}
	if name == "" {
		name = "Twiggy User"
	}

	return WorkOSClaims{
		Subject:       sub,
		Email:         email,
		EmailVerified: claims.EmailVerified,
		Name:          name,
	}, nil
}

func matchExactAudience(raw json.RawMessage, want string) bool {
	if len(raw) == 0 || want == "" {
		return false
	}
	var single string
	if err := json.Unmarshal(raw, &single); err == nil {
		return single == want
	}
	var multi []string
	if err := json.Unmarshal(raw, &multi); err == nil {
		for _, aud := range multi {
			if aud == want {
				return true
			}
		}
	}
	return false
}

func (v *WorkOSJWTVerifier) getKey(ctx context.Context, kid string) (any, error) {
	now := v.now().UTC()
	v.mu.RLock()
	if now.Before(v.expiresAt) {
		if k, ok := v.keys[kid]; ok {
			v.mu.RUnlock()
			return k, nil
		}
	}
	v.mu.RUnlock()

	v.refreshMu.Lock()
	defer v.refreshMu.Unlock()

	now = v.now().UTC()
	v.mu.RLock()
	if now.Before(v.expiresAt) {
		if k, ok := v.keys[kid]; ok {
			v.mu.RUnlock()
			return k, nil
		}
	}
	recentlyRefreshed := !v.lastRefresh.IsZero() && now.Sub(v.lastRefresh) < jwksRefreshCooldown
	v.mu.RUnlock()

	if recentlyRefreshed {
		return nil, domain.NewError(domain.ErrUnauthenticated, "unknown jwt signing key")
	}

	if err := v.refreshKeys(ctx); err != nil {
		return nil, err
	}

	v.mu.RLock()
	k, ok := v.keys[kid]
	v.mu.RUnlock()
	if !ok {
		return nil, domain.NewError(domain.ErrUnauthenticated, "unknown jwt signing key")
	}
	return k, nil
}

func (v *WorkOSJWTVerifier) refreshKeys(ctx context.Context) error {
	v.mu.RLock()
	rawURL := v.jwksURL
	v.mu.RUnlock()
	if rawURL == "" {
		return domain.NewError(domain.ErrInternal, "oauth jwks url is not configured")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return domain.NewError(domain.ErrInternal, "failed to load oauth keys")
	}
	resp, err := v.client.Do(req)
	if err != nil {
		return domain.NewError(domain.ErrInternal, "failed to load oauth keys")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return domain.NewError(domain.ErrInternal, "failed to load oauth keys")
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxJWKSBytes))
	if err != nil {
		return domain.NewError(domain.ErrInternal, "failed to load oauth keys")
	}
	var jwks struct {
		Keys []struct {
			Kty string `json:"kty"`
			Alg string `json:"alg"`
			Use string `json:"use"`
			Kid string `json:"kid"`
			N   string `json:"n"`
			E   string `json:"e"`
			Crv string `json:"crv"`
			X   string `json:"x"`
			Y   string `json:"y"`
		} `json:"keys"`
	}
	if err := json.Unmarshal(body, &jwks); err != nil {
		return domain.NewError(domain.ErrInternal, "invalid oauth key set")
	}

	parsed := make(map[string]any, len(jwks.Keys))
	for _, k := range jwks.Keys {
		if k.Kid == "" {
			continue
		}
		if k.Use != "" && k.Use != "sig" {
			continue
		}
		if k.Alg != "" && k.Alg != "RS256" && k.Alg != "ES256" {
			continue
		}
		switch k.Kty {
		case "RSA":
			if k.Alg != "" && k.Alg != "RS256" {
				continue
			}
			if k.N == "" || k.E == "" {
				continue
			}
			nb, err := base64.RawURLEncoding.DecodeString(k.N)
			if err != nil {
				continue
			}
			eb, err := base64.RawURLEncoding.DecodeString(k.E)
			if err != nil || len(eb) == 0 || len(eb) > maxRSAExponentBytes {
				continue
			}
			n := new(big.Int).SetBytes(nb)
			eVal := new(big.Int).SetBytes(eb).Uint64()
			if n.Sign() <= 0 || n.BitLen() < minRSAModulusBits || eVal < 3 || eVal%2 == 0 || eVal > 1<<31-1 {
				continue
			}
			parsed[k.Kid] = &rsa.PublicKey{N: n, E: int(eVal)}
		case "EC":
			if k.Alg != "" && k.Alg != "ES256" {
				continue
			}
			if k.Crv != "P-256" || k.X == "" || k.Y == "" {
				continue
			}
			xb, err := base64.RawURLEncoding.DecodeString(k.X)
			if err != nil || len(xb) == 0 || len(xb) > ecP256CoordLen {
				continue
			}
			yb, err := base64.RawURLEncoding.DecodeString(k.Y)
			if err != nil || len(yb) == 0 || len(yb) > ecP256CoordLen {
				continue
			}
			// Validate that (x, y) is a valid P-256 point via crypto/ecdh.
			uncompressed := make([]byte, 1+2*ecP256CoordLen)
			uncompressed[0] = 0x04
			copy(uncompressed[1+ecP256CoordLen-len(xb):1+ecP256CoordLen], xb)
			copy(uncompressed[1+2*ecP256CoordLen-len(yb):], yb)
			if _, err := ecdh.P256().NewPublicKey(uncompressed); err != nil {
				continue
			}
			parsed[k.Kid] = &ecdsa.PublicKey{
				Curve: elliptic.P256(),
				X:     new(big.Int).SetBytes(xb),
				Y:     new(big.Int).SetBytes(yb),
			}
		}
	}
	if len(parsed) == 0 {
		return domain.NewError(domain.ErrInternal, "empty oauth key set")
	}

	now := v.now().UTC()
	ttl := parseCacheMaxAge(resp.Header.Get("Cache-Control"))
	v.mu.Lock()
	v.keys = parsed
	v.expiresAt = now.Add(ttl)
	v.lastRefresh = now
	v.mu.Unlock()
	return nil
}

// MCPAuthenticator provides dual-path bearer auth exclusively for /mcp:
// opaque twg_* tokens go to the existing Authenticator; 3-part JWTs go to WorkOS verification.
type MCPAuthenticator struct {
	opaque      Authenticator
	workos      *WorkOSJWTVerifier
	store       WorkOSIdentityStore
	defaultCity string
}

// NewMCPAuthenticator constructs a dual-path Authenticator for /mcp.
// When workos is nil or disabled, only opaque twg_* tokens are accepted.
func NewMCPAuthenticator(opaque Authenticator, workos *WorkOSJWTVerifier, store WorkOSIdentityStore) *MCPAuthenticator {
	return &MCPAuthenticator{
		opaque:      opaque,
		workos:      workos,
		store:       store,
		defaultCity: "Bengaluru",
	}
}

// Authenticate validates either an opaque Twiggy token or (when enabled) a WorkOS JWT.
func (a *MCPAuthenticator) Authenticate(ctx context.Context, rawToken string) (Principal, error) {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" {
		return Principal{}, domain.NewError(domain.ErrUnauthenticated, "invalid bearer token")
	}
	if IsValidTokenPrefix(rawToken) {
		if a.opaque == nil {
			return Principal{}, domain.NewError(domain.ErrUnauthenticated, "invalid bearer token")
		}
		return a.opaque.Authenticate(ctx, rawToken)
	}
	if a.workos != nil && a.workos.Enabled() && a.store != nil && isThreePartJWT(rawToken) {
		claims, err := a.workos.Verify(ctx, rawToken)
		if err != nil {
			return Principal{}, err
		}
		return a.store.ResolveExternalPrincipal(ctx, "workos", claims, a.defaultCity)
	}
	return Principal{}, domain.NewError(domain.ErrUnauthenticated, "invalid bearer token")
}

func isThreePartJWT(raw string) bool {
	parts := strings.Split(raw, ".")
	return len(parts) == 3 && parts[0] != "" && parts[1] != "" && parts[2] != ""
}

// ProtectedResourceMetadataHandler serves RFC 9728 OAuth Protected Resource Metadata when enabled,
// or 404 when issuer or resourceURL is empty.
func ProtectedResourceMetadataHandler(issuer, resourceURL string, scopes []string) http.HandlerFunc {
	issuer = strings.TrimSpace(issuer)
	resourceURL = strings.TrimSpace(resourceURL)
	if len(scopes) == 0 {
		scopes = DefaultUserScopes
	}
	scopesCopy := append([]string(nil), scopes...)
	return func(w http.ResponseWriter, r *http.Request) {
		if issuer == "" || resourceURL == "" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodHead {
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"resource":                 resourceURL,
			"authorization_servers":    []string{issuer},
			"scopes_supported":         scopesCopy,
			"bearer_methods_supported": []string{"header"},
		})
	}
}

func syntheticExternalEmail(provider, subject string) string {
	return provider + "-" + HashToken(provider + ":" + subject)[:16] + "@oauth.local"
}

// ResolveExternalPrincipal maps verified WorkOS claims to a local Principal in MemoryStore.
// Auto-linking by email requires email_verified=true AND target kind='user' (never links eval accounts).
func (s *MemoryStore) ResolveExternalPrincipal(_ context.Context, provider string, claims WorkOSClaims, defaultCity string) (Principal, error) {
	provider = strings.ToLower(strings.TrimSpace(provider))
	sub := strings.TrimSpace(claims.Subject)
	email := strings.ToLower(strings.TrimSpace(claims.Email))
	name := strings.TrimSpace(claims.Name)
	city := strings.TrimSpace(defaultCity)
	if provider != "workos" || sub == "" {
		return Principal{}, domain.NewError(domain.ErrValidation, "invalid external identity")
	}
	if city == "" {
		city = "Bengaluru"
	}
	if name == "" {
		if email != "" && strings.Contains(email, "@") {
			name = strings.Split(email, "@")[0]
		} else {
			name = "Twiggy User"
		}
	}

	bindKey := provider + ":" + sub

	s.mu.Lock()
	if s.externalIDs == nil {
		s.externalIDs = make(map[string]string)
	}
	now := s.now().UTC()
	var (
		user domain.User
		hook func(domain.User)
	)
	if uid, ok := s.externalIDs[bindKey]; ok {
		acc, exists := s.usersByID[uid]
		if !exists || acc.user.Kind != PrincipalUser {
			s.mu.Unlock()
			return Principal{}, domain.NewError(domain.ErrForbidden, "account cannot sign in via external provider")
		}
		user = acc.user
	} else if email != "" {
		if uid, exists := s.usersByEmail[email]; exists {
			if !claims.EmailVerified {
				s.mu.Unlock()
				return Principal{}, domain.NewError(domain.ErrForbidden, "verified email is required to link an existing account")
			}
			acc := s.usersByID[uid]
			if acc == nil || acc.user.Kind != PrincipalUser {
				s.mu.Unlock()
				return Principal{}, domain.NewError(domain.ErrForbidden, "account cannot sign in via external provider")
			}
			if acc.passwordHash != "" {
				s.mu.Unlock()
				return Principal{}, domain.NewError(domain.ErrForbidden, "account with this email already exists; sign in with password to link")
			}
			s.externalIDs[bindKey] = uid
			user = acc.user
		} else {
			user = domain.User{
				ID:                       newID("usr_"),
				Email:                    email,
				Name:                     name,
				Diet:                     domain.DietVeg,
				Allergens:                []string{},
				AllergenProfileCompleted: false,
				City:                     city,
				ApprovalMode:             ApprovalModeExplicitApp,
				Kind:                     PrincipalUser,
				CreatedAt:                now,
			}
			s.usersByID[user.ID] = &account{user: user}
			s.usersByEmail[email] = user.ID
			s.externalIDs[bindKey] = user.ID
			hook = s.onCreateUser
		}
	} else {
		synthEmail := syntheticExternalEmail(provider, sub)
		user = domain.User{
			ID:                       newID("usr_"),
			Email:                    synthEmail,
			Name:                     name,
			Diet:                     domain.DietVeg,
			Allergens:                []string{},
			AllergenProfileCompleted: false,
			City:                     city,
			ApprovalMode:             ApprovalModeExplicitApp,
			Kind:                     PrincipalUser,
			CreatedAt:                now,
		}
		s.usersByID[user.ID] = &account{user: user}
		s.usersByEmail[synthEmail] = user.ID
		s.externalIDs[bindKey] = user.ID
		hook = s.onCreateUser
	}
	s.mu.Unlock()

	if hook != nil {
		hook(user)
	}
	s.writeAudit(user.ID, "auth.external_signin", "user", user.ID, "ok", map[string]string{"provider": provider})
	return Principal{
		UserID:       user.ID,
		Kind:         PrincipalUser,
		Scopes:       append([]string(nil), DefaultUserScopes...),
		ApprovalMode: user.ApprovalMode,
	}, nil
}

// ResolveExternalPrincipal maps verified WorkOS claims to a local Principal in Postgres.
// Auto-linking by email requires email_verified=true AND target kind='user' (never links eval accounts).
func (s *PostgresStore) ResolveExternalPrincipal(ctx context.Context, provider string, claims WorkOSClaims, defaultCity string) (Principal, error) {
	provider = strings.ToLower(strings.TrimSpace(provider))
	sub := strings.TrimSpace(claims.Subject)
	email := strings.ToLower(strings.TrimSpace(claims.Email))
	name := strings.TrimSpace(claims.Name)
	city := strings.TrimSpace(defaultCity)
	if provider != "workos" || sub == "" {
		return Principal{}, domain.NewError(domain.ErrValidation, "invalid external identity")
	}
	if city == "" {
		city = "Bengaluru"
	}
	if name == "" {
		if email != "" && strings.Contains(email, "@") {
			name = strings.Split(email, "@")[0]
		} else {
			name = "Twiggy User"
		}
	}

	now := s.now().UTC()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Principal{}, platform.MapPGError(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var (
		user      domain.User
		kindStr   string
		dietStr   string
		modeStr   string
		allergens []string
	)
	err = tx.QueryRow(ctx, `
		SELECT u.id, u.email, u.name, u.kind, u.diet, u.allergens, u.allergen_profile_completed, u.city, u.budget_paise, u.approval_mode, u.created_at
		FROM external_identities e
		JOIN users u ON u.id = e.user_id
		WHERE e.provider = $1 AND e.subject = $2
	`, provider, sub).Scan(
		&user.ID, &user.Email, &user.Name,
		&kindStr, &dietStr, &allergens, &user.AllergenProfileCompleted, &user.City,
		&user.BudgetPaise, &modeStr, &user.CreatedAt,
	)
	if err == nil {
		if PrincipalKind(kindStr) != PrincipalUser {
			return Principal{}, domain.NewError(domain.ErrForbidden, "account cannot sign in via external provider")
		}
		user.Kind = PrincipalKind(kindStr)
		user.Diet = domain.Diet(dietStr)
		user.ApprovalMode = ApprovalMode(modeStr)
		user.Allergens = nonNilStrings(allergens)
	} else if errors.Is(err, pgx.ErrNoRows) {
		linked := false
		if email != "" {
			var pwHash *string
			err = tx.QueryRow(ctx, `
				SELECT id, email, name, password_hash, kind, diet, allergens, allergen_profile_completed, city, budget_paise, approval_mode, created_at
				FROM users
				WHERE email = $1
				FOR UPDATE
			`, email).Scan(
				&user.ID, &user.Email, &user.Name, &pwHash,
				&kindStr, &dietStr, &allergens, &user.AllergenProfileCompleted, &user.City,
				&user.BudgetPaise, &modeStr, &user.CreatedAt,
			)
			if err == nil {
				if !claims.EmailVerified {
					return Principal{}, domain.NewError(domain.ErrForbidden, "verified email is required to link an existing account")
				}
				if PrincipalKind(kindStr) != PrincipalUser {
					return Principal{}, domain.NewError(domain.ErrForbidden, "account cannot sign in via external provider")
				}
				if pwHash != nil && *pwHash != "" {
					return Principal{}, domain.NewError(domain.ErrForbidden, "account with this email already exists; sign in with password to link")
				}
				user.Kind = PrincipalKind(kindStr)
				user.Diet = domain.Diet(dietStr)
				user.ApprovalMode = ApprovalMode(modeStr)
				user.Allergens = nonNilStrings(allergens)
				linked = true
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return Principal{}, platform.MapPGError(err)
			}
		}

		if !linked {
			userEmail := email
			if userEmail == "" {
				userEmail = syntheticExternalEmail(provider, sub)
			}
			user = domain.User{
				ID:                       newID("usr_"),
				Email:                    userEmail,
				Name:                     name,
				Diet:                     domain.DietVeg,
				Allergens:                []string{},
				AllergenProfileCompleted: false,
				City:                     city,
				ApprovalMode:             ApprovalModeExplicitApp,
				Kind:                     PrincipalUser,
				CreatedAt:                now,
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO users (id, email, name, password_hash, kind, diet, allergens, allergen_profile_completed, city, approval_mode, created_at, updated_at)
				VALUES ($1, $2, $3, NULL, 'user', 'VEG', '{}', FALSE, $4, 'explicit_app', $5, $5)
			`, user.ID, user.Email, user.Name, user.City, now); err != nil {
				return Principal{}, platform.MapPGError(err)
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO carts (id, user_id, revision, updated_at)
				VALUES ($1, $2, 0, $3)
				ON CONFLICT (user_id) DO NOTHING
			`, newID("cart_"), user.ID, now); err != nil {
				return Principal{}, platform.MapPGError(err)
			}
		}

		if _, err := tx.Exec(ctx, `
			INSERT INTO external_identities (provider, subject, user_id, email, created_at)
			VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (provider, subject) DO NOTHING
		`, provider, sub, user.ID, user.Email, now); err != nil {
			return Principal{}, platform.MapPGError(err)
		}
	} else {
		return Principal{}, platform.MapPGError(err)
	}

	s.writeAuditTx(ctx, tx, user.ID, "auth.external_signin", "user", user.ID, "ok", map[string]string{"provider": provider}, now)
	if err := tx.Commit(ctx); err != nil {
		return Principal{}, platform.MapPGError(err)
	}
	return Principal{
		UserID:       user.ID,
		Kind:         PrincipalUser,
		Scopes:       append([]string(nil), DefaultUserScopes...),
		ApprovalMode: user.ApprovalMode,
	}, nil
}

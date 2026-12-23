package auth

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/kirankumar-varri/twiggy/internal/domain"
	"github.com/kirankumar-varri/twiggy/internal/platform"
)

const (
	// GoogleJWKSURL is Google's official OAuth 2.0 public key endpoint.
	GoogleJWKSURL = "https://www.googleapis.com/oauth2/v3/certs"

	maxJWKSBytes     = 64 * 1024
	maxIDTokenBytes  = 16 * 1024
	googleClockSkew     = 60 * time.Second
	defaultJWKSCache    = 15 * time.Minute
	jwksRefreshCooldown = 30 * time.Second
	minRSAModulusBits   = 2048
	maxRSAExponentBytes = 4
)

// GoogleClaims holds the verified subset of claims extracted from a Google ID token.
type GoogleClaims struct {
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
}

// ExternalAuthStore maps a verified external identity to a local user account and issues a Twiggy session.
// Raw provider tokens must never be passed to or stored by this interface.
type ExternalAuthStore interface {
	SignInExternal(ctx context.Context, provider, subject, email, name, city string) (SessionPayload, error)
}

// GoogleIDTokenVerifier validates RS256 Google ID tokens locally against cached Google JWKS keys.
type GoogleIDTokenVerifier struct {
	clientIDs map[string]struct{}
	jwksURL   string
	client    *http.Client
	now       func() time.Time

	mu           sync.RWMutex
	refreshMu    sync.Mutex
	keys         map[string]*rsa.PublicKey
	expiresAt    time.Time
	lastRefresh  time.Time
}

// NewGoogleIDTokenVerifier constructs a verifier for the allowed OAuth client IDs.
func NewGoogleIDTokenVerifier(clientIDs []string) *GoogleIDTokenVerifier {
	allowed := make(map[string]struct{}, len(clientIDs))
	for _, id := range clientIDs {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			allowed[trimmed] = struct{}{}
		}
	}
	return &GoogleIDTokenVerifier{
		clientIDs: allowed,
		jwksURL:   GoogleJWKSURL,
		client:    &http.Client{Timeout: 5 * time.Second},
		now:       time.Now,
		keys:      make(map[string]*rsa.PublicKey),
	}
}

// Enabled reports whether at least one Google OAuth client ID is configured.
func (v *GoogleIDTokenVerifier) Enabled() bool {
	return v != nil && len(v.clientIDs) > 0
}

// SetJWKSURL overrides the JWKS URL (for tests).
func (v *GoogleIDTokenVerifier) SetJWKSURL(url string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.jwksURL = url
	v.keys = make(map[string]*rsa.PublicKey)
	v.expiresAt = time.Time{}
	v.lastRefresh = time.Time{}
}

// SetClock overrides time lookup (for tests).
func (v *GoogleIDTokenVerifier) SetClock(fn func() time.Time) {
	if fn != nil {
		v.now = fn
	}
}

// Verify parses and cryptographically verifies a Google ID token (RS256, iss, aud, exp, iat, sub, email_verified).
func (v *GoogleIDTokenVerifier) Verify(ctx context.Context, rawToken string) (GoogleClaims, error) {
	if !v.Enabled() {
		return GoogleClaims{}, domain.NewError(domain.ErrForbidden, "google sign-in is not configured")
	}
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" || len(rawToken) > maxIDTokenBytes {
		return GoogleClaims{}, domain.NewError(domain.ErrUnauthenticated, "invalid id token")
	}

	parts := strings.Split(rawToken, ".")
	if len(parts) != 3 {
		return GoogleClaims{}, domain.NewError(domain.ErrUnauthenticated, "malformed id token")
	}

	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return GoogleClaims{}, domain.NewError(domain.ErrUnauthenticated, "malformed id token header")
	}
	var hdr struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if err := json.Unmarshal(headerBytes, &hdr); err != nil {
		return GoogleClaims{}, domain.NewError(domain.ErrUnauthenticated, "malformed id token header")
	}
	if hdr.Alg != "RS256" || hdr.Kid == "" {
		return GoogleClaims{}, domain.NewError(domain.ErrUnauthenticated, "unsupported id token algorithm")
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return GoogleClaims{}, domain.NewError(domain.ErrUnauthenticated, "malformed id token payload")
	}
	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return GoogleClaims{}, domain.NewError(domain.ErrUnauthenticated, "malformed id token signature")
	}

	pubKey, err := v.getKey(ctx, hdr.Kid)
	if err != nil {
		return GoogleClaims{}, err
	}

	signingInput := parts[0] + "." + parts[1]
	digest := sha256.Sum256([]byte(signingInput))
	if err := rsa.VerifyPKCS1v15(pubKey, crypto.SHA256, digest[:], sigBytes); err != nil {
		return GoogleClaims{}, domain.NewError(domain.ErrUnauthenticated, "invalid id token signature")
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
	}
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return GoogleClaims{}, domain.NewError(domain.ErrUnauthenticated, "malformed id token claims")
	}

	if claims.Iss != "https://accounts.google.com" && claims.Iss != "accounts.google.com" {
		return GoogleClaims{}, domain.NewError(domain.ErrUnauthenticated, "invalid id token issuer")
	}
	if !v.matchAudience(claims.Aud) {
		return GoogleClaims{}, domain.NewError(domain.ErrUnauthenticated, "invalid id token audience")
	}

	now := v.now().UTC()
	if claims.Exp <= 0 || now.Add(-googleClockSkew).After(time.Unix(claims.Exp, 0)) {
		return GoogleClaims{}, domain.NewError(domain.ErrUnauthenticated, "id token expired")
	}
	if claims.Iat > 0 && time.Unix(claims.Iat, 0).After(now.Add(googleClockSkew)) {
		return GoogleClaims{}, domain.NewError(domain.ErrUnauthenticated, "id token issued in the future")
	}

	sub := strings.TrimSpace(claims.Sub)
	email := strings.ToLower(strings.TrimSpace(claims.Email))
	if sub == "" || email == "" || !strings.Contains(email, "@") || !claims.EmailVerified {
		return GoogleClaims{}, domain.NewError(domain.ErrUnauthenticated, "verified google email is required")
	}

	name := strings.TrimSpace(claims.Name)
	if name == "" {
		name = strings.Split(email, "@")[0]
	}
	return GoogleClaims{
		Subject:       sub,
		Email:         email,
		EmailVerified: claims.EmailVerified,
		Name:          name,
	}, nil
}

func (v *GoogleIDTokenVerifier) matchAudience(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var single string
	if err := json.Unmarshal(raw, &single); err == nil {
		_, ok := v.clientIDs[strings.TrimSpace(single)]
		return ok
	}
	var multi []string
	if err := json.Unmarshal(raw, &multi); err == nil {
		for _, aud := range multi {
			if _, ok := v.clientIDs[strings.TrimSpace(aud)]; ok {
				return true
			}
		}
	}
	return false
}

func (v *GoogleIDTokenVerifier) getKey(ctx context.Context, kid string) (*rsa.PublicKey, error) {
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
		return nil, domain.NewError(domain.ErrUnauthenticated, "unknown id token signing key")
	}

	if err := v.refreshKeys(ctx); err != nil {
		return nil, err
	}

	v.mu.RLock()
	k, ok := v.keys[kid]
	v.mu.RUnlock()
	if !ok {
		return nil, domain.NewError(domain.ErrUnauthenticated, "unknown id token signing key")
	}
	return k, nil
}

func (v *GoogleIDTokenVerifier) refreshKeys(ctx context.Context) error {
	v.mu.RLock()
	url := v.jwksURL
	v.mu.RUnlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return domain.NewError(domain.ErrInternal, "failed to load identity keys")
	}
	resp, err := v.client.Do(req)
	if err != nil {
		return domain.NewError(domain.ErrInternal, "failed to load identity keys")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return domain.NewError(domain.ErrInternal, "failed to load identity keys")
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxJWKSBytes))
	if err != nil {
		return domain.NewError(domain.ErrInternal, "failed to load identity keys")
	}
	var jwks struct {
		Keys []struct {
			Kty string `json:"kty"`
			Alg string `json:"alg"`
			Use string `json:"use"`
			Kid string `json:"kid"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if err := json.Unmarshal(body, &jwks); err != nil {
		return domain.NewError(domain.ErrInternal, "invalid identity key set")
	}

	parsed := make(map[string]*rsa.PublicKey, len(jwks.Keys))
	for _, k := range jwks.Keys {
		if k.Kty != "RSA" || k.Kid == "" || k.N == "" || k.E == "" {
			continue
		}
		if k.Use != "" && k.Use != "sig" {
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
	}
	if len(parsed) == 0 {
		return domain.NewError(domain.ErrInternal, "empty identity key set")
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

func parseCacheMaxAge(header string) time.Duration {
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		if strings.HasPrefix(strings.ToLower(part), "max-age=") {
			secs, err := strconv.Atoi(strings.TrimSpace(part[len("max-age="):]))
			if err == nil && secs > 0 {
				return time.Duration(secs) * time.Second
			}
		}
	}
	return defaultJWKSCache
}

// isSessionExternalProvider reports whether provider may mint Twiggy sessions via SignInExternal.
// Callers must only pass identities whose email the provider has verified.
func isSessionExternalProvider(provider string) bool {
	return provider == "google" || provider == "workos"
}

// SignInExternal binds a verified external identity to a local user account and issues a Twiggy session.
// Never links onto kind='eval' accounts.
func (s *MemoryStore) SignInExternal(_ context.Context, provider, subject, email, name, city string) (SessionPayload, error) {
	provider = strings.ToLower(strings.TrimSpace(provider))
	subject = strings.TrimSpace(subject)
	email = strings.ToLower(strings.TrimSpace(email))
	name = strings.TrimSpace(name)
	city = strings.TrimSpace(city)
	if !isSessionExternalProvider(provider) || subject == "" || email == "" || !strings.Contains(email, "@") {
		return SessionPayload{}, domain.NewError(domain.ErrValidation, "invalid external identity")
	}
	if name == "" {
		name = strings.Split(email, "@")[0]
	}
	if city == "" {
		city = "Bengaluru"
	}

	bindKey := provider + ":" + subject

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
			return SessionPayload{}, domain.NewError(domain.ErrForbidden, "account cannot sign in via external provider")
		}
		user = acc.user
	} else if uid, exists := s.usersByEmail[email]; exists {
		acc := s.usersByID[uid]
		if acc == nil || acc.user.Kind != PrincipalUser {
			s.mu.Unlock()
			return SessionPayload{}, domain.NewError(domain.ErrForbidden, "account cannot sign in via external provider")
		}
		if acc.passwordHash != "" {
			s.mu.Unlock()
			return SessionPayload{}, domain.NewError(domain.ErrForbidden, "account with this email already exists; sign in with password to link")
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
	payload, err := s.issueSessionLocked(user, now)
	s.mu.Unlock()
	if err != nil {
		return SessionPayload{}, err
	}
	if hook != nil {
		hook(user)
	}
	s.writeAudit(user.ID, "auth.external_signin", "user", user.ID, "ok", map[string]string{"provider": provider})
	return payload, nil
}

// SignInExternal binds a verified external identity to a local user account in Postgres and issues a Twiggy session.
// Never links onto kind='eval' accounts and never stores raw provider tokens.
func (s *PostgresStore) SignInExternal(ctx context.Context, provider, subject, email, name, city string) (SessionPayload, error) {
	provider = strings.ToLower(strings.TrimSpace(provider))
	subject = strings.TrimSpace(subject)
	email = strings.ToLower(strings.TrimSpace(email))
	name = strings.TrimSpace(name)
	city = strings.TrimSpace(city)
	if !isSessionExternalProvider(provider) || subject == "" || email == "" || !strings.Contains(email, "@") {
		return SessionPayload{}, domain.NewError(domain.ErrValidation, "invalid external identity")
	}
	if name == "" {
		name = strings.Split(email, "@")[0]
	}
	if city == "" {
		city = "Bengaluru"
	}

	now := s.now().UTC()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return SessionPayload{}, platform.MapPGError(err)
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
	`, provider, subject).Scan(
		&user.ID, &user.Email, &user.Name,
		&kindStr, &dietStr, &allergens, &user.AllergenProfileCompleted, &user.City,
		&user.BudgetPaise, &modeStr, &user.CreatedAt,
	)
	if err == nil {
		if PrincipalKind(kindStr) != PrincipalUser {
			return SessionPayload{}, domain.NewError(domain.ErrForbidden, "account cannot sign in via external provider")
		}
		user.Kind = PrincipalKind(kindStr)
		user.Diet = domain.Diet(dietStr)
		user.ApprovalMode = ApprovalMode(modeStr)
		user.Allergens = nonNilStrings(allergens)
	} else if errors.Is(err, pgx.ErrNoRows) {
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
			if PrincipalKind(kindStr) != PrincipalUser {
				return SessionPayload{}, domain.NewError(domain.ErrForbidden, "account cannot sign in via external provider")
			}
			if pwHash != nil && *pwHash != "" {
				return SessionPayload{}, domain.NewError(domain.ErrForbidden, "account with this email already exists; sign in with password to link")
			}
			user.Kind = PrincipalKind(kindStr)
			user.Diet = domain.Diet(dietStr)
			user.ApprovalMode = ApprovalMode(modeStr)
			user.Allergens = nonNilStrings(allergens)
		} else if errors.Is(err, pgx.ErrNoRows) {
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
			if _, err := tx.Exec(ctx, `
				INSERT INTO users (id, email, name, password_hash, kind, diet, allergens, allergen_profile_completed, city, approval_mode, created_at, updated_at)
				VALUES ($1, $2, $3, NULL, 'user', 'VEG', '{}', FALSE, $4, 'explicit_app', $5, $5)
			`, user.ID, user.Email, user.Name, user.City, now); err != nil {
				return SessionPayload{}, platform.MapPGError(err)
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO carts (id, user_id, revision, updated_at)
				VALUES ($1, $2, 0, $3)
				ON CONFLICT (user_id) DO NOTHING
			`, newID("cart_"), user.ID, now); err != nil {
				return SessionPayload{}, platform.MapPGError(err)
			}
		} else {
			return SessionPayload{}, platform.MapPGError(err)
		}

		if _, err := tx.Exec(ctx, `
			INSERT INTO external_identities (provider, subject, user_id, email, created_at)
			VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (provider, subject) DO NOTHING
		`, provider, subject, user.ID, user.Email, now); err != nil {
			return SessionPayload{}, platform.MapPGError(err)
		}
	} else {
		return SessionPayload{}, platform.MapPGError(err)
	}

	payload, err := s.issueSessionTx(ctx, tx, user, now)
	if err != nil {
		return SessionPayload{}, err
	}
	s.writeAuditTx(ctx, tx, user.ID, "auth.external_signin", "user", user.ID, "ok", map[string]string{"provider": provider}, now)
	if err := tx.Commit(ctx); err != nil {
		return SessionPayload{}, platform.MapPGError(err)
	}
	return payload, nil
}

// GoogleAuthHandler handles POST /api/auth/google by verifying a Google ID token and returning a Twiggy session.
func GoogleAuthHandler(store ExternalAuthStore, verifier *GoogleIDTokenVerifier, allowIP func(string) bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeDomainError(w, domain.NewError(domain.ErrValidation, "method not allowed"))
			return
		}
		if verifier == nil || !verifier.Enabled() {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(domain.NewError(domain.ErrForbidden, "google sign-in is not configured"))
			return
		}
		if allowIP != nil && !allowIP(clientIP(r)) {
			writeDomainError(w, domain.NewError(domain.ErrRateLimited, "too many sign-in attempts"))
			return
		}

		var req struct {
			IDToken string `json:"id_token"`
			City    string `json:"city"`
		}
		dec := json.NewDecoder(io.LimitReader(r.Body, 24*1024))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil || strings.TrimSpace(req.IDToken) == "" {
			writeDomainError(w, domain.NewError(domain.ErrValidation, "id_token is required"))
			return
		}

		claims, err := verifier.Verify(r.Context(), req.IDToken)
		if err != nil {
			if de, ok := domain.AsDomainError(err); ok {
				writeDomainError(w, de)
				return
			}
			writeDomainError(w, domain.NewError(domain.ErrUnauthenticated, "invalid id token"))
			return
		}

		payload, err := store.SignInExternal(r.Context(), "google", claims.Subject, claims.Email, claims.Name, req.City)
		if err != nil {
			if de, ok := domain.AsDomainError(err); ok {
				writeDomainError(w, de)
				return
			}
			writeDomainError(w, domain.NewError(domain.ErrInternal, "sign-in failed"))
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(payload)
	}
}

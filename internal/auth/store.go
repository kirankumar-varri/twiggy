package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"
	"sync"
	"time"

	"github.com/kirankumar-varri/twiggy/internal/domain"
)

// AuditSink receives redacted auth events without raw tokens or passwords.
type AuditSink interface {
	RecordAudit(entry domain.AuditEntry)
}

// TokenRecord stores only the SHA-256 hash of an issued token.
type TokenRecord struct {
	ID         string
	UserID     string
	Name       string
	Kind       PrincipalKind
	TokenHash  string
	Scopes     []string
	CreatedAt  time.Time
	ExpiresAt  *time.Time
	RevokedAt  *time.Time
	LastUsedAt *time.Time
}

// TokenMeta is the safe view returned when listing PATs (never includes hash or secret).
type TokenMeta struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Scopes     []string   `json:"scopes"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

// SessionPayload is returned by sign-up/sign-in/refresh.
type SessionPayload struct {
	Token        string      `json:"token"`
	RefreshToken string      `json:"refresh_token"`
	ExpiresAt    time.Time   `json:"expires_at"`
	User         domain.User `json:"user"`
}

type account struct {
	user         domain.User
	passwordHash string
	expiresAt    *time.Time
}

// MemoryStore is a thread-safe in-memory Authenticator and credential store.
// All tokens are stored strictly as SHA-256 hex digests.
type MemoryStore struct {
	mu           sync.RWMutex
	hasher       PasswordHasher
	audit        AuditSink
	now          func() time.Time
	usersByID    map[string]*account
	usersByEmail map[string]string
	externalIDs  map[string]string
	tokensByHash map[string]*TokenRecord
	tokensByID   map[string]string // id -> hash
	refreshHash  map[string]string // refreshHash -> accessTokenID
	sessionTTL   time.Duration
	onCreateUser func(domain.User)
}

// NewMemoryStore creates an in-memory auth store.
func NewMemoryStore(hasher PasswordHasher, audit AuditSink) *MemoryStore {
	if hasher == nil {
		hasher = NewPasswordHasher()
	}
	return &MemoryStore{
		hasher:       hasher,
		audit:        audit,
		now:          time.Now,
		usersByID:    make(map[string]*account),
		usersByEmail: make(map[string]string),
		tokensByHash: make(map[string]*TokenRecord),
		tokensByID:   make(map[string]string),
		refreshHash:  make(map[string]string),
		sessionTTL:   24 * time.Hour,
	}
}

// SetClock overrides time lookup for deterministic tests.
func (s *MemoryStore) SetClock(fn func() time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if fn != nil {
		s.now = fn
	}
}

// SetUserCreatedHook registers a callback invoked whenever a new user or eval user is created.
func (s *MemoryStore) SetUserCreatedHook(fn func(domain.User)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onCreateUser = fn
}

// SetUserApprovalMode updates an account's ApprovalMode (used by app/GraphQL only).
func (s *MemoryStore) SetUserApprovalMode(userID string, mode ApprovalMode) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	acc, ok := s.usersByID[userID]
	if !ok {
		return domain.NewError(domain.ErrNotFound, "user not found")
	}
	acc.user.ApprovalMode = mode
	return nil
}

// RegisterUser creates a new user account and issues an initial session.
func (s *MemoryStore) RegisterUser(email, password, name, city string) (SessionPayload, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	name = strings.TrimSpace(name)
	city = strings.TrimSpace(city)
	if email == "" || !strings.Contains(email, "@") || name == "" || city == "" {
		return SessionPayload{}, domain.NewError(domain.ErrValidation, "valid email, name, and city are required")
	}
	pwHash, err := s.hasher.Hash(password)
	if err != nil {
		return SessionPayload{}, domain.NewError(domain.ErrValidation, err.Error())
	}

	s.mu.Lock()
	if _, exists := s.usersByEmail[email]; exists {
		s.mu.Unlock()
		return SessionPayload{}, domain.NewError(domain.ErrValidation, "email already registered")
	}
	now := s.now().UTC()
	user := domain.User{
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
	s.usersByID[user.ID] = &account{user: user, passwordHash: pwHash}
	s.usersByEmail[email] = user.ID
	hook := s.onCreateUser
	payload, err := s.issueSessionLocked(user, now)
	s.mu.Unlock()
	if err != nil {
		return SessionPayload{}, err
	}
	if hook != nil {
		hook(user)
	}
	s.writeAudit(user.ID, "auth.signup", "user", user.ID, "ok", nil)
	return payload, nil
}

// SignIn verifies email/password credentials and returns a new session.
func (s *MemoryStore) SignIn(email, password string) (SessionPayload, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	s.mu.Lock()
	uid, ok := s.usersByEmail[email]
	if !ok {
		s.mu.Unlock()
		s.writeAudit("", "auth.signin", "user", "", "denied", map[string]string{"reason": "invalid_credentials"})
		return SessionPayload{}, domain.NewError(domain.ErrUnauthenticated, "invalid email or password")
	}
	acc := s.usersByID[uid]
	if !s.hasher.Verify(password, acc.passwordHash) {
		s.mu.Unlock()
		s.writeAudit(uid, "auth.signin", "user", uid, "denied", map[string]string{"reason": "invalid_credentials"})
		return SessionPayload{}, domain.NewError(domain.ErrUnauthenticated, "invalid email or password")
	}
	now := s.now().UTC()
	payload, err := s.issueSessionLocked(acc.user, now)
	s.mu.Unlock()
	if err != nil {
		return SessionPayload{}, err
	}
	s.writeAudit(uid, "auth.signin", "user", uid, "ok", nil)
	return payload, nil
}

// RefreshSession rotates a valid refresh token and issues a new session pair.
func (s *MemoryStore) RefreshSession(refreshToken string) (SessionPayload, error) {
	refreshToken = strings.TrimSpace(refreshToken)
	if refreshToken == "" || !IsValidTokenPrefix(refreshToken) {
		return SessionPayload{}, domain.NewError(domain.ErrUnauthenticated, "invalid refresh token")
	}
	refHash := HashToken(refreshToken)
	s.mu.Lock()
	tokID, ok := s.refreshHash[refHash]
	if !ok {
		s.mu.Unlock()
		return SessionPayload{}, domain.NewError(domain.ErrUnauthenticated, "invalid refresh token")
	}
	tokHash, ok := s.tokensByID[tokID]
	if !ok {
		s.mu.Unlock()
		return SessionPayload{}, domain.NewError(domain.ErrUnauthenticated, "invalid refresh token")
	}
	rec := s.tokensByHash[tokHash]
	now := s.now().UTC()
	if rec == nil || rec.RevokedAt != nil || (rec.ExpiresAt != nil && !now.Before(*rec.ExpiresAt)) {
		s.mu.Unlock()
		return SessionPayload{}, domain.NewError(domain.ErrUnauthenticated, "refresh token expired or revoked")
	}
	acc, ok := s.usersByID[rec.UserID]
	if !ok || (acc.expiresAt != nil && !now.Before(*acc.expiresAt)) {
		s.mu.Unlock()
		return SessionPayload{}, domain.NewError(domain.ErrUnauthenticated, "account not found or expired")
	}
	// Rotate: revoke old session and delete old refresh mapping.
	rec.RevokedAt = &now
	delete(s.refreshHash, refHash)
	payload, err := s.issueSessionLocked(acc.user, now)
	s.mu.Unlock()
	if err != nil {
		return SessionPayload{}, err
	}
	s.writeAudit(acc.user.ID, "auth.refresh", "user", acc.user.ID, "ok", nil)
	return payload, nil
}

// CreatePAT issues a personal access token scoped to the caller.
func (s *MemoryStore) CreatePAT(userID, name string, scopes []string, ttl time.Duration) (TokenMeta, string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return TokenMeta{}, "", domain.NewError(domain.ErrValidation, "token name is required")
	}
	if len(scopes) == 0 {
		scopes = append([]string(nil), DefaultUserScopes...)
	}
	for _, sc := range scopes {
		if !isAllowedScope(sc) {
			return TokenMeta{}, "", domain.NewError(domain.ErrValidation, "unsupported scope: "+sc)
		}
	}
	raw, hash, err := GenerateToken(TokenPrefixPAT)
	if err != nil {
		return TokenMeta{}, "", domain.NewError(domain.ErrInternal, "failed to create token")
	}

	s.mu.Lock()
	acc, ok := s.usersByID[userID]
	if !ok {
		s.mu.Unlock()
		return TokenMeta{}, "", domain.NewError(domain.ErrNotFound, "user not found")
	}
	now := s.now().UTC()
	var exp *time.Time
	if ttl > 0 {
		t := now.Add(ttl)
		exp = &t
	}
	rec := &TokenRecord{
		ID:        newID("pat_"),
		UserID:    acc.user.ID,
		Name:      name,
		Kind:      acc.user.Kind,
		TokenHash: hash,
		Scopes:    append([]string(nil), scopes...),
		CreatedAt: now,
		ExpiresAt: exp,
	}
	s.tokensByHash[hash] = rec
	s.tokensByID[rec.ID] = hash
	s.mu.Unlock()

	s.writeAudit(userID, "auth.pat.create", "pat", rec.ID, "ok", map[string]string{"name": name})
	return toMeta(rec), raw, nil
}

// ListPATs returns metadata for PATs owned by userID without exposing hashes or secrets.
func (s *MemoryStore) ListPATs(userID string) []TokenMeta {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []TokenMeta
	for _, rec := range s.tokensByHash {
		if rec.UserID == userID && strings.HasPrefix(rec.ID, "pat_") {
			out = append(out, toMeta(rec))
		}
	}
	return out
}

// RevokeToken revokes a PAT or session owned by userID.
func (s *MemoryStore) RevokeToken(userID, tokenID string) error {
	s.mu.Lock()
	hash, ok := s.tokensByID[tokenID]
	if !ok {
		s.mu.Unlock()
		return domain.NewError(domain.ErrNotFound, "token not found")
	}
	rec := s.tokensByHash[hash]
	if rec.UserID != userID {
		s.mu.Unlock()
		return domain.NewError(domain.ErrNotFound, "token not found")
	}
	now := s.now().UTC()
	rec.RevokedAt = &now
	s.mu.Unlock()
	s.writeAudit(userID, "auth.token.revoke", "token", tokenID, "ok", nil)
	return nil
}

// RevokeRawToken revokes the session/PAT matching rawToken (for sign-out).
func (s *MemoryStore) RevokeRawToken(rawToken string) error {
	hash := HashToken(rawToken)
	s.mu.Lock()
	rec, ok := s.tokensByHash[hash]
	if !ok {
		s.mu.Unlock()
		return domain.NewError(domain.ErrUnauthenticated, "invalid token")
	}
	now := s.now().UTC()
	rec.RevokedAt = &now
	uid := rec.UserID
	id := rec.ID
	s.mu.Unlock()
	s.writeAudit(uid, "auth.signout", "token", id, "ok", nil)
	return nil
}

// Authenticate validates a raw bearer token using SHA-256 hash lookup.
func (s *MemoryStore) Authenticate(_ context.Context, rawToken string) (Principal, error) {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" || !IsValidTokenPrefix(rawToken) {
		return Principal{}, domain.NewError(domain.ErrUnauthenticated, "invalid bearer token")
	}
	hash := HashToken(rawToken)
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.tokensByHash[hash]
	if !ok {
		return Principal{}, domain.NewError(domain.ErrUnauthenticated, "invalid bearer token")
	}
	now := s.now().UTC()
	if rec.RevokedAt != nil {
		return Principal{}, domain.NewError(domain.ErrUnauthenticated, "token has been revoked")
	}
	if rec.ExpiresAt != nil && !now.Before(*rec.ExpiresAt) {
		return Principal{}, domain.NewError(domain.ErrUnauthenticated, "token has expired")
	}
	acc, ok := s.usersByID[rec.UserID]
	if !ok {
		return Principal{}, domain.NewError(domain.ErrUnauthenticated, "account not found")
	}
	if acc.expiresAt != nil && !now.Before(*acc.expiresAt) {
		return Principal{}, domain.NewError(domain.ErrUnauthenticated, "eval account has expired")
	}
	used := now
	rec.LastUsedAt = &used
	return Principal{
		UserID:       acc.user.ID,
		Kind:         acc.user.Kind,
		Scopes:       append([]string(nil), rec.Scopes...),
		ApprovalMode: acc.user.ApprovalMode,
	}, nil
}

// ActiveEvalUsers counts currently unexpired kind=eval accounts.
func (s *MemoryStore) ActiveEvalUsers() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	now := s.now().UTC()
	count := 0
	for _, acc := range s.usersByID {
		if acc.user.Kind == PrincipalEval && (acc.expiresAt == nil || now.Before(*acc.expiresAt)) {
			count++
		}
	}
	return count
}

// CreateEvalPrincipal creates an isolated eval user and short-lived twg_evl_ token.
func (s *MemoryStore) CreateEvalPrincipal(profile domain.User, ttl time.Duration, maxActive int) (user domain.User, rawToken string, expiresAt time.Time, err error) {
	if ttl <= 0 {
		ttl = 30 * time.Minute
	}
	raw, hash, err := GenerateToken(TokenPrefixEval)
	if err != nil {
		return domain.User{}, "", time.Time{}, domain.NewError(domain.ErrInternal, "failed to create eval token")
	}

	s.mu.Lock()
	now := s.now().UTC()
	active := 0
	for _, acc := range s.usersByID {
		if acc.user.Kind == PrincipalEval && (acc.expiresAt == nil || now.Before(*acc.expiresAt)) {
			active++
		}
	}
	if maxActive > 0 && active >= maxActive {
		s.mu.Unlock()
		return domain.User{}, "", time.Time{}, domain.NewError(domain.ErrRateLimited, "active eval user limit reached")
	}

	exp := now.Add(ttl)
	id := newID("evl_")
	mode := profile.ApprovalMode
	if mode == "" {
		mode = ApprovalModeExplicitApp
	}
	diet := profile.Diet
	if diet == "" {
		diet = domain.DietVeg
	}
	city := strings.TrimSpace(profile.City)
	if city == "" {
		city = "Bengaluru"
	}
	user = domain.User{
		ID:                       id,
		Email:                    id + "@eval.local",
		Name:                     "Eval User",
		Diet:                     diet,
		Allergens:                append([]string(nil), profile.Allergens...),
		AllergenProfileCompleted: true,
		City:                     city,
		BudgetPaise:              profile.BudgetPaise,
		ApprovalMode:             mode,
		Kind:                     PrincipalEval,
		CreatedAt:                now,
	}
	s.usersByID[id] = &account{user: user, expiresAt: &exp}
	s.usersByEmail[user.Email] = id
	rec := &TokenRecord{
		ID:        newID("evltok_"),
		UserID:    id,
		Name:      "eval-session",
		Kind:      PrincipalEval,
		TokenHash: hash,
		Scopes:    append([]string(nil), DefaultUserScopes...),
		CreatedAt: now,
		ExpiresAt: &exp,
	}
	s.tokensByHash[hash] = rec
	s.tokensByID[rec.ID] = hash
	hook := s.onCreateUser
	s.mu.Unlock()

	if hook != nil {
		hook(user)
	}
	s.writeAudit(id, "auth.eval.token", "user", id, "ok", map[string]string{
		"approval_mode": string(mode),
		"diet":          string(diet),
	})
	return user, raw, exp, nil
}

// HasRawTokenSecret exposes a test-safe check confirming no raw token is stored inside TokenRecord.
func (s *MemoryStore) TokenHashes() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]string, 0, len(s.tokensByHash))
	for h := range s.tokensByHash {
		out = append(out, h)
	}
	return out
}

func (s *MemoryStore) issueSessionLocked(user domain.User, now time.Time) (SessionPayload, error) {
	raw, hash, err := GenerateToken(TokenPrefixSession)
	if err != nil {
		return SessionPayload{}, domain.NewError(domain.ErrInternal, "failed to create session")
	}
	refRaw, refHash, err := GenerateToken(TokenPrefixSession)
	if err != nil {
		return SessionPayload{}, domain.NewError(domain.ErrInternal, "failed to create refresh token")
	}
	exp := now.Add(s.sessionTTL)
	rec := &TokenRecord{
		ID:        newID("ses_"),
		UserID:    user.ID,
		Name:      "session",
		Kind:      user.Kind,
		TokenHash: hash,
		Scopes:    append([]string(nil), DefaultUserScopes...),
		CreatedAt: now,
		ExpiresAt: &exp,
	}
	s.tokensByHash[hash] = rec
	s.tokensByID[rec.ID] = hash
	s.refreshHash[refHash] = rec.ID
	return SessionPayload{
		Token:        raw,
		RefreshToken: refRaw,
		ExpiresAt:    exp,
		User:         user,
	}, nil
}

func (s *MemoryStore) writeAudit(actorID, action, entityType, entityID, outcome string, meta map[string]string) {
	if s.audit == nil {
		return
	}
	s.audit.RecordAudit(domain.AuditEntry{
		ID:         newID("aud_"),
		ActorID:    actorID,
		Action:     action,
		EntityType: entityType,
		EntityID:   entityID,
		Outcome:    outcome,
		Metadata:   meta,
		OccurredAt: s.now().UTC(),
	})
}

func toMeta(rec *TokenRecord) TokenMeta {
	return TokenMeta{
		ID:         rec.ID,
		Name:       rec.Name,
		Scopes:     append([]string(nil), rec.Scopes...),
		LastUsedAt: rec.LastUsedAt,
		RevokedAt:  rec.RevokedAt,
		CreatedAt:  rec.CreatedAt,
	}
}

func isAllowedScope(sc string) bool {
	for _, s := range DefaultUserScopes {
		if s == sc {
			return true
		}
	}
	return false
}

func newID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

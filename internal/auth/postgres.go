package auth

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kirankumar-varri/twiggy/internal/domain"
	"github.com/kirankumar-varri/twiggy/internal/platform"
)

// PostgresStore is a PostgreSQL-backed Authenticator and credential store using pgxpool.
// All SQL is strictly parameterized and all bearer/refresh tokens are persisted as SHA-256 hex digests only.
type PostgresStore struct {
	pool       *pgxpool.Pool
	hasher     PasswordHasher
	now        func() time.Time
	sessionTTL time.Duration
}

// NewPostgresStore constructs a PostgreSQL-backed auth store.
// If hasher is nil, NewArgon2Hasher() is used.
func NewPostgresStore(pool *pgxpool.Pool, hasher PasswordHasher) *PostgresStore {
	if hasher == nil {
		hasher = NewArgon2Hasher()
	}
	return &PostgresStore{
		pool:       pool,
		hasher:     hasher,
		now:        time.Now,
		sessionTTL: 24 * time.Hour,
	}
}

// SetClock overrides time lookup for deterministic tests.
func (s *PostgresStore) SetClock(fn func() time.Time) {
	if fn != nil {
		s.now = fn
	}
}

// RegisterUser creates a new user account, an empty cart row, and an initial session inside a single transaction.
func (s *PostgresStore) RegisterUser(ctx context.Context, email, password, name, city string) (SessionPayload, error) {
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

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return SessionPayload{}, platform.MapPGError(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	_, err = tx.Exec(ctx, `
		INSERT INTO users (id, email, name, password_hash, kind, diet, allergens, allergen_profile_completed, city, approval_mode, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $11)
	`, user.ID, user.Email, user.Name, pwHash, string(user.Kind), string(user.Diet), user.Allergens, false, user.City, string(user.ApprovalMode), now)
	if err != nil {
		mapped := platform.MapPGError(err)
		if mapped.Code == domain.ErrValidation {
			return SessionPayload{}, domain.NewError(domain.ErrValidation, "email already registered")
		}
		return SessionPayload{}, mapped
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO carts (id, user_id, revision, updated_at)
		VALUES ($1, $2, 0, $3)
		ON CONFLICT (user_id) DO NOTHING
	`, newID("cart_"), user.ID, now); err != nil {
		return SessionPayload{}, platform.MapPGError(err)
	}

	payload, err := s.issueSessionTx(ctx, tx, user, now)
	if err != nil {
		return SessionPayload{}, err
	}
	s.writeAuditTx(ctx, tx, user.ID, "auth.signup", "user", user.ID, "ok", nil, now)

	if err := tx.Commit(ctx); err != nil {
		return SessionPayload{}, platform.MapPGError(err)
	}
	return payload, nil
}

// SignIn verifies email/password credentials using constant-time argon2id comparison and issues a session.
func (s *PostgresStore) SignIn(ctx context.Context, email, password string) (SessionPayload, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || password == "" {
		return SessionPayload{}, domain.NewError(domain.ErrUnauthenticated, "invalid email or password")
	}

	var (
		user         domain.User
		pwHash       *string
		kindStr      string
		dietStr      string
		modeStr      string
		allergens    []string
		expiresAtPtr *time.Time
	)
	err := s.pool.QueryRow(ctx, `
		SELECT id, email, name, password_hash, kind, diet, allergens, allergen_profile_completed, city, budget_paise, approval_mode, expires_at, created_at
		FROM users
		WHERE email = $1
	`, email).Scan(
		&user.ID, &user.Email, &user.Name, &pwHash,
		&kindStr, &dietStr, &allergens, &user.AllergenProfileCompleted, &user.City,
		&user.BudgetPaise, &modeStr, &expiresAtPtr, &user.CreatedAt,
	)
	now := s.now().UTC()
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			s.writeAudit(ctx, "", "auth.signin", "user", "", "denied", map[string]string{"reason": "invalid_credentials"}, now)
			return SessionPayload{}, domain.NewError(domain.ErrUnauthenticated, "invalid email or password")
		}
		return SessionPayload{}, platform.MapPGError(err)
	}

	if pwHash == nil || !s.hasher.Verify(password, *pwHash) {
		s.writeAudit(ctx, user.ID, "auth.signin", "user", user.ID, "denied", map[string]string{"reason": "invalid_credentials"}, now)
		return SessionPayload{}, domain.NewError(domain.ErrUnauthenticated, "invalid email or password")
	}
	if expiresAtPtr != nil && !now.Before(*expiresAtPtr) {
		return SessionPayload{}, domain.NewError(domain.ErrUnauthenticated, "account has expired")
	}
	user.Kind = PrincipalKind(kindStr)
	user.Diet = domain.Diet(dietStr)
	user.ApprovalMode = ApprovalMode(modeStr)
	user.Allergens = nonNilStrings(allergens)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return SessionPayload{}, platform.MapPGError(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	payload, err := s.issueSessionTx(ctx, tx, user, now)
	if err != nil {
		return SessionPayload{}, err
	}
	s.writeAuditTx(ctx, tx, user.ID, "auth.signin", "user", user.ID, "ok", nil, now)

	if err := tx.Commit(ctx); err != nil {
		return SessionPayload{}, platform.MapPGError(err)
	}
	return payload, nil
}

// RefreshSession rotates a valid refresh token inside a single transaction.
func (s *PostgresStore) RefreshSession(ctx context.Context, refreshToken string) (SessionPayload, error) {
	refreshToken = strings.TrimSpace(refreshToken)
	if refreshToken == "" || !IsValidTokenPrefix(refreshToken) {
		return SessionPayload{}, domain.NewError(domain.ErrUnauthenticated, "invalid refresh token")
	}
	refHash := HashToken(refreshToken)
	now := s.now().UTC()

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return SessionPayload{}, platform.MapPGError(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var (
		sesID       string
		sesExpires  time.Time
		sesRevoked  *time.Time
		user        domain.User
		kindStr     string
		dietStr     string
		modeStr     string
		allergens   []string
		userExpires *time.Time
	)
	err = tx.QueryRow(ctx, `
		SELECT s.id, s.expires_at, s.revoked_at,
		       u.id, u.email, u.name, u.kind, u.diet, u.allergens, u.allergen_profile_completed, u.city, u.budget_paise, u.approval_mode, u.expires_at, u.created_at
		FROM sessions s
		JOIN users u ON u.id = s.user_id
		WHERE s.refresh_token_hash = $1
		FOR UPDATE OF s
	`, refHash).Scan(
		&sesID, &sesExpires, &sesRevoked,
		&user.ID, &user.Email, &user.Name, &kindStr, &dietStr, &allergens, &user.AllergenProfileCompleted,
		&user.City, &user.BudgetPaise, &modeStr, &userExpires, &user.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return SessionPayload{}, domain.NewError(domain.ErrUnauthenticated, "invalid refresh token")
		}
		return SessionPayload{}, platform.MapPGError(err)
	}
	if sesRevoked != nil || !now.Before(sesExpires) {
		return SessionPayload{}, domain.NewError(domain.ErrUnauthenticated, "refresh token expired or revoked")
	}
	if userExpires != nil && !now.Before(*userExpires) {
		return SessionPayload{}, domain.NewError(domain.ErrUnauthenticated, "account has expired")
	}
	user.Kind = PrincipalKind(kindStr)
	user.Diet = domain.Diet(dietStr)
	user.ApprovalMode = ApprovalMode(modeStr)
	user.Allergens = nonNilStrings(allergens)

	if _, err := tx.Exec(ctx, `
		UPDATE sessions SET revoked_at = $1, refresh_token_hash = NULL WHERE id = $2
	`, now, sesID); err != nil {
		return SessionPayload{}, platform.MapPGError(err)
	}

	payload, err := s.issueSessionTx(ctx, tx, user, now)
	if err != nil {
		return SessionPayload{}, err
	}
	s.writeAuditTx(ctx, tx, user.ID, "auth.refresh", "user", user.ID, "ok", nil, now)

	if err := tx.Commit(ctx); err != nil {
		return SessionPayload{}, platform.MapPGError(err)
	}
	return payload, nil
}

// CreatePAT creates a scoped personal access token, storing only its SHA-256 hex digest.
func (s *PostgresStore) CreatePAT(ctx context.Context, userID, name string, scopes []string, ttl time.Duration) (TokenMeta, string, error) {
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

	now := s.now().UTC()
	var exp *time.Time
	if ttl > 0 {
		t := now.Add(ttl)
		exp = &t
	}
	id := newID("pat_")

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return TokenMeta{}, "", platform.MapPGError(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
		INSERT INTO personal_access_tokens (id, user_id, name, token_hash, scopes, expires_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`, id, userID, name, hash, scopes, exp, now); err != nil {
		return TokenMeta{}, "", platform.MapPGError(err)
	}
	s.writeAuditTx(ctx, tx, userID, "auth.pat.create", "pat", id, "ok", map[string]string{"name": name}, now)

	if err := tx.Commit(ctx); err != nil {
		return TokenMeta{}, "", platform.MapPGError(err)
	}
	return TokenMeta{
		ID:        id,
		Name:      name,
		Scopes:    append([]string(nil), scopes...),
		CreatedAt: now,
	}, raw, nil
}

// ListPATs returns metadata for PATs owned by userID (never includes token hash or secret).
func (s *PostgresStore) ListPATs(ctx context.Context, userID string) ([]TokenMeta, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, scopes, last_used_at, revoked_at, created_at
		FROM personal_access_tokens
		WHERE user_id = $1
		ORDER BY created_at DESC
	`, userID)
	if err != nil {
		return nil, platform.MapPGError(err)
	}
	defer rows.Close()

	out := []TokenMeta{}
	for rows.Next() {
		var m TokenMeta
		var scopes []string
		if err := rows.Scan(&m.ID, &m.Name, &scopes, &m.LastUsedAt, &m.RevokedAt, &m.CreatedAt); err != nil {
			return nil, platform.MapPGError(err)
		}
		m.Scopes = nonNilStrings(scopes)
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, platform.MapPGError(err)
	}
	return out, nil
}

// RevokeToken revokes a PAT or session owned by userID.
func (s *PostgresStore) RevokeToken(ctx context.Context, userID, tokenID string) error {
	now := s.now().UTC()
	var tagRows int64
	if strings.HasPrefix(tokenID, "pat_") {
		tag, err := s.pool.Exec(ctx, `
			UPDATE personal_access_tokens
			SET revoked_at = COALESCE(revoked_at, $1)
			WHERE id = $2 AND user_id = $3
		`, now, tokenID, userID)
		if err != nil {
			return platform.MapPGError(err)
		}
		tagRows = tag.RowsAffected()
	} else {
		tag, err := s.pool.Exec(ctx, `
			UPDATE sessions
			SET revoked_at = COALESCE(revoked_at, $1), refresh_token_hash = NULL
			WHERE id = $2 AND user_id = $3
		`, now, tokenID, userID)
		if err != nil {
			return platform.MapPGError(err)
		}
		tagRows = tag.RowsAffected()
	}
	if tagRows == 0 {
		return domain.NewError(domain.ErrNotFound, "token not found")
	}
	s.writeAudit(ctx, userID, "auth.token.revoke", "token", tokenID, "ok", nil, now)
	return nil
}

// RevokeRawToken revokes the session or PAT matching rawToken.
func (s *PostgresStore) RevokeRawToken(ctx context.Context, rawToken string) error {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" || !IsValidTokenPrefix(rawToken) {
		return domain.NewError(domain.ErrUnauthenticated, "invalid token")
	}
	hash := HashToken(rawToken)
	now := s.now().UTC()

	var id, userID string
	var err error
	if strings.HasPrefix(rawToken, TokenPrefixPAT) {
		err = s.pool.QueryRow(ctx, `
			UPDATE personal_access_tokens
			SET revoked_at = COALESCE(revoked_at, $1)
			WHERE token_hash = $2
			RETURNING id, user_id
		`, now, hash).Scan(&id, &userID)
	} else {
		err = s.pool.QueryRow(ctx, `
			UPDATE sessions
			SET revoked_at = COALESCE(revoked_at, $1), refresh_token_hash = NULL
			WHERE token_hash = $2
			RETURNING id, user_id
		`, now, hash).Scan(&id, &userID)
	}
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(domain.ErrUnauthenticated, "invalid token")
		}
		return platform.MapPGError(err)
	}
	s.writeAudit(ctx, userID, "auth.signout", "token", id, "ok", nil, now)
	return nil
}

// Authenticate validates a bearer token by SHA-256 hash lookup across sessions and PATs.
func (s *PostgresStore) Authenticate(ctx context.Context, rawToken string) (Principal, error) {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" || !IsValidTokenPrefix(rawToken) {
		return Principal{}, domain.NewError(domain.ErrUnauthenticated, "invalid bearer token")
	}
	hash := HashToken(rawToken)
	now := s.now().UTC()

	var (
		tokID      string
		userID     string
		kindStr    string
		modeStr    string
		scopes     []string
		tokExpires *time.Time
		tokRevoked *time.Time
		usrExpires *time.Time
		err        error
	)

	if strings.HasPrefix(rawToken, TokenPrefixPAT) {
		err = s.pool.QueryRow(ctx, `
			SELECT p.id, p.user_id, u.kind, u.approval_mode, p.scopes, p.expires_at, p.revoked_at, u.expires_at
			FROM personal_access_tokens p
			JOIN users u ON u.id = p.user_id
			WHERE p.token_hash = $1
		`, hash).Scan(&tokID, &userID, &kindStr, &modeStr, &scopes, &tokExpires, &tokRevoked, &usrExpires)
	} else {
		err = s.pool.QueryRow(ctx, `
			SELECT s.id, s.user_id, u.kind, u.approval_mode, s.scopes, s.expires_at, s.revoked_at, u.expires_at
			FROM sessions s
			JOIN users u ON u.id = s.user_id
			WHERE s.token_hash = $1
		`, hash).Scan(&tokID, &userID, &kindStr, &modeStr, &scopes, &tokExpires, &tokRevoked, &usrExpires)
	}
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Principal{}, domain.NewError(domain.ErrUnauthenticated, "invalid bearer token")
		}
		return Principal{}, platform.MapPGError(err)
	}
	if tokRevoked != nil {
		return Principal{}, domain.NewError(domain.ErrUnauthenticated, "token has been revoked")
	}
	if tokExpires != nil && !now.Before(*tokExpires) {
		return Principal{}, domain.NewError(domain.ErrUnauthenticated, "token has expired")
	}
	if usrExpires != nil && !now.Before(*usrExpires) {
		return Principal{}, domain.NewError(domain.ErrUnauthenticated, "eval account has expired")
	}

	if strings.HasPrefix(rawToken, TokenPrefixPAT) {
		_, _ = s.pool.Exec(ctx, `UPDATE personal_access_tokens SET last_used_at = $1 WHERE id = $2`, now, tokID)
	}

	return Principal{
		UserID:       userID,
		Kind:         PrincipalKind(kindStr),
		Scopes:       nonNilStrings(scopes),
		ApprovalMode: ApprovalMode(modeStr),
	}, nil
}

// ActiveEvalUsers counts currently unexpired kind='eval' accounts.
func (s *PostgresStore) ActiveEvalUsers(ctx context.Context) (int, error) {
	now := s.now().UTC()
	var count int
	err := s.pool.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM users
		WHERE kind = 'eval' AND (expires_at IS NULL OR expires_at > $1)
	`, now).Scan(&count)
	if err != nil {
		return 0, platform.MapPGError(err)
	}
	return count, nil
}

// CreateEvalPrincipal atomically enforces maxActive eval users, creates an isolated eval account,
// initializes its cart, and returns a short-lived twg_evl_ token (storing only its SHA-256 hash).
func (s *PostgresStore) CreateEvalPrincipal(ctx context.Context, profile domain.User, ttl time.Duration, maxActive int) (domain.User, string, time.Time, error) {
	if ttl <= 0 {
		ttl = 30 * time.Minute
	}
	raw, hash, err := GenerateToken(TokenPrefixEval)
	if err != nil {
		return domain.User{}, "", time.Time{}, domain.NewError(domain.ErrInternal, "failed to create eval token")
	}

	now := s.now().UTC()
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
	user := domain.User{
		ID:                       id,
		Email:                    id + "@eval.local",
		Name:                     "Eval User",
		Diet:                     diet,
		Allergens:                nonNilStrings(profile.Allergens),
		AllergenProfileCompleted: true,
		City:                     city,
		BudgetPaise:              profile.BudgetPaise,
		ApprovalMode:             mode,
		Kind:                     PrincipalEval,
		CreatedAt:                now,
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.User{}, "", time.Time{}, platform.MapPGError(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Lock a transaction-scoped key only (safe with PgBouncer transaction pooling!).
	if maxActive > 0 {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(72839104)`); err != nil {
			return domain.User{}, "", time.Time{}, platform.MapPGError(err)
		}
		var active int
		if err := tx.QueryRow(ctx, `
			SELECT COUNT(*)
			FROM users
			WHERE kind = 'eval' AND (expires_at IS NULL OR expires_at > $1)
		`, now).Scan(&active); err != nil {
			return domain.User{}, "", time.Time{}, platform.MapPGError(err)
		}
		if active >= maxActive {
			return domain.User{}, "", time.Time{}, domain.NewError(domain.ErrRateLimited, "active eval user limit reached")
		}
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO users (id, email, name, kind, diet, allergens, allergen_profile_completed, city, budget_paise, approval_mode, expires_at, created_at, updated_at)
		VALUES ($1, $2, $3, 'eval', $4, $5, $6, $7, $8, $9, $10, $11, $11)
	`, user.ID, user.Email, user.Name, string(user.Diet), user.Allergens, true, user.City, user.BudgetPaise, string(user.ApprovalMode), exp, now); err != nil {
		return domain.User{}, "", time.Time{}, platform.MapPGError(err)
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO carts (id, user_id, revision, updated_at)
		VALUES ($1, $2, 0, $3)
	`, newID("cart_"), user.ID, now); err != nil {
		return domain.User{}, "", time.Time{}, platform.MapPGError(err)
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO sessions (id, user_id, token_hash, scopes, expires_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, newID("evltok_"), user.ID, hash, DefaultUserScopes, exp, now); err != nil {
		return domain.User{}, "", time.Time{}, platform.MapPGError(err)
	}

	s.writeAuditTx(ctx, tx, user.ID, "auth.eval.token", "user", user.ID, "ok", map[string]string{
		"approval_mode": string(mode),
		"diet":          string(diet),
	}, now)

	if err := tx.Commit(ctx); err != nil {
		return domain.User{}, "", time.Time{}, platform.MapPGError(err)
	}
	return user, raw, exp, nil
}

// SetUserApprovalMode updates an account's ApprovalMode (app/GraphQL only).
func (s *PostgresStore) SetUserApprovalMode(ctx context.Context, userID string, mode ApprovalMode) error {
	if _, ok := domain.ParseApprovalMode(string(mode)); !ok {
		return domain.NewError(domain.ErrValidation, "invalid approval_mode value")
	}
	now := s.now().UTC()
	tag, err := s.pool.Exec(ctx, `
		UPDATE users SET approval_mode = $1, updated_at = $2 WHERE id = $3
	`, string(mode), now, userID)
	if err != nil {
		return platform.MapPGError(err)
	}
	if tag.RowsAffected() == 0 {
		return domain.NewError(domain.ErrNotFound, "user not found")
	}
	s.writeAudit(ctx, userID, "auth.approval_mode.update", "user", userID, "ok", map[string]string{
		"approval_mode": string(mode),
	}, now)
	return nil
}

// GetUser loads a user profile by ID.
func (s *PostgresStore) GetUser(ctx context.Context, userID string) (domain.User, error) {
	var (
		u         domain.User
		kindStr   string
		dietStr   string
		modeStr   string
		allergens []string
	)
	err := s.pool.QueryRow(ctx, `
		SELECT id, email, name, kind, diet, allergens, allergen_profile_completed, city, budget_paise, approval_mode, created_at
		FROM users
		WHERE id = $1
	`, userID).Scan(&u.ID, &u.Email, &u.Name, &kindStr, &dietStr, &allergens, &u.AllergenProfileCompleted, &u.City, &u.BudgetPaise, &modeStr, &u.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.User{}, domain.NewError(domain.ErrNotFound, "user not found")
		}
		return domain.User{}, platform.MapPGError(err)
	}
	u.Kind = PrincipalKind(kindStr)
	u.Diet = domain.Diet(dietStr)
	u.ApprovalMode = ApprovalMode(modeStr)
	u.Allergens = nonNilStrings(allergens)
	return u, nil
}

// RecordAudit writes a redacted audit entry directly to audit_log.
func (s *PostgresStore) RecordAudit(ctx context.Context, entry domain.AuditEntry) error {
	if entry.ID == "" {
		entry.ID = newID("aud_")
	}
	if entry.OccurredAt.IsZero() {
		entry.OccurredAt = s.now().UTC()
	}
	meta := entry.Metadata
	if meta == nil {
		meta = map[string]string{}
	}
	metaJSON, _ := json.Marshal(meta)
	_, err := s.pool.Exec(ctx, `
		INSERT INTO audit_log (id, actor_id, action, entity_type, entity_id, outcome, metadata, occurred_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8)
	`, entry.ID, entry.ActorID, entry.Action, entry.EntityType, entry.EntityID, entry.Outcome, string(metaJSON), entry.OccurredAt)
	if err != nil {
		return platform.MapPGError(err)
	}
	return nil
}

func (s *PostgresStore) issueSessionTx(ctx context.Context, tx pgx.Tx, user domain.User, now time.Time) (SessionPayload, error) {
	raw, hash, err := GenerateToken(TokenPrefixSession)
	if err != nil {
		return SessionPayload{}, domain.NewError(domain.ErrInternal, "failed to create session")
	}
	refRaw, refHash, err := GenerateToken(TokenPrefixSession)
	if err != nil {
		return SessionPayload{}, domain.NewError(domain.ErrInternal, "failed to create refresh token")
	}
	exp := now.Add(s.sessionTTL)
	if _, err := tx.Exec(ctx, `
		INSERT INTO sessions (id, user_id, token_hash, refresh_token_hash, scopes, expires_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`, newID("ses_"), user.ID, hash, refHash, DefaultUserScopes, exp, now); err != nil {
		return SessionPayload{}, platform.MapPGError(err)
	}
	return SessionPayload{
		Token:        raw,
		RefreshToken: refRaw,
		ExpiresAt:    exp,
		User:         user,
	}, nil
}

func (s *PostgresStore) writeAuditTx(ctx context.Context, tx pgx.Tx, actorID, action, entityType, entityID, outcome string, meta map[string]string, now time.Time) {
	if meta == nil {
		meta = map[string]string{}
	}
	metaJSON, _ := json.Marshal(meta)
	_, _ = tx.Exec(ctx, `
		INSERT INTO audit_log (id, actor_id, action, entity_type, entity_id, outcome, metadata, occurred_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8)
	`, newID("aud_"), actorID, action, entityType, entityID, outcome, string(metaJSON), now)
}

func (s *PostgresStore) writeAudit(ctx context.Context, actorID, action, entityType, entityID, outcome string, meta map[string]string, now time.Time) {
	_ = s.RecordAudit(ctx, domain.AuditEntry{
		ID:         newID("aud_"),
		ActorID:    actorID,
		Action:     action,
		EntityType: entityType,
		EntityID:   entityID,
		Outcome:    outcome,
		Metadata:   meta,
		OccurredAt: now,
	})
}

func nonNilStrings(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

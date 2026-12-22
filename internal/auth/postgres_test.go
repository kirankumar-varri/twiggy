package auth

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kirankumar-varri/twiggy/internal/domain"
	"github.com/kirankumar-varri/twiggy/internal/platform"
)

func openTestAuthPG(t *testing.T) (*PostgresStore, func()) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := platform.OpenDB(ctx, dsn)
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	if _, err := platform.RunMigrations(ctx, pool, "../../db/migrations"); err != nil {
		pool.Close()
		t.Fatalf("RunMigrations failed: %v", err)
	}
	store := NewPostgresStore(pool, NewArgon2Hasher())
	return store, func() { pool.Close() }
}

func TestPostgresAuthLifecycleAndTokenHashing(t *testing.T) {
	store, cleanup := openTestAuthPG(t)
	defer cleanup()

	ctx := context.Background()
	email := newID("pg_auth_") + "@example.com"
	password := "secure-pg-pass-123"
	t.Cleanup(func() {
		_, _ = store.pool.Exec(ctx, `DELETE FROM users WHERE email = $1`, email)
	})

	sess, err := store.RegisterUser(ctx, email, password, "PG User", "Bengaluru")
	if err != nil {
		t.Fatalf("RegisterUser failed: %v", err)
	}
	if !strings.HasPrefix(sess.Token, TokenPrefixSession) {
		t.Fatalf("expected session prefix, got %q", sess.Token)
	}

	// Verify DB stores PHC argon2id hash (never raw password) and SHA-256 token digests only.
	var storedHash string
	if err := store.pool.QueryRow(ctx, `SELECT password_hash FROM users WHERE id = $1`, sess.User.ID).Scan(&storedHash); err != nil {
		t.Fatalf("query password_hash failed: %v", err)
	}
	if !strings.HasPrefix(storedHash, "$argon2id$v=19$m=65536,t=3,p=2$") || strings.Contains(storedHash, password) {
		t.Fatalf("expected argon2id PHC hash, got %q", storedHash)
	}

	var storedTokHash, storedRefHash string
	if err := store.pool.QueryRow(ctx, `SELECT token_hash, refresh_token_hash FROM sessions WHERE user_id = $1`, sess.User.ID).Scan(&storedTokHash, &storedRefHash); err != nil {
		t.Fatalf("query sessions failed: %v", err)
	}
	if storedTokHash == sess.Token || storedRefHash == sess.RefreshToken || len(storedTokHash) != 64 || len(storedRefHash) != 64 {
		t.Fatalf("expected 64-char SHA-256 digests only")
	}

	// Duplicate email returns clean VALIDATION_ERROR without leaking constraint names.
	if _, err := store.RegisterUser(ctx, email, password, "Dup", "Bengaluru"); err == nil {
		t.Fatal("expected duplicate email error")
	} else if de, _ := domain.AsDomainError(err); de.Code != domain.ErrValidation || strings.Contains(de.Message, "users_email_key") {
		t.Fatalf("unexpected duplicate error: %+v", de)
	}

	// Wrong password fails.
	if _, err := store.SignIn(ctx, email, "wrong-password-123"); err == nil {
		t.Fatal("expected wrong password to fail")
	}

	// Valid sign-in succeeds.
	sess2, err := store.SignIn(ctx, email, password)
	if err != nil {
		t.Fatalf("SignIn failed: %v", err)
	}

	// Authenticate works.
	p, err := store.Authenticate(ctx, sess2.Token)
	if err != nil || p.UserID != sess.User.ID || p.ApprovalMode != ApprovalModeExplicitApp {
		t.Fatalf("Authenticate failed: p=%+v err=%v", p, err)
	}

	// Refresh rotates old token.
	refreshed, err := store.RefreshSession(ctx, sess2.RefreshToken)
	if err != nil {
		t.Fatalf("RefreshSession failed: %v", err)
	}
	if _, err := store.Authenticate(ctx, sess2.Token); err == nil {
		t.Fatal("expected rotated session token to be revoked")
	}
	if _, err := store.Authenticate(ctx, refreshed.Token); err != nil {
		t.Fatalf("expected refreshed token to authenticate: %v", err)
	}

	// PAT create, scope verification, list, and revoke.
	meta, patRaw, err := store.CreatePAT(ctx, sess.User.ID, "MCP CLI", []string{ScopeCatalogRead, ScopeOrderRead}, time.Hour)
	if err != nil {
		t.Fatalf("CreatePAT failed: %v", err)
	}
	patPrincipal, err := store.Authenticate(ctx, patRaw)
	if err != nil || !patPrincipal.HasScope(ScopeCatalogRead) || patPrincipal.HasScope(ScopeOrderPlace) {
		t.Fatalf("unexpected PAT principal: %+v err=%v", patPrincipal, err)
	}
	list, err := store.ListPATs(ctx, sess.User.ID)
	if err != nil || len(list) != 1 || list[0].ID != meta.ID {
		t.Fatalf("unexpected PAT list: %+v err=%v", list, err)
	}
	if err := store.RevokeToken(ctx, sess.User.ID, meta.ID); err != nil {
		t.Fatalf("RevokeToken failed: %v", err)
	}
	if _, err := store.Authenticate(ctx, patRaw); err == nil {
		t.Fatal("expected revoked PAT to fail")
	}

	// SignOut revokes active token.
	if err := store.RevokeRawToken(ctx, refreshed.Token); err != nil {
		t.Fatalf("RevokeRawToken failed: %v", err)
	}
	if _, err := store.Authenticate(ctx, refreshed.Token); err == nil {
		t.Fatal("expected signed-out token to fail")
	}
}

func TestPostgresEvalIsolationAndActiveCap(t *testing.T) {
	store, cleanup := openTestAuthPG(t)
	defer cleanup()

	ctx := context.Background()
	// Count any pre-existing active eval users so cap test is isolated.
	baseActive, err := store.ActiveEvalUsers(ctx)
	if err != nil {
		t.Fatalf("ActiveEvalUsers failed: %v", err)
	}
	maxCap := baseActive + 2

	u1, tok1, _, err := store.CreateEvalPrincipal(ctx, domain.User{Diet: domain.DietVeg, City: "Bengaluru"}, 15*time.Minute, maxCap)
	if err != nil {
		t.Fatalf("first CreateEvalPrincipal failed: %v", err)
	}
	u2, tok2, _, err := store.CreateEvalPrincipal(ctx, domain.User{Diet: domain.DietJain, City: "Pune"}, 15*time.Minute, maxCap)
	if err != nil {
		t.Fatalf("second CreateEvalPrincipal failed: %v", err)
	}
	t.Cleanup(func() {
		_, _ = store.pool.Exec(ctx, `DELETE FROM users WHERE id = ANY($1)`, []string{u1.ID, u2.ID})
	})

	if u1.ID == u2.ID {
		t.Fatal("eval users must be isolated")
	}
	p1, err := store.Authenticate(ctx, tok1)
	if err != nil || p1.UserID != u1.ID || p1.Kind != PrincipalEval {
		t.Fatalf("unexpected eval principal 1: %+v err=%v", p1, err)
	}
	p2, err := store.Authenticate(ctx, tok2)
	if err != nil || p2.UserID != u2.ID || p2.Kind != PrincipalEval {
		t.Fatalf("unexpected eval principal 2: %+v err=%v", p2, err)
	}

	// 3rd eval user must hit cap -> RATE_LIMITED.
	if _, _, _, err := store.CreateEvalPrincipal(ctx, domain.User{City: "Delhi"}, 15*time.Minute, maxCap); err == nil {
		t.Fatal("expected active eval user cap to reject 3rd user")
	} else if de, _ := domain.AsDomainError(err); de.Code != domain.ErrRateLimited {
		t.Fatalf("expected RATE_LIMITED, got %s", de.Code)
	}
}

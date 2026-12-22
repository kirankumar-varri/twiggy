package agent

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kirankumar-varri/twiggy/internal/platform"
)

func TestPostgresSessionStoreIsolationAndPersistence(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := platform.OpenDB(ctx, dsn)
	if err != nil {
		t.Fatalf("OpenDB: %v", err)
	}
	defer pool.Close()

	if _, err := platform.RunMigrations(ctx, pool, "../../db/migrations"); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}

	userA := "tsess_a_" + time.Now().Format("150405.000000")
	userB := "tsess_b_" + time.Now().Format("150405.000000")
	for _, uid := range []string{userA, userB} {
		if _, err := pool.Exec(ctx, `
			INSERT INTO users (id, email, name, kind, diet, allergens, city, approval_mode)
			VALUES ($1, $2, 'Session Test', 'eval', 'VEG', '{}', 'Bengaluru', 'explicit_app')
			ON CONFLICT (id) DO NOTHING
		`, uid, uid+"@eval.local"); err != nil {
			t.Fatalf("insert user %s: %v", uid, err)
		}
		t.Cleanup(func() {
			_, _ = pool.Exec(context.Background(), `DELETE FROM agent_sessions WHERE user_id = $1`, uid)
			_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, uid)
		})
	}

	store := NewPostgresSessionStore(pool)
	sid := "shared_session_id"
	if err := store.Save(ctx, &Session{
		SessionID: sid,
		UserID:    userA,
		State:     StateAwaitApproval,
		Summary:   "safe veg meal previewed",
		Messages:  []Message{{Role: RoleUser, Content: "veg dosa"}},
	}); err != nil {
		t.Fatalf("Save userA: %v", err)
	}

	// User A sees persisted session.
	gotA, foundA, err := store.Get(ctx, userA, sid)
	if err != nil || !foundA || gotA.State != StateAwaitApproval || gotA.Summary != "safe veg meal previewed" {
		t.Fatalf("Get userA mismatch: found=%v sess=%+v err=%v", foundA, gotA, err)
	}

	// User B cannot read or delete User A's session with the same session_id.
	if gotB, foundB, err := store.Get(ctx, userB, sid); err != nil || foundB || gotB != nil {
		t.Fatalf("cross-user session read leaked: found=%v sess=%+v err=%v", foundB, gotB, err)
	}
	if err := store.Delete(ctx, userB, sid); err != nil {
		t.Fatalf("Delete userB: %v", err)
	}
	if _, foundStill, err := store.Get(ctx, userA, sid); err != nil || !foundStill {
		t.Fatalf("User B deleted User A's session! found=%v err=%v", foundStill, err)
	}

	// User A can delete own session.
	if err := store.Delete(ctx, userA, sid); err != nil {
		t.Fatalf("Delete userA: %v", err)
	}
	if _, foundAfter, err := store.Get(ctx, userA, sid); err != nil || foundAfter {
		t.Fatalf("expected session deleted, found=%v err=%v", foundAfter, err)
	}
}

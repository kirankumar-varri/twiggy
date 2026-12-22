package commerce

import (
	"context"
	"testing"

	"github.com/kirankumar-varri/twiggy/internal/domain"
)

func TestH5_PostgresDeniedPlaceOrderAuditPersists(t *testing.T) {
	store, cleanup := openTestCommercePG(t)
	defer cleanup()
	ctx := context.Background()

	user := makePGUser(t, store, domain.DietVeg, nil, domain.ApprovalModeExplicitApp)
	if _, err := store.AddToCart(ctx, user, AddToCartInput{DishID: "D0001", Quantity: 1}); err != nil {
		t.Fatalf("AddToCart failed: %v", err)
	}
	prev, err := store.PreviewOrder(ctx, user, PreviewOrderInput{})
	if err != nil {
		t.Fatalf("PreviewOrder failed: %v", err)
	}

	// PlaceOrder without approval -> must fail with CONFIRMATION_REQUIRED AND persist audit row!
	if _, err := store.PlaceOrder(ctx, user, PlaceOrderInput{ConfirmationID: prev.ConfirmationID}); err == nil {
		t.Fatal("expected PlaceOrder without approval to fail")
	} else if de, ok := domain.AsDomainError(err); !ok || de.Code != domain.ErrConfirmationRequired {
		t.Fatalf("expected CONFIRMATION_REQUIRED, got %v", err)
	}

	var deniedCount int
	if err := store.pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM audit_log
		WHERE actor_id = $1 AND action = 'approval.consume' AND outcome = 'denied' AND entity_id = $2
	`, user.UserID, prev.ConfirmationID).Scan(&deniedCount); err != nil {
		t.Fatalf("query audit_log: %v", err)
	}
	if deniedCount == 0 {
		t.Fatal("expected denied approval.consume audit_log row to persist after PlaceOrder error rollback")
	}

	// Expire the approval and retry PlaceOrder: must NOT deadlock, must persist state='EXPIRED' and denied audit row.
	if _, err := store.pool.Exec(ctx, `UPDATE approvals SET expires_at = NOW() - INTERVAL '1 minute' WHERE id = $1 AND user_id = $2`, prev.ConfirmationID, user.UserID); err != nil {
		t.Fatalf("expire approval: %v", err)
	}
	if _, err := store.PlaceOrder(ctx, user, PlaceOrderInput{ConfirmationID: prev.ConfirmationID}); err == nil {
		t.Fatal("expected expired PlaceOrder to fail")
	} else if de, ok := domain.AsDomainError(err); !ok || de.Code != domain.ErrConfirmationExpired {
		t.Fatalf("expected CONFIRMATION_EXPIRED, got %v", err)
	}
	var state string
	if err := store.pool.QueryRow(ctx, `SELECT state FROM approvals WHERE id = $1 AND user_id = $2`, prev.ConfirmationID, user.UserID).Scan(&state); err != nil {
		t.Fatalf("query approval state: %v", err)
	}
	if state != "EXPIRED" {
		t.Fatalf("expected approval state EXPIRED to persist post-rollback, got %q", state)
	}
	var expiredDeniedCount int
	if err := store.pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM audit_log
		WHERE actor_id = $1 AND action = 'approval.consume' AND outcome = 'denied' AND entity_id = $2 AND metadata->>'reason' = 'expired'
	`, user.UserID, prev.ConfirmationID).Scan(&expiredDeniedCount); err != nil {
		t.Fatalf("query expired audit_log: %v", err)
	}
	if expiredDeniedCount == 0 {
		t.Fatal("expected expired approval.consume audit_log row to persist after PlaceOrder rollback")
	}
}

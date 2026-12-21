package approval

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kirankumar-varri/twiggy/internal/auth"
	"github.com/kirankumar-varri/twiggy/internal/domain"
)

func TestApprovalAtomicityReplayAndGuards(t *testing.T) {
	svc := NewService(nil)
	now := time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC)
	svc.SetClock(func() time.Time { return now })

	alice := auth.Principal{UserID: "u-alice", Kind: auth.PrincipalUser, ApprovalMode: auth.ApprovalModeExplicitApp}
	bob := auth.Principal{UserID: "u-bob", Kind: auth.PrincipalUser, ApprovalMode: auth.ApprovalModeExplicitApp}

	preview, err := svc.CreatePreview(context.Background(), CreateInput{
		UserID:         alice.UserID,
		CartID:         "cart-1",
		CartRevision:   1,
		RestaurantID:   "R001",
		RestaurantName: "Chaat Hub 1",
		AddressID:      "addr-1",
		AddressLabel:   "Home",
		Items:          []domain.CartItem{{DishID: "D0001", Name: "Dosa", Quantity: 1, UnitPricePaise: 34300, LineTotalPaise: 34300, Safe: true}},
		Pricing:        domain.ComputePricing(34300),
		ETAMinutes:     25,
		ETABasis:       "city_fallback",
	})
	if err != nil {
		t.Fatalf("CreatePreview failed: %v", err)
	}
	if preview.State != domain.ApprovalStatePending {
		t.Fatalf("expected PENDING, got %s", preview.State)
	}

	// LLM channel cannot approve.
	if _, err := svc.Approve(context.Background(), alice, preview.ConfirmationID, "llm", false); err == nil {
		t.Fatal("expected LLM channel approve to be rejected")
	}

	// Unapproved consume fails.
	if _, err := svc.Consume(context.Background(), alice, preview.ConfirmationID, false, func(Record) (string, error) {
		return "ord-bad", nil
	}); err == nil {
		t.Fatal("expected unapproved consume to fail")
	}

	// Cross-user approve & consume return NOT_FOUND.
	if _, err := svc.Approve(context.Background(), bob, preview.ConfirmationID, ChannelApp, false); err == nil {
		t.Fatal("expected cross-user approve to fail")
	} else if de, _ := domain.AsDomainError(err); de.Code != domain.ErrNotFound {
		t.Fatalf("expected NOT_FOUND, got %s", de.Code)
	}

	// Legitimate approve.
	approved, err := svc.Approve(context.Background(), alice, preview.ConfirmationID, ChannelApp, false)
	if err != nil || approved.State != domain.ApprovalStateApproved {
		t.Fatalf("Approve failed: %+v err=%v", approved, err)
	}

	// 50 concurrent Consume calls -> exactly 1 creator call, 49 replays.
	var created int64
	var replays int64
	var wg sync.WaitGroup
	errs := make(chan error, 50)
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := svc.Consume(context.Background(), alice, preview.ConfirmationID, false, func(Record) (string, error) {
				atomic.AddInt64(&created, 1)
				return "ord-single", nil
			})
			if err != nil {
				errs <- err
				return
			}
			if res.OrderID != "ord-single" {
				errs <- domain.NewError(domain.ErrInternal, "unexpected order ID "+res.OrderID)
				return
			}
			if res.Replayed {
				atomic.AddInt64(&replays, 1)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent Consume error: %v", err)
	}
	if created != 1 || replays != 49 {
		t.Fatalf("expected created=1 replays=49, got created=%d replays=%d", created, replays)
	}

	// Expiry test.
	expPreview, _ := svc.CreatePreview(context.Background(), CreateInput{
		UserID: alice.UserID, CartID: "cart-1", CartRevision: 2, RestaurantID: "R001",
		Items:   []domain.CartItem{{DishID: "D0001", Quantity: 1, UnitPricePaise: 10000, LineTotalPaise: 10000}},
		Pricing: domain.ComputePricing(10000),
	})
	now = now.Add(PreviewTTL)
	if _, err := svc.Approve(context.Background(), alice, expPreview.ConfirmationID, ChannelApp, false); err == nil {
		t.Fatal("expected expired preview approve to fail")
	} else if de, _ := domain.AsDomainError(err); de.Code != domain.ErrConfirmationExpired {
		t.Fatalf("expected CONFIRMATION_EXPIRED, got %s", de.Code)
	}
}

func TestApprovalPreviewIDOnlyAndHighValue(t *testing.T) {
	svc := NewService(nil)
	user := auth.Principal{UserID: "u-hv", Kind: auth.PrincipalEval, ApprovalMode: auth.ApprovalModePreviewIDOnly}
	preview, _ := svc.CreatePreview(context.Background(), CreateInput{
		UserID: user.UserID, CartID: "cart-hv", CartRevision: 1, RestaurantID: "R001",
		Items:   []domain.CartItem{{DishID: "D0001", Quantity: 8, UnitPricePaise: 30000, LineTotalPaise: 240000}},
		Pricing: domain.ComputePricing(240000),
	})
	if !preview.HighValue {
		t.Fatal("expected HighValue=true")
	}
	if _, err := svc.Consume(context.Background(), user, preview.ConfirmationID, false, func(Record) (string, error) {
		return "ord-hv", nil
	}); err == nil {
		t.Fatal("expected HIGH_VALUE_ACK_REQUIRED without ack")
	} else if de, _ := domain.AsDomainError(err); de.Code != domain.ErrHighValueAckRequired {
		t.Fatalf("expected HIGH_VALUE_ACK_REQUIRED, got %s", de.Code)
	}
	res, err := svc.Consume(context.Background(), user, preview.ConfirmationID, true, func(Record) (string, error) {
		return "ord-hv", nil
	})
	if err != nil || res.OrderID != "ord-hv" || res.Replayed {
		t.Fatalf("expected high value ack consume to succeed, got %+v err=%v", res, err)
	}
}

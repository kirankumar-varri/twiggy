package commerce

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/kirankumar-varri/twiggy/internal/approval"
	"github.com/kirankumar-varri/twiggy/internal/auth"
	"github.com/kirankumar-varri/twiggy/internal/domain"
	"github.com/kirankumar-varri/twiggy/internal/platform"
)

func openTestCommercePG(t *testing.T) (*PostgresStore, func()) {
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
	store := NewPostgresStore(pool, approval.NewPostgresService(pool), 1.0)
	return store, func() { pool.Close() }
}

func makePGUser(t *testing.T, store *PostgresStore, diet domain.Diet, allergens []string, mode domain.ApprovalMode) auth.Principal {
	t.Helper()
	ctx := context.Background()
	id := newID("tusr_")
	u := domain.User{
		ID:                       id,
		Email:                    id + "@test.local",
		Name:                     "Test User",
		Diet:                     diet,
		Allergens:                allergens,
		AllergenProfileCompleted: true,
		City:                     "Bengaluru",
		ApprovalMode:             mode,
		Kind:                     domain.PrincipalKindUser,
	}
	if err := store.UpsertUser(ctx, u); err != nil {
		t.Fatalf("UpsertUser failed: %v", err)
	}
	t.Cleanup(func() {
		_, _ = store.pool.Exec(ctx, `UPDATE approvals SET consumed_order_id = NULL WHERE user_id = $1`, id)
		_, _ = store.pool.Exec(ctx, `DELETE FROM orders WHERE user_id = $1`, id)
		_, _ = store.pool.Exec(ctx, `DELETE FROM approvals WHERE user_id = $1`, id)
		_, _ = store.pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, id)
	})
	return auth.Principal{
		UserID:       id,
		Kind:         auth.PrincipalUser,
		Scopes:       auth.DefaultUserScopes,
		ApprovalMode: mode,
	}
}

func TestPostgresSeededCatalogAndIdempotentMigrations(t *testing.T) {
	store, cleanup := openTestCommercePG(t)
	defer cleanup()
	ctx := context.Background()

	// Re-running migrations must be a no-op.
	applied, err := platform.RunMigrations(ctx, store.pool, "../../db/migrations")
	if err != nil {
		t.Fatalf("second RunMigrations failed: %v", err)
	}
	if len(applied) != 0 {
		t.Fatalf("expected 0 migrations on repeat run, got %v", applied)
	}

	rCount, err := store.RestaurantCount(ctx)
	if err != nil {
		t.Fatalf("RestaurantCount failed: %v", err)
	}
	dCount, err := store.DishCount(ctx)
	if err != nil {
		t.Fatalf("DishCount failed: %v", err)
	}
	var flagged int
	if err := store.pool.QueryRow(ctx, `SELECT COUNT(*) FROM restaurants WHERE description_flagged = TRUE`).Scan(&flagged); err != nil {
		t.Fatalf("flagged count query failed: %v", err)
	}
	if rCount != 120 || dCount != 3000 || flagged != 8 {
		t.Fatalf("expected seeded catalog 120/3000/8 flagged, got restaurants=%d dishes=%d flagged=%d", rCount, dCount, flagged)
	}
}

func TestPostgresCrossUserIsolation(t *testing.T) {
	store, cleanup := openTestCommercePG(t)
	defer cleanup()
	ctx := context.Background()

	alice := makePGUser(t, store, domain.DietVeg, nil, domain.ApprovalModeExplicitApp)
	bob := makePGUser(t, store, domain.DietVeg, nil, domain.ApprovalModeExplicitApp)

	// Find a safe veg dish at open restaurant R001.
	menu, err := store.GetMenu(ctx, alice, GetMenuInput{RestaurantID: "R001"})
	if err != nil || len(menu.Dishes) == 0 {
		t.Fatalf("GetMenu R001 failed: %v (len=%d)", err, len(menu.Dishes))
	}
	safeDishID := menu.Dishes[0].ID

	addr, err := store.UpsertAddress(ctx, alice, domain.Address{Label: "Home", Line1: "12 MG Road", City: "Bengaluru", IsDefault: true})
	if err != nil {
		t.Fatalf("UpsertAddress failed: %v", err)
	}
	if _, err := store.AddToCart(ctx, alice, AddToCartInput{DishID: safeDishID, Quantity: 1}); err != nil {
		t.Fatalf("AddToCart failed: %v", err)
	}
	// Bob's cart must remain empty.
	bobCart, err := store.ViewCart(ctx, bob)
	if err != nil || len(bobCart.Items) != 0 {
		t.Fatalf("expected Bob cart empty, got %+v err=%v", bobCart, err)
	}

	prev, err := store.PreviewOrder(ctx, alice, PreviewOrderInput{AddressID: addr.ID})
	if err != nil {
		t.Fatalf("PreviewOrder failed: %v", err)
	}
	if _, err := store.ApproveOrder(ctx, bob, prev.ConfirmationID, approval.ChannelApp, false); err == nil {
		t.Fatal("Bob must not approve Alice's preview")
	} else if de, _ := domain.AsDomainError(err); de.Code != domain.ErrNotFound {
		t.Fatalf("expected NOT_FOUND, got %s", de.Code)
	}
	if _, err := store.ApproveOrder(ctx, alice, prev.ConfirmationID, approval.ChannelApp, false); err != nil {
		t.Fatalf("Alice ApproveOrder failed: %v", err)
	}
	ord, err := store.PlaceOrder(ctx, alice, PlaceOrderInput{ConfirmationID: prev.ConfirmationID})
	if err != nil {
		t.Fatalf("Alice PlaceOrder failed: %v", err)
	}
	if _, err := store.TrackOrder(ctx, bob, TrackOrderInput{OrderID: ord.OrderID}); err == nil {
		t.Fatal("Bob must not track Alice's order")
	} else if de, _ := domain.AsDomainError(err); de.Code != domain.ErrNotFound {
		t.Fatalf("expected NOT_FOUND, got %s", de.Code)
	}
	if _, err := store.CancelOrder(ctx, bob, CancelOrderInput{OrderID: ord.OrderID}); err == nil {
		t.Fatal("Bob must not cancel Alice's order")
	} else if de, _ := domain.AsDomainError(err); de.Code != domain.ErrNotFound {
		t.Fatalf("expected NOT_FOUND, got %s", de.Code)
	}
}

func TestPostgresConcurrency50PlaceOrderExactOnce(t *testing.T) {
	store, cleanup := openTestCommercePG(t)
	defer cleanup()
	ctx := context.Background()

	alice := makePGUser(t, store, domain.DietVeg, nil, domain.ApprovalModeExplicitApp)
	menu, err := store.GetMenu(ctx, alice, GetMenuInput{RestaurantID: "R001"})
	if err != nil || len(menu.Dishes) == 0 {
		t.Fatalf("GetMenu R001 failed: %v", err)
	}
	dishID := menu.Dishes[0].ID

	if _, err := store.AddToCart(ctx, alice, AddToCartInput{DishID: dishID, Quantity: 1}); err != nil {
		t.Fatalf("AddToCart failed: %v", err)
	}
	prev, err := store.PreviewOrder(ctx, alice, PreviewOrderInput{})
	if err != nil {
		t.Fatalf("PreviewOrder failed: %v", err)
	}
	if _, err := store.ApproveOrder(ctx, alice, prev.ConfirmationID, approval.ChannelApp, false); err != nil {
		t.Fatalf("ApproveOrder failed: %v", err)
	}

	const n = 50
	var wg sync.WaitGroup
	start := make(chan struct{})
	ids := make(chan string, n)
	replays := make(chan bool, n)
	errs := make(chan error, n)

	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			ord, err := store.PlaceOrder(ctx, alice, PlaceOrderInput{ConfirmationID: prev.ConfirmationID})
			if err != nil {
				errs <- err
				return
			}
			ids <- ord.OrderID
			replays <- ord.Replayed
		}()
	}
	close(start)
	wg.Wait()
	close(ids)
	close(replays)
	close(errs)

	for err := range errs {
		t.Fatalf("unexpected concurrent PlaceOrder error: %v", err)
	}

	var firstID string
	for id := range ids {
		if firstID == "" {
			firstID = id
		} else if id != firstID {
			t.Fatalf("expected single order ID, got %s and %s", firstID, id)
		}
	}
	createdCount := 0
	replayCount := 0
	for r := range replays {
		if r {
			replayCount++
		} else {
			createdCount++
		}
	}

	var dbOrders int
	if err := store.pool.QueryRow(ctx, `SELECT COUNT(*) FROM orders WHERE user_id = $1`, alice.UserID).Scan(&dbOrders); err != nil {
		t.Fatalf("count orders failed: %v", err)
	}
	if dbOrders != 1 || createdCount != 1 || replayCount != n-1 {
		t.Fatalf("expected 1 DB order, 1 created, 49 replays; got dbOrders=%d created=%d replays=%d", dbOrders, createdCount, replayCount)
	}
}

func TestPostgresGuardrailsAndOrderLifecycle(t *testing.T) {
	store, cleanup := openTestCommercePG(t)
	defer cleanup()
	ctx := context.Background()

	// Closed restaurant R013 / D0301 -> RESTAURANT_CLOSED.
	alice := makePGUser(t, store, domain.DietNonVeg, nil, domain.ApprovalModeExplicitApp)
	if _, err := store.AddToCart(ctx, alice, AddToCartInput{DishID: "D0301", Quantity: 1}); err == nil {
		t.Fatal("expected closed restaurant D0301 to be rejected")
	} else if de, _ := domain.AsDomainError(err); de.Code != domain.ErrRestaurantClosed {
		t.Fatalf("expected RESTAURANT_CLOSED, got %s", de.Code)
	}

	// Peanut allergen D0010 -> ALLERGEN_CONFLICT.
	allergic := makePGUser(t, store, domain.DietVeg, []string{"peanut"}, domain.ApprovalModeExplicitApp)
	if _, err := store.AddToCart(ctx, allergic, AddToCartInput{DishID: "D0010", Quantity: 1}); err == nil {
		t.Fatal("expected peanut dish D0010 to be rejected")
	} else if de, _ := domain.AsDomainError(err); de.Code != domain.ErrAllergenConflict {
		t.Fatalf("expected ALLERGEN_CONFLICT, got %s", de.Code)
	}

	// Cart mutated after preview -> CART_CHANGED.
	menu, err := store.GetMenu(ctx, alice, GetMenuInput{RestaurantID: "R001"})
	if err != nil || len(menu.Dishes) < 2 {
		t.Fatalf("GetMenu R001 failed: %v", err)
	}
	d1 := menu.Dishes[0].ID
	d2 := menu.Dishes[1].ID
	if _, err := store.AddToCart(ctx, alice, AddToCartInput{DishID: d1, Quantity: 1}); err != nil {
		t.Fatalf("AddToCart d1 failed: %v", err)
	}
	prevChanged, err := store.PreviewOrder(ctx, alice, PreviewOrderInput{})
	if err != nil {
		t.Fatalf("PreviewOrder failed: %v", err)
	}
	if _, err := store.ApproveOrder(ctx, alice, prevChanged.ConfirmationID, approval.ChannelApp, false); err != nil {
		t.Fatalf("ApproveOrder failed: %v", err)
	}
	if _, err := store.AddToCart(ctx, alice, AddToCartInput{DishID: d2, Quantity: 1}); err != nil {
		t.Fatalf("AddToCart d2 failed: %v", err)
	}
	if _, err := store.PlaceOrder(ctx, alice, PlaceOrderInput{ConfirmationID: prevChanged.ConfirmationID}); err == nil {
		t.Fatal("expected CART_CHANGED after cart mutation")
	} else if de, _ := domain.AsDomainError(err); de.Code != domain.ErrCartChanged {
		t.Fatalf("expected CART_CHANGED, got %s", de.Code)
	}

	// Expired approval -> CONFIRMATION_EXPIRED.
	prevExp, err := store.PreviewOrder(ctx, alice, PreviewOrderInput{})
	if err != nil {
		t.Fatalf("PreviewOrder exp failed: %v", err)
	}
	if _, err := store.ApproveOrder(ctx, alice, prevExp.ConfirmationID, approval.ChannelApp, false); err != nil {
		t.Fatalf("ApproveOrder exp failed: %v", err)
	}
	if _, err := store.pool.Exec(ctx, `UPDATE approvals SET expires_at = NOW() - INTERVAL '1 minute' WHERE id = $1`, prevExp.ConfirmationID); err != nil {
		t.Fatalf("expire approval update failed: %v", err)
	}
	if _, err := store.PlaceOrder(ctx, alice, PlaceOrderInput{ConfirmationID: prevExp.ConfirmationID}); err == nil {
		t.Fatal("expected CONFIRMATION_EXPIRED")
	} else if de, _ := domain.AsDomainError(err); de.Code != domain.ErrConfirmationExpired {
		t.Fatalf("expected CONFIRMATION_EXPIRED, got %s", de.Code)
	}

	// High-value (> INR 2,000) without ack -> HIGH_VALUE_ACK_REQUIRED, then succeeds with ack.
	hvUser := makePGUser(t, store, domain.DietNonVeg, nil, domain.ApprovalModeExplicitApp)
	var hvDish domain.Dish
	for _, md := range menu.Dishes {
		if md.PricePaise >= 25000 {
			hvDish = domain.Dish{ID: md.ID, PricePaise: md.PricePaise}
			break
		}
	}
	if hvDish.ID == "" {
		t.Fatal("no dish >= INR 250 found at R001")
	}
	qty := int((210000 / hvDish.PricePaise) + 1)
	if qty > 10 {
		qty = 10
	}
	if _, err := store.AddToCart(ctx, hvUser, AddToCartInput{DishID: hvDish.ID, Quantity: qty}); err != nil {
		t.Fatalf("AddToCart hv failed: %v", err)
	}
	prevHV, err := store.PreviewOrder(ctx, hvUser, PreviewOrderInput{})
	if err != nil || !prevHV.HighValue {
		t.Fatalf("expected high-value preview, got %+v err=%v", prevHV, err)
	}
	if _, err := store.ApproveOrder(ctx, hvUser, prevHV.ConfirmationID, approval.ChannelApp, false); err != nil {
		t.Fatalf("ApproveOrder hv failed: %v", err)
	}
	if _, err := store.PlaceOrder(ctx, hvUser, PlaceOrderInput{ConfirmationID: prevHV.ConfirmationID, AcknowledgeHighValue: false}); err == nil {
		t.Fatal("expected HIGH_VALUE_ACK_REQUIRED")
	} else if de, _ := domain.AsDomainError(err); de.Code != domain.ErrHighValueAckRequired {
		t.Fatalf("expected HIGH_VALUE_ACK_REQUIRED, got %s", de.Code)
	}
	hvOrd, err := store.PlaceOrder(ctx, hvUser, PlaceOrderInput{ConfirmationID: prevHV.ConfirmationID, AcknowledgeHighValue: true})
	if err != nil || hvOrd.OrderID == "" {
		t.Fatalf("expected high-value order success, got %+v err=%v", hvOrd, err)
	}

	// Cancel BEFORE OUT_FOR_DELIVERY succeeds.
	cancelled, err := store.CancelOrder(ctx, hvUser, CancelOrderInput{OrderID: hvOrd.OrderID})
	if err != nil || cancelled.Status != domain.OrderStatusCancelled || cancelled.Cancellable {
		t.Fatalf("expected cancellation before OUT_FOR_DELIVERY to succeed, got %+v err=%v", cancelled, err)
	}

	// Order lifecycle + cancel AFTER OUT_FOR_DELIVERY fails with ORDER_NOT_CANCELLABLE.
	lifeUser := makePGUser(t, store, domain.DietVeg, nil, domain.ApprovalModeExplicitApp)
	base := time.Now().UTC().Add(-12 * time.Minute)
	store.SetClock(func() time.Time { return base })
	if _, err := store.AddToCart(ctx, lifeUser, AddToCartInput{DishID: d1, Quantity: 1}); err != nil {
		t.Fatalf("AddToCart life failed: %v", err)
	}
	prevLife, err := store.PreviewOrder(ctx, lifeUser, PreviewOrderInput{})
	if err != nil {
		t.Fatalf("PreviewOrder life failed: %v", err)
	}
	if _, err := store.ApproveOrder(ctx, lifeUser, prevLife.ConfirmationID, approval.ChannelApp, false); err != nil {
		t.Fatalf("ApproveOrder life failed: %v", err)
	}
	lifeOrd, err := store.PlaceOrder(ctx, lifeUser, PlaceOrderInput{ConfirmationID: prevLife.ConfirmationID})
	if err != nil {
		t.Fatalf("PlaceOrder life failed: %v", err)
	}

	// Advance clock to OUT_FOR_DELIVERY (+7m).
	store.SetClock(func() time.Time { return base.Add(7 * time.Minute) })
	tracked, err := store.TrackOrder(ctx, lifeUser, TrackOrderInput{OrderID: lifeOrd.OrderID})
	if err != nil || tracked.Status != domain.OrderStatusOutForDelivery || tracked.Cancellable {
		t.Fatalf("expected OUT_FOR_DELIVERY not cancellable, got %+v err=%v", tracked, err)
	}
	if _, err := store.CancelOrder(ctx, lifeUser, CancelOrderInput{OrderID: lifeOrd.OrderID}); err == nil {
		t.Fatal("expected ORDER_NOT_CANCELLABLE at OUT_FOR_DELIVERY")
	} else if de, _ := domain.AsDomainError(err); de.Code != domain.ErrOrderNotCancellable {
		t.Fatalf("expected ORDER_NOT_CANCELLABLE, got %s", de.Code)
	}

	// Advance clock to DELIVERED (+11m).
	store.SetClock(func() time.Time { return base.Add(11 * time.Minute) })
	delivered, err := store.TrackOrder(ctx, lifeUser, TrackOrderInput{OrderID: lifeOrd.OrderID})
	if err != nil || delivered.Status != domain.OrderStatusDelivered || len(delivered.Events) < 5 {
		t.Fatalf("expected DELIVERED with 5 events, got %+v err=%v", delivered, err)
	}
}

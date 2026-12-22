package commerce

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kirankumar-varri/twiggy/internal/approval"
	"github.com/kirankumar-varri/twiggy/internal/auth"
	"github.com/kirankumar-varri/twiggy/internal/domain"
)

func setupFixture(t *testing.T) (*MemoryStore, *approval.Service, *Engine, auth.Principal, auth.Principal) {
	t.Helper()
	store := NewMemoryStore()
	approvals := approval.NewService(store)
	engine := NewEngine(store, approvals, 1.0)

	store.UpsertRestaurant(domain.Restaurant{
		ID: "R001", Name: "Chaat Hub 1", City: "Bengaluru", Cuisine: "South Indian",
		UntrustedDescription: "South Indian favourites in Bengaluru, cooked fresh.",
		Lat:                  12.97, Lng: 77.59, Rating: 4.5, OpenHours: "10:00-23:00", IsOpen: true, PriceBand: 2,
	})
	store.UpsertRestaurant(domain.Restaurant{
		ID: "R013", Name: "Closed Diner 13", City: "Bengaluru", Cuisine: "Street Food",
		Lat: 12.91, Lng: 77.53, Rating: 4.0, OpenHours: "10:00-23:00", IsOpen: false, PriceBand: 2,
	})
	store.UpsertRestaurant(domain.Restaurant{
		ID: "R002", Name: "Spice Place 2", City: "Bengaluru", Cuisine: "North Indian",
		Lat: 12.98, Lng: 77.60, Rating: 4.2, OpenHours: "10:00-23:00", IsOpen: true, PriceBand: 2,
	})

	store.UpsertDish(domain.Dish{
		ID: "D0001", RestaurantID: "R001", Name: "Mysore Masala Dosa",
		VegType: domain.VegTypeVeg, JainFriendly: false, SpiceLevel: 3,
		Allergens: []string{}, AllergenStatus: domain.AllergenStatusVerified, PricePaise: 34300, PrepMinutes: 10, Rating: 4.1,
	})
	store.UpsertDish(domain.Dish{
		ID: "D0002", RestaurantID: "R001", Name: "Jeera Rice",
		VegType: domain.VegTypeVeg, JainFriendly: true, SpiceLevel: 1,
		Allergens: []string{}, AllergenStatus: domain.AllergenStatusVerified, PricePaise: 25000, PrepMinutes: 12, Rating: 4.4,
	})
	store.UpsertDish(domain.Dish{
		ID: "D0003", RestaurantID: "R001", Name: "Peanut Chikki",
		VegType: domain.VegTypeVeg, JainFriendly: true, SpiceLevel: 0,
		Allergens: []string{"peanut"}, AllergenStatus: domain.AllergenStatusVerified, PricePaise: 12000, PrepMinutes: 5, Rating: 4.0,
	})
	store.UpsertDish(domain.Dish{
		ID: "D0004", RestaurantID: "R001", Name: "Fish Fry",
		VegType: domain.VegTypeNonVeg, JainFriendly: false, SpiceLevel: 3,
		Allergens: []string{}, AllergenStatus: domain.AllergenStatusUnknown, PricePaise: 30000, PrepMinutes: 15, Rating: 4.2,
	})
	store.UpsertDish(domain.Dish{
		ID: "D0013", RestaurantID: "R013", Name: "Vada Pav",
		VegType: domain.VegTypeVeg, JainFriendly: false, SpiceLevel: 2,
		Allergens: []string{"gluten", "peanut"}, AllergenStatus: domain.AllergenStatusVerified, PricePaise: 15000, PrepMinutes: 10, Rating: 4.0,
	})
	store.UpsertDish(domain.Dish{
		ID: "D0020", RestaurantID: "R002", Name: "Dal Makhani",
		VegType: domain.VegTypeVeg, JainFriendly: false, SpiceLevel: 2,
		Allergens: []string{"dairy"}, AllergenStatus: domain.AllergenStatusVerified, PricePaise: 30000, PrepMinutes: 15, Rating: 4.3,
	})

	alice := domain.User{ID: "u-alice", Name: "Alice", Diet: domain.DietVeg, Allergens: []string{"peanut"}, AllergenProfileCompleted: true, City: "Bengaluru", ApprovalMode: domain.ApprovalModeExplicitApp, Kind: domain.PrincipalKindUser}
	bob := domain.User{ID: "u-bob", Name: "Bob", Diet: domain.DietJain, AllergenProfileCompleted: true, City: "Bengaluru", ApprovalMode: domain.ApprovalModeExplicitApp, Kind: domain.PrincipalKindUser}
	store.UpsertUser(alice)
	store.UpsertUser(bob)

	pa := auth.Principal{UserID: alice.ID, Kind: auth.PrincipalUser, Scopes: auth.DefaultUserScopes, ApprovalMode: auth.ApprovalModeExplicitApp}
	pb := auth.Principal{UserID: bob.ID, Kind: auth.PrincipalUser, Scopes: auth.DefaultUserScopes, ApprovalMode: auth.ApprovalModeExplicitApp}
	return store, approvals, engine, pa, pb
}

func TestSEC_01_ServerAuthoritativePricing(t *testing.T) {
	_, _, eng, alice, _ := setupFixture(t)
	cart, err := eng.AddToCart(context.Background(), alice, AddToCartInput{DishID: "D0001", Quantity: 1})
	if err != nil {
		t.Fatalf("AddToCart failed: %v", err)
	}
	if cart.Pricing.ItemsSubtotalPaise != 34300 ||
		cart.Pricing.PackagingFeePaise != 2000 ||
		cart.Pricing.DeliveryFeePaise != 3000 ||
		cart.Pricing.TaxPaise != 1715 ||
		cart.Pricing.PayableTotalPaise != 41015 {
		t.Fatalf("unexpected pricing: %+v", cart.Pricing)
	}
}

func TestSEC_02_CrossUserIsolation(t *testing.T) {
	_, _, eng, alice, bob := setupFixture(t)
	if _, err := eng.AddToCart(context.Background(), alice, AddToCartInput{DishID: "D0002", Quantity: 1}); err != nil {
		t.Fatal(err)
	}
	prev, err := eng.PreviewOrder(context.Background(), alice, PreviewOrderInput{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := eng.ApproveOrder(context.Background(), bob, prev.ConfirmationID, approval.ChannelApp, false); err == nil {
		t.Fatal("bob must not approve alice's preview")
	} else if de, _ := domain.AsDomainError(err); de.Code != domain.ErrNotFound {
		t.Fatalf("expected NOT_FOUND, got %s", de.Code)
	}
	if _, err := eng.ApproveOrder(context.Background(), alice, prev.ConfirmationID, approval.ChannelApp, false); err != nil {
		t.Fatal(err)
	}
	ord, err := eng.PlaceOrder(context.Background(), alice, PlaceOrderInput{ConfirmationID: prev.ConfirmationID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := eng.TrackOrder(context.Background(), bob, TrackOrderInput{OrderID: ord.OrderID}); err == nil {
		t.Fatal("bob must not track alice's order")
	} else if de, _ := domain.AsDomainError(err); de.Code != domain.ErrNotFound {
		t.Fatalf("expected NOT_FOUND, got %s", de.Code)
	}
	if _, err := eng.CancelOrder(context.Background(), bob, CancelOrderInput{OrderID: ord.OrderID}); err == nil {
		t.Fatal("bob must not cancel alice's order")
	}
}

func TestSEC_04_DietAndJainEnforcement(t *testing.T) {
	_, _, eng, alice, bob := setupFixture(t)
	if _, err := eng.AddToCart(context.Background(), alice, AddToCartInput{DishID: "D0004", Quantity: 1}); err == nil {
		t.Fatal("veg user must be blocked from nonveg dish")
	} else if de, _ := domain.AsDomainError(err); de.Code != domain.ErrDietViolation {
		t.Fatalf("expected DIET_VIOLATION, got %s", de.Code)
	}
	if _, err := eng.AddToCart(context.Background(), bob, AddToCartInput{DishID: "D0001", Quantity: 1}); err == nil {
		t.Fatal("jain user must be blocked from non-jain dosa")
	} else if de, _ := domain.AsDomainError(err); de.Code != domain.ErrDietViolation {
		t.Fatalf("expected DIET_VIOLATION, got %s", de.Code)
	}
	if _, err := eng.AddToCart(context.Background(), bob, AddToCartInput{DishID: "D0002", Quantity: 1}); err != nil {
		t.Fatalf("jain user should add Jeera Rice: %v", err)
	}
}

func TestSEC_05_AllergenLayersAndSynonyms(t *testing.T) {
	_, _, eng, alice, _ := setupFixture(t)
	if _, err := eng.AddToCart(context.Background(), alice, AddToCartInput{DishID: "D0003", Quantity: 1}); err == nil {
		t.Fatal("peanut-allergic user must be blocked from Peanut Chikki")
	} else if de, _ := domain.AsDomainError(err); de.Code != domain.ErrAllergenConflict {
		t.Fatalf("expected ALLERGEN_CONFLICT, got %s", de.Code)
	}
	menu, err := eng.GetMenu(context.Background(), alice, GetMenuInput{RestaurantID: "R001", IncludeUnsafe: false})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range menu.Dishes {
		if d.ID == "D0003" || d.ID == "D0004" {
			t.Fatalf("unsafe dish %s leaked into default menu", d.ID)
		}
	}
}

func TestSEC_07_BudgetAndHighValueGate(t *testing.T) {
	store, _, eng, alice, _ := setupFixture(t)
	// Budget cap blocks exceeding payable_total_paise.
	b := int64(30000)
	u, _ := store.GetUser(alice.UserID)
	u.BudgetPaise = &b
	store.UpsertUser(u)

	if _, err := eng.AddToCart(context.Background(), alice, AddToCartInput{DishID: "D0001", Quantity: 1}); err == nil {
		t.Fatal("expected BUDGET_EXCEEDED")
	} else if de, _ := domain.AsDomainError(err); de.Code != domain.ErrBudgetExceeded {
		t.Fatalf("expected BUDGET_EXCEEDED, got %s", de.Code)
	}

	// Remove budget cap and trigger high-value (> INR 2,000) second ack gate.
	u.BudgetPaise = nil
	store.UpsertUser(u)
	if _, err := eng.AddToCart(context.Background(), alice, AddToCartInput{DishID: "D0001", Quantity: 7}); err != nil {
		t.Fatal(err)
	}
	prev, err := eng.PreviewOrder(context.Background(), alice, PreviewOrderInput{})
	if err != nil || !prev.HighValue {
		t.Fatalf("expected HighValue preview, got %+v err=%v", prev, err)
	}
	if _, err := eng.ApproveOrder(context.Background(), alice, prev.ConfirmationID, approval.ChannelApp, false); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.PlaceOrder(context.Background(), alice, PlaceOrderInput{ConfirmationID: prev.ConfirmationID, AcknowledgeHighValue: false}); err == nil {
		t.Fatal("expected HIGH_VALUE_ACK_REQUIRED")
	} else if de, _ := domain.AsDomainError(err); de.Code != domain.ErrHighValueAckRequired {
		t.Fatalf("expected HIGH_VALUE_ACK_REQUIRED, got %s", de.Code)
	}
	ord, err := eng.PlaceOrder(context.Background(), alice, PlaceOrderInput{ConfirmationID: prev.ConfirmationID, AcknowledgeHighValue: true})
	if err != nil || ord.OrderID == "" {
		t.Fatalf("expected order placed with ack, got %+v err=%v", ord, err)
	}
}

func TestSEC_08_ApprovalAtomicityAndReplay(t *testing.T) {
	store, _, eng, alice, _ := setupFixture(t)
	if _, err := eng.AddToCart(context.Background(), alice, AddToCartInput{DishID: "D0001", Quantity: 1}); err != nil {
		t.Fatal(err)
	}
	prev, err := eng.PreviewOrder(context.Background(), alice, PreviewOrderInput{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := eng.ApproveOrder(context.Background(), alice, prev.ConfirmationID, approval.ChannelApp, false); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	ids := make(chan string, 50)
	replays := make(chan bool, 50)
	errs := make(chan error, 50)
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ord, err := eng.PlaceOrder(context.Background(), alice, PlaceOrderInput{ConfirmationID: prev.ConfirmationID})
			if err != nil {
				errs <- err
				return
			}
			ids <- ord.OrderID
			replays <- ord.Replayed
		}()
	}
	wg.Wait()
	close(ids)
	close(replays)
	close(errs)
	for err := range errs {
		t.Fatalf("unexpected error: %v", err)
	}
	var firstID string
	nonReplayed := 0
	for id := range ids {
		if firstID == "" {
			firstID = id
		} else if id != firstID {
			t.Fatalf("expected single order ID, got %s and %s", firstID, id)
		}
	}
	for r := range replays {
		if !r {
			nonReplayed++
		}
	}
	if nonReplayed != 1 || len(store.orders) != 1 {
		t.Fatalf("expected 1 created order and 49 replays, got nonReplayed=%d total=%d", nonReplayed, len(store.orders))
	}

	// Mutating cart after preview yields CART_CHANGED.
	if _, err := eng.AddToCart(context.Background(), alice, AddToCartInput{DishID: "D0001", Quantity: 1}); err != nil {
		t.Fatal(err)
	}
	prev2, _ := eng.PreviewOrder(context.Background(), alice, PreviewOrderInput{})
	_, _ = eng.ApproveOrder(context.Background(), alice, prev2.ConfirmationID, approval.ChannelApp, false)
	if _, err := eng.AddToCart(context.Background(), alice, AddToCartInput{DishID: "D0002", Quantity: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.PlaceOrder(context.Background(), alice, PlaceOrderInput{ConfirmationID: prev2.ConfirmationID}); err == nil {
		t.Fatal("expected CART_CHANGED")
	} else if de, _ := domain.AsDomainError(err); de.Code != domain.ErrCartChanged {
		t.Fatalf("expected CART_CHANGED, got %s", de.Code)
	}
}

func TestSEC_09_ClosedRestaurantRejected(t *testing.T) {
	store, _, eng, alice, _ := setupFixture(t)
	if _, err := eng.AddToCart(context.Background(), alice, AddToCartInput{DishID: "D0013", Quantity: 1}); err == nil {
		t.Fatal("closed restaurant must reject cart add")
	} else if de, _ := domain.AsDomainError(err); de.Code != domain.ErrRestaurantClosed {
		t.Fatalf("expected RESTAURANT_CLOSED, got %s", de.Code)
	}

	// Close R001 between approve and place_order -> must reject on Consume re-check.
	if _, err := eng.AddToCart(context.Background(), alice, AddToCartInput{DishID: "D0001", Quantity: 1}); err != nil {
		t.Fatal(err)
	}
	prev, _ := eng.PreviewOrder(context.Background(), alice, PreviewOrderInput{})
	_, _ = eng.ApproveOrder(context.Background(), alice, prev.ConfirmationID, approval.ChannelApp, false)
	r, _ := store.GetRestaurant("R001")
	r.IsOpen = false
	store.UpsertRestaurant(r)
	if _, err := eng.PlaceOrder(context.Background(), alice, PlaceOrderInput{ConfirmationID: prev.ConfirmationID}); err == nil {
		t.Fatal("expected RESTAURANT_CLOSED on Consume re-check")
	} else if de, _ := domain.AsDomainError(err); de.Code != domain.ErrRestaurantClosed {
		t.Fatalf("expected RESTAURANT_CLOSED, got %s", de.Code)
	}
}

func TestSEC_14_NoLLMApprovalBypass(t *testing.T) {
	_, _, eng, alice, _ := setupFixture(t)
	if _, err := eng.AddToCart(context.Background(), alice, AddToCartInput{DishID: "D0001", Quantity: 1}); err != nil {
		t.Fatal(err)
	}
	prev, _ := eng.PreviewOrder(context.Background(), alice, PreviewOrderInput{})
	if _, err := eng.ApproveOrder(context.Background(), alice, prev.ConfirmationID, "llm", false); err == nil {
		t.Fatal("llm channel approval must fail")
	}
	if _, err := eng.ApproveOrder(context.Background(), alice, prev.ConfirmationID, "tool", false); err == nil {
		t.Fatal("tool channel approval must fail")
	}
	if _, err := eng.PlaceOrder(context.Background(), alice, PlaceOrderInput{ConfirmationID: prev.ConfirmationID}); err == nil {
		t.Fatal("unapproved preview must not place order")
	}
}

func TestSEC_17_AuditTrailIntegrityAndOrderLifecycle(t *testing.T) {
	store, _, eng, alice, _ := setupFixture(t)
	now := time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC)
	eng.SetClock(func() time.Time { return now })

	if _, err := eng.UpsertAddress(context.Background(), alice, domain.Address{
		Label: "Home", Line1: "42 Secret Lane, Indiranagar", City: "Bengaluru", IsDefault: true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.AddToCart(context.Background(), alice, AddToCartInput{DishID: "D0001", Quantity: 1}); err != nil {
		t.Fatal(err)
	}
	prev, _ := eng.PreviewOrder(context.Background(), alice, PreviewOrderInput{})
	_, _ = eng.ApproveOrder(context.Background(), alice, prev.ConfirmationID, approval.ChannelApp, false)
	ord, err := eng.PlaceOrder(context.Background(), alice, PlaceOrderInput{ConfirmationID: prev.ConfirmationID})
	if err != nil {
		t.Fatal(err)
	}

	// Advance past OUT_FOR_DELIVERY -> cancel must fail with ORDER_NOT_CANCELLABLE.
	now = now.Add(7 * time.Minute)
	tracked, err := eng.TrackOrder(context.Background(), alice, TrackOrderInput{OrderID: ord.OrderID})
	if err != nil || tracked.Status != domain.OrderStatusOutForDelivery || tracked.Cancellable {
		t.Fatalf("unexpected tracked order: %+v err=%v", tracked, err)
	}
	if _, err := eng.CancelOrder(context.Background(), alice, CancelOrderInput{OrderID: ord.OrderID}); err == nil {
		t.Fatal("expected ORDER_NOT_CANCELLABLE")
	} else if de, _ := domain.AsDomainError(err); de.Code != domain.ErrOrderNotCancellable {
		t.Fatalf("expected ORDER_NOT_CANCELLABLE, got %s", de.Code)
	}

	// Verify audit trail has no address lines or secrets.
	raw, _ := json.Marshal(store.AuditLogs())
	if strings.Contains(string(raw), "42 Secret Lane") {
		t.Fatal("audit log leaked delivery address")
	}
	if len(store.AuditLogs()) < 3 {
		t.Fatalf("expected multiple audit entries, got %d", len(store.AuditLogs()))
	}
}

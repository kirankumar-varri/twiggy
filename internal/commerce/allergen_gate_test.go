package commerce

import (
	"context"
	"strings"
	"testing"

	"github.com/kirankumar-varri/twiggy/internal/auth"
	"github.com/kirankumar-varri/twiggy/internal/domain"
	"github.com/kirankumar-varri/twiggy/internal/policy"
)

func TestUnsetAllergenProfileCanBrowseCannotOrder(t *testing.T) {
	ctx := context.Background()
	store, _, eng, _, _ := setupFixture(t)

	newUser := domain.User{
		ID:                       "u-incomplete",
		Email:                    "incomplete@example.com",
		Name:                     "New User",
		Diet:                     domain.DietVeg,
		Allergens:                []string{},
		AllergenProfileCompleted: false,
		City:                     "Bengaluru",
		ApprovalMode:             domain.ApprovalModePreviewIDOnly,
		Kind:                     domain.PrincipalKindUser,
	}
	store.UpsertUser(newUser)
	p := auth.Principal{
		UserID:       newUser.ID,
		Kind:         auth.PrincipalUser,
		Scopes:       auth.DefaultUserScopes,
		ApprovalMode: auth.ApprovalModePreviewIDOnly,
	}

	// Can browse restaurants.
	searchRes, err := eng.SearchRestaurants(ctx, p, SearchRestaurantsInput{City: "Bengaluru"})
	if err != nil {
		t.Fatalf("SearchRestaurants should succeed for incomplete profile: %v", err)
	}
	if searchRes.TotalReturned == 0 {
		t.Fatal("expected restaurants to be returned while browsing with incomplete allergen profile")
	}

	// Can browse menu; diet-compliant dishes are returned marked unsafe with the explicit reason.
	menuRes, err := eng.GetMenu(ctx, p, GetMenuInput{RestaurantID: "R001"})
	if err != nil {
		t.Fatalf("GetMenu should succeed for incomplete profile: %v", err)
	}
	if len(menuRes.Dishes) == 0 {
		t.Fatal("expected veg dishes to remain visible while browsing with incomplete allergen profile")
	}
	for _, d := range menuRes.Dishes {
		if d.Safe {
			t.Fatalf("dish %s must be marked unsafe when allergen profile is incomplete", d.ID)
		}
		if d.VegType != domain.VegTypeVeg {
			t.Fatalf("non-veg dish %s should stay hidden when include_unsafe=false", d.ID)
		}
		if !strings.Contains(strings.Join(d.UnsafeReasons, " "), policy.AllergenProfileIncompleteReason) {
			t.Fatalf("dish %s missing incomplete allergen profile reason: %v", d.ID, d.UnsafeReasons)
		}
	}

	// add_to_cart hard-blocks with ALLERGEN_UNVERIFIED.
	if _, err := eng.AddToCart(ctx, p, AddToCartInput{DishID: "D0001", Quantity: 1}); err == nil {
		t.Fatal("expected AddToCart to block incomplete allergen profile")
	} else if de, ok := domain.AsDomainError(err); !ok || de.Code != domain.ErrAllergenUnverified {
		t.Fatalf("expected ALLERGEN_UNVERIFIED from AddToCart, got %v", err)
	}

	// Simulate an item already in cart before allergen_profile_completed became false -> preview_order & place_order block.
	completed := newUser
	completed.AllergenProfileCompleted = true
	store.UpsertUser(completed)
	if _, err := eng.AddToCart(ctx, p, AddToCartInput{DishID: "D0002", Quantity: 1}); err != nil {
		t.Fatalf("seed cart failed: %v", err)
	}
	prev, err := eng.PreviewOrder(ctx, p, PreviewOrderInput{})
	if err != nil {
		t.Fatalf("seed preview failed: %v", err)
	}
	store.UpsertUser(newUser)

	if _, err := eng.PreviewOrder(ctx, p, PreviewOrderInput{}); err == nil {
		t.Fatal("expected PreviewOrder to block incomplete allergen profile")
	} else if de, ok := domain.AsDomainError(err); !ok || de.Code != domain.ErrAllergenUnverified {
		t.Fatalf("expected ALLERGEN_UNVERIFIED from PreviewOrder, got %v", err)
	}
	if _, err := eng.PlaceOrder(ctx, p, PlaceOrderInput{ConfirmationID: prev.ConfirmationID}); err == nil {
		t.Fatal("expected PlaceOrder to block incomplete allergen profile")
	} else if de, ok := domain.AsDomainError(err); !ok || de.Code != domain.ErrAllergenUnverified {
		t.Fatalf("expected ALLERGEN_UNVERIFIED from PlaceOrder, got %v", err)
	}
}

func TestEmptyAllergensSaveMarksProfileCompleted(t *testing.T) {
	ctx := context.Background()
	store, _, eng, _, _ := setupFixture(t)

	newUser := domain.User{
		ID:                       "u-no-allergies",
		Email:                    "noallergies@example.com",
		Name:                     "No Allergies",
		Diet:                     domain.DietVeg,
		Allergens:                []string{},
		AllergenProfileCompleted: false,
		City:                     "Bengaluru",
		ApprovalMode:             domain.ApprovalModePreviewIDOnly,
		Kind:                     domain.PrincipalKindUser,
	}
	store.UpsertUser(newUser)
	p := auth.Principal{
		UserID:       newUser.ID,
		Kind:         auth.PrincipalUser,
		Scopes:       auth.DefaultUserScopes,
		ApprovalMode: auth.ApprovalModePreviewIDOnly,
	}

	// Updating unrelated field (omitted Allergens == nil) must NOT mark profile completed.
	city := "Mumbai"
	u, err := eng.UpdateProfile(ctx, p, UpdateProfileInput{City: &city})
	if err != nil {
		t.Fatalf("UpdateProfile city failed: %v", err)
	}
	if u.AllergenProfileCompleted {
		t.Fatal("omitting allergens must NOT mark AllergenProfileCompleted=true")
	}

	// Explicitly saving empty slice []string{} ("No known allergies") marks profile completed.
	empty := []string{}
	u, err = eng.UpdateProfile(ctx, p, UpdateProfileInput{Allergens: &empty})
	if err != nil {
		t.Fatalf("UpdateProfile empty allergens failed: %v", err)
	}
	if !u.AllergenProfileCompleted || len(u.Allergens) != 0 {
		t.Fatalf("expected completed=true and empty allergens, got %+v", u)
	}

	// Now ordering allowed veg dish succeeds.
	if _, err := eng.AddToCart(ctx, p, AddToCartInput{DishID: "D0001", Quantity: 1}); err != nil {
		t.Fatalf("expected AddToCart to succeed after saving empty allergens: %v", err)
	}
	prev, err := eng.PreviewOrder(ctx, p, PreviewOrderInput{})
	if err != nil {
		t.Fatalf("expected PreviewOrder to succeed: %v", err)
	}
	if _, err := eng.PlaceOrder(ctx, p, PlaceOrderInput{ConfirmationID: prev.ConfirmationID}); err != nil {
		t.Fatalf("expected PlaceOrder to succeed: %v", err)
	}
}

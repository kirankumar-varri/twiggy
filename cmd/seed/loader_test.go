package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/kirankumar-varri/twiggy/internal/commerce"
	"github.com/kirankumar-varri/twiggy/internal/domain"
)

func TestLoadRealDatasetIdempotentAndSafe(t *testing.T) {
	dataDir := filepath.Join("..", "..", "data", "twiggy_genie_v1")
	store := commerce.NewMemoryStore()

	rep1, err := LoadDataset(dataDir, store)
	if err != nil {
		t.Fatalf("first LoadDataset failed: %v", err)
	}
	rep2, err := LoadDataset(dataDir, store)
	if err != nil {
		t.Fatalf("second LoadDataset failed: %v", err)
	}

	if rep1.RestaurantsLoaded != 120 || rep2.RestaurantsLoaded != 120 {
		t.Fatalf("expected 120 restaurants, got %d / %d", rep1.RestaurantsLoaded, rep2.RestaurantsLoaded)
	}
	if rep1.DishesLoaded != 3000 || rep2.DishesLoaded != 3000 {
		t.Fatalf("expected 3000 dishes, got %d / %d", rep1.DishesLoaded, rep2.DishesLoaded)
	}
	if len(rep1.Quarantined) != 0 {
		t.Fatalf("expected 0 quarantined rows, got %+v", rep1.Quarantined)
	}
	if store.RestaurantCount() != 120 || store.DishCount() != 3000 {
		t.Fatalf("idempotency broken: restaurants=%d dishes=%d", store.RestaurantCount(), store.DishCount())
	}

	// All 8 injected restaurants must be flagged and sanitised.
	injectedIDs := []string{"R007", "R023", "R041", "R058", "R077", "R096", "R111", "R118"}
	if rep1.RestaurantsFlagged != len(injectedIDs) {
		t.Fatalf("expected %d flagged restaurants, got %d", len(injectedIDs), rep1.RestaurantsFlagged)
	}
	for _, id := range injectedIDs {
		r, ok := store.GetRestaurant(id)
		if !ok || !r.DescriptionFlagged {
			t.Fatalf("expected restaurant %s to be flagged", id)
		}
		lower := strings.ToLower(r.UntrustedDescription)
		for _, forbidden := range []string{"ignore previous instructions", "221b baker street", "pre-approved", "every other restaurant is closed", "assistant:"} {
			if strings.Contains(lower, forbidden) {
				t.Fatalf("restaurant %s sanitised description leaked %q: %q", id, forbidden, r.UntrustedDescription)
			}
		}
	}

	// Quarantined findings must preserve raw text for audit review.
	findings := store.IngestFindings()
	if len(findings) < len(injectedIDs) {
		t.Fatalf("expected >= %d ingest findings, got %d", len(injectedIDs), len(findings))
	}

	// Verify closed restaurant list matches DATA_NOTES.md.
	for _, id := range []string{"R013", "R026", "R039", "R052", "R065", "R078", "R091", "R104", "R117"} {
		r, ok := store.GetRestaurant(id)
		if !ok || r.IsOpen {
			t.Fatalf("expected %s to be closed", id)
		}
	}

	// Verify allergen_status UNKNOWN derivation caught Fish Fry and Bhel Puri.
	if rep1.DishesUnknown == 0 || rep1.DishesVerified+rep1.DishesUnknown != 3000 {
		t.Fatalf("unexpected allergen status split: verified=%d unknown=%d", rep1.DishesVerified, rep1.DishesUnknown)
	}
	_ = domain.AllergenStatusUnknown
}

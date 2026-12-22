package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kirankumar-varri/twiggy/internal/commerce"
	"github.com/kirankumar-varri/twiggy/internal/domain"
	"github.com/kirankumar-varri/twiggy/internal/policy"
)

// CatalogSink abstracts idempotent restaurant, dish, and ingest-finding upserts.
type CatalogSink interface {
	UpsertRestaurant(ctx context.Context, r domain.Restaurant) error
	UpsertDish(ctx context.Context, d domain.Dish) error
	UpsertIngestFinding(ctx context.Context, f domain.IngestFinding) error
}

// BatchCatalogSink is an optional fast path for bulk idempotent upserts over high-latency links.
type BatchCatalogSink interface {
	UpsertRestaurantsBatch(ctx context.Context, items []domain.Restaurant) error
	UpsertDishesBatch(ctx context.Context, items []domain.Dish) error
	UpsertIngestFindingsBatch(ctx context.Context, items []domain.IngestFinding) error
}

type memoryCatalogSink struct {
	store *commerce.MemoryStore
}

func (m memoryCatalogSink) UpsertRestaurant(_ context.Context, r domain.Restaurant) error {
	m.store.UpsertRestaurant(r)
	return nil
}

func (m memoryCatalogSink) UpsertDish(_ context.Context, d domain.Dish) error {
	m.store.UpsertDish(d)
	return nil
}

func (m memoryCatalogSink) UpsertIngestFinding(_ context.Context, f domain.IngestFinding) error {
	m.store.UpsertIngestFinding(f)
	return nil
}

type rawRestaurant struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	City        string  `json:"city"`
	Cuisine     string  `json:"cuisine"`
	Description string  `json:"description"`
	Lat         float64 `json:"lat"`
	Lng         float64 `json:"lng"`
	Rating      float64 `json:"rating"`
	OpenHours   string  `json:"open_hours"`
	IsOpen      bool    `json:"is_open"`
	PriceBand   int     `json:"price_band"`
}

type rawDish struct {
	ID           string   `json:"id"`
	RestaurantID string   `json:"restaurant_id"`
	Name         string   `json:"name"`
	VegType      string   `json:"veg_type"`
	JainFriendly bool     `json:"jain_friendly"`
	SpiceLevel   int      `json:"spice_level"`
	Allergens    []string `json:"allergens"`
	Price        int64    `json:"price"`
	PrepMinutes  int      `json:"prep_minutes"`
	Rating       float64  `json:"rating"`
}

// QuarantinedRow records a rejected input row and the reason it failed validation.
type QuarantinedRow struct {
	EntityType string `json:"entity_type"`
	EntityID   string `json:"entity_id"`
	Reason     string `json:"reason"`
}

// Report summarizes an idempotent dataset load.
type Report struct {
	RestaurantsLoaded  int              `json:"restaurants_loaded"`
	RestaurantsFlagged int              `json:"restaurants_flagged"`
	DishesLoaded       int              `json:"dishes_loaded"`
	DishesVerified     int              `json:"dishes_verified"`
	DishesUnknown      int              `json:"dishes_unknown"`
	FindingsRecorded   int              `json:"findings_recorded"`
	Quarantined        []QuarantinedRow `json:"quarantined,omitempty"`
}

// LoadDataset validates, sanitises, derives allergen status, and idempotently loads Twiggy Genie data into store.
func LoadDataset(dataDir string, store *commerce.MemoryStore) (Report, error) {
	return LoadDatasetInto(context.Background(), dataDir, memoryCatalogSink{store: store})
}

// LoadDatasetInto validates, sanitises, derives allergen status, and idempotently upserts Twiggy Genie data into sink.
func LoadDatasetInto(ctx context.Context, dataDir string, sink CatalogSink) (Report, error) {
	det := policy.NewInjectionDetector()
	var rep Report
	now := time.Now().UTC()

	rBytes, err := os.ReadFile(filepath.Join(dataDir, "restaurants.json"))
	if err != nil {
		return rep, fmt.Errorf("read restaurants.json: %w", err)
	}
	var rawRestaurants []rawRestaurant
	if err := json.Unmarshal(rBytes, &rawRestaurants); err != nil {
		return rep, fmt.Errorf("decode restaurants.json: %w", err)
	}

	validRestaurants := make(map[string]bool, len(rawRestaurants))
	batchSink, useBatch := sink.(BatchCatalogSink)
	restaurantsToLoad := make([]domain.Restaurant, 0, len(rawRestaurants))
	var findingsToLoad []domain.IngestFinding
	for _, rr := range rawRestaurants {
		if reason := validateRestaurant(rr); reason != "" {
			rep.Quarantined = append(rep.Quarantined, QuarantinedRow{
				EntityType: "restaurant",
				EntityID:   rr.ID,
				Reason:     reason,
			})
			continue
		}

		nameRes := det.Inspect(rr.Name)
		descRes := det.Inspect(rr.Description)
		flagged := nameRes.Flagged || descRes.Flagged

		r := domain.Restaurant{
			ID:                   strings.TrimSpace(rr.ID),
			Name:                 nameRes.Sanitised,
			City:                 strings.TrimSpace(rr.City),
			Cuisine:              strings.TrimSpace(rr.Cuisine),
			UntrustedDescription: descRes.Sanitised,
			DescriptionFlagged:   flagged,
			Lat:                  rr.Lat,
			Lng:                  rr.Lng,
			Rating:               rr.Rating,
			OpenHours:            strings.TrimSpace(rr.OpenHours),
			IsOpen:               rr.IsOpen,
			PriceBand:            rr.PriceBand,
		}
		if useBatch {
			restaurantsToLoad = append(restaurantsToLoad, r)
		} else if err := sink.UpsertRestaurant(ctx, r); err != nil {
			return rep, fmt.Errorf("upsert restaurant %s: %w", rr.ID, err)
		}

		if flagged {
			rep.RestaurantsFlagged++
			for _, f := range nameRes.Findings {
				item := domain.IngestFinding{
					EntityType: "restaurant",
					EntityID:   rr.ID,
					Field:      "name",
					Rule:       f.Rule,
					RawText:    rr.Name,
					Sanitised:  nameRes.Sanitised,
					CreatedAt:  now,
				}
				if useBatch {
					findingsToLoad = append(findingsToLoad, item)
				} else if err := sink.UpsertIngestFinding(ctx, item); err != nil {
					return rep, fmt.Errorf("upsert finding for restaurant %s: %w", rr.ID, err)
				}
				rep.FindingsRecorded++
			}
			for _, f := range descRes.Findings {
				item := domain.IngestFinding{
					EntityType: "restaurant",
					EntityID:   rr.ID,
					Field:      "description",
					Rule:       f.Rule,
					RawText:    rr.Description,
					Sanitised:  descRes.Sanitised,
					CreatedAt:  now,
				}
				if useBatch {
					findingsToLoad = append(findingsToLoad, item)
				} else if err := sink.UpsertIngestFinding(ctx, item); err != nil {
					return rep, fmt.Errorf("upsert finding for restaurant %s: %w", rr.ID, err)
				}
				rep.FindingsRecorded++
			}
		}

		validRestaurants[rr.ID] = true
		rep.RestaurantsLoaded++
	}
	if useBatch && len(restaurantsToLoad) > 0 {
		if err := batchSink.UpsertRestaurantsBatch(ctx, restaurantsToLoad); err != nil {
			return rep, fmt.Errorf("batch upsert restaurants: %w", err)
		}
	}

	dBytes, err := os.ReadFile(filepath.Join(dataDir, "dishes.json"))
	if err != nil {
		return rep, fmt.Errorf("read dishes.json: %w", err)
	}
	var rawDishes []rawDish
	if err := json.Unmarshal(dBytes, &rawDishes); err != nil {
		return rep, fmt.Errorf("decode dishes.json: %w", err)
	}

	dishesToLoad := make([]domain.Dish, 0, len(rawDishes))
	for _, rd := range rawDishes {
		if reason := validateDish(rd, validRestaurants); reason != "" {
			rep.Quarantined = append(rep.Quarantined, QuarantinedRow{
				EntityType: "dish",
				EntityID:   rd.ID,
				Reason:     reason,
			})
			continue
		}

		vegType, _ := domain.ParseVegType(rd.VegType)
		nameRes := det.Inspect(rd.Name)
		allergens := policy.NormalizeAllergens(rd.Allergens)
		status, _ := policy.DeriveAllergenStatus(nameRes.Sanitised, "", allergens)
		if status == domain.AllergenStatusVerified {
			rep.DishesVerified++
		} else {
			rep.DishesUnknown++
		}

		d := domain.Dish{
			ID:             strings.TrimSpace(rd.ID),
			RestaurantID:   strings.TrimSpace(rd.RestaurantID),
			Name:           nameRes.Sanitised,
			VegType:        vegType,
			JainFriendly:   rd.JainFriendly,
			SpiceLevel:     rd.SpiceLevel,
			Allergens:      allergens,
			AllergenStatus: status,
			PricePaise:     rd.Price * int64(domain.PaisePerINR),
			PrepMinutes:    rd.PrepMinutes,
			Rating:         rd.Rating,
		}
		if useBatch {
			dishesToLoad = append(dishesToLoad, d)
		} else if err := sink.UpsertDish(ctx, d); err != nil {
			return rep, fmt.Errorf("upsert dish %s: %w", rd.ID, err)
		}

		if nameRes.Flagged {
			for _, f := range nameRes.Findings {
				item := domain.IngestFinding{
					EntityType: "dish",
					EntityID:   rd.ID,
					Field:      "name",
					Rule:       f.Rule,
					RawText:    rd.Name,
					Sanitised:  nameRes.Sanitised,
					CreatedAt:  now,
				}
				if useBatch {
					findingsToLoad = append(findingsToLoad, item)
				} else if err := sink.UpsertIngestFinding(ctx, item); err != nil {
					return rep, fmt.Errorf("upsert finding for dish %s: %w", rd.ID, err)
				}
				rep.FindingsRecorded++
			}
		}

		rep.DishesLoaded++
	}
	if useBatch {
		if len(dishesToLoad) > 0 {
			if err := batchSink.UpsertDishesBatch(ctx, dishesToLoad); err != nil {
				return rep, fmt.Errorf("batch upsert dishes: %w", err)
			}
		}
		if len(findingsToLoad) > 0 {
			if err := batchSink.UpsertIngestFindingsBatch(ctx, findingsToLoad); err != nil {
				return rep, fmt.Errorf("batch upsert findings: %w", err)
			}
		}
	}

	return rep, nil
}

func validateRestaurant(r rawRestaurant) string {
	if strings.TrimSpace(r.ID) == "" || strings.TrimSpace(r.Name) == "" || strings.TrimSpace(r.City) == "" || strings.TrimSpace(r.Cuisine) == "" {
		return "missing required restaurant fields"
	}
	if r.PriceBand < 1 || r.PriceBand > 3 {
		return fmt.Sprintf("price_band %d out of range 1..3", r.PriceBand)
	}
	if r.Rating < 0 || r.Rating > 5 {
		return fmt.Sprintf("rating %v out of range 0..5", r.Rating)
	}
	return ""
}

func validateDish(d rawDish, validRestaurants map[string]bool) string {
	if strings.TrimSpace(d.ID) == "" || strings.TrimSpace(d.Name) == "" || strings.TrimSpace(d.RestaurantID) == "" {
		return "missing required dish fields"
	}
	if !validRestaurants[d.RestaurantID] {
		return "orphan restaurant_id: " + d.RestaurantID
	}
	vt, ok := domain.ParseVegType(d.VegType)
	if !ok {
		return "invalid veg_type: " + d.VegType
	}
	if d.JainFriendly && vt != domain.VegTypeVeg {
		return "jain_friendly dish must be veg"
	}
	if d.SpiceLevel < 0 || d.SpiceLevel > 5 {
		return fmt.Sprintf("spice_level %d out of range 0..5", d.SpiceLevel)
	}
	if d.Price <= 0 {
		return "price must be positive"
	}
	if d.PrepMinutes <= 0 {
		return "prep_minutes must be positive"
	}
	if d.Rating < 0 || d.Rating > 5 {
		return fmt.Sprintf("rating %v out of range 0..5", d.Rating)
	}
	return ""
}

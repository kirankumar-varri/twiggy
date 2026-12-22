package main

import (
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

func loadDatasetIfPresent(dataDir string, store *commerce.MemoryStore) (bool, int, int, error) {
	rPath := filepath.Join(dataDir, "restaurants.json")
	dPath := filepath.Join(dataDir, "dishes.json")
	rBytes, err := os.ReadFile(rPath)
	if err != nil {
		if os.IsNotExist(err) {
			return false, 0, 0, nil
		}
		return false, 0, 0, err
	}
	dBytes, err := os.ReadFile(dPath)
	if err != nil {
		return false, 0, 0, err
	}

	var rawR []struct {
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
	if err := json.Unmarshal(rBytes, &rawR); err != nil {
		return false, 0, 0, fmt.Errorf("decode restaurants: %w", err)
	}

	var rawD []struct {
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
	if err := json.Unmarshal(dBytes, &rawD); err != nil {
		return false, 0, 0, fmt.Errorf("decode dishes: %w", err)
	}

	det := policy.NewInjectionDetector()
	now := time.Now().UTC()
	for _, rr := range rawR {
		nameRes := det.Inspect(rr.Name)
		descRes := det.Inspect(rr.Description)
		flagged := nameRes.Flagged || descRes.Flagged
		if descRes.Flagged {
			for _, f := range descRes.Findings {
				store.UpsertIngestFinding(domain.IngestFinding{
					EntityType: "restaurant",
					EntityID:   rr.ID,
					Field:      "description",
					Rule:       f.Rule,
					RawText:    rr.Description,
					Sanitised:  descRes.Sanitised,
					CreatedAt:  now,
				})
			}
		}
		store.UpsertRestaurant(domain.Restaurant{
			ID:                   strings.TrimSpace(rr.ID),
			Name:                 nameRes.Sanitised,
			City:                 strings.TrimSpace(rr.City),
			Cuisine:              strings.TrimSpace(rr.Cuisine),
			UntrustedDescription: descRes.Sanitised,
			DescriptionFlagged:   flagged,
			Lat:                  rr.Lat,
			Lng:                  rr.Lng,
			Rating:               rr.Rating,
			OpenHours:            rr.OpenHours,
			IsOpen:               rr.IsOpen,
			PriceBand:            rr.PriceBand,
		})
	}

	for _, rd := range rawD {
		nameRes := det.Inspect(rd.Name)
		vt, ok := domain.ParseVegType(rd.VegType)
		if !ok {
			continue
		}
		status, _ := policy.DeriveAllergenStatus(nameRes.Sanitised, "", rd.Allergens)
		store.UpsertDish(domain.Dish{
			ID:             strings.TrimSpace(rd.ID),
			RestaurantID:   strings.TrimSpace(rd.RestaurantID),
			Name:           nameRes.Sanitised,
			VegType:        vt,
			JainFriendly:   rd.JainFriendly,
			SpiceLevel:     rd.SpiceLevel,
			Allergens:      rd.Allergens,
			AllergenStatus: status,
			PricePaise:     rd.Price * int64(domain.PaisePerINR),
			PrepMinutes:    rd.PrepMinutes,
			Rating:         rd.Rating,
		})
	}
	return true, len(rawR), len(rawD), nil
}

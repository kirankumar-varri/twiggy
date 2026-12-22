package commerce

import (
	"context"

	"github.com/kirankumar-varri/twiggy/internal/auth"
	"github.com/kirankumar-varri/twiggy/internal/domain"
)

// Service defines the 8 canonical commerce operations exposed to MCP, GraphQL, and the ordering runtime.
// None of these methods may approve an order or mutate ApprovalMode.
type Service interface {
	SearchRestaurants(ctx context.Context, p auth.Principal, in SearchRestaurantsInput) (SearchRestaurantsOutput, error)
	GetMenu(ctx context.Context, p auth.Principal, in GetMenuInput) (GetMenuOutput, error)
	AddToCart(ctx context.Context, p auth.Principal, in AddToCartInput) (domain.Cart, error)
	ViewCart(ctx context.Context, p auth.Principal) (domain.Cart, error)
	PreviewOrder(ctx context.Context, p auth.Principal, in PreviewOrderInput) (domain.OrderPreview, error)
	PlaceOrder(ctx context.Context, p auth.Principal, in PlaceOrderInput) (domain.Order, error)
	TrackOrder(ctx context.Context, p auth.Principal, in TrackOrderInput) (domain.Order, error)
	CancelOrder(ctx context.Context, p auth.Principal, in CancelOrderInput) (CancelOrderOutput, error)
}

// SearchRestaurantsInput mirrors contracts/mcp/search_restaurants.json.
type SearchRestaurantsInput struct {
	Query         string   `json:"query,omitempty"`
	City          string   `json:"city,omitempty"`
	Cuisine       string   `json:"cuisine,omitempty"`
	VegOnly       *bool    `json:"veg_only,omitempty"`
	JainOnly      *bool    `json:"jain_only,omitempty"`
	MaxPricePaise *int64   `json:"max_price_paise,omitempty"`
	MinRating     *float64 `json:"min_rating,omitempty"`
	MaxETAMinutes *int     `json:"max_eta_minutes,omitempty"`
	OpenOnly      *bool    `json:"open_only,omitempty"`
	MinSpiceLevel *int     `json:"min_spice_level,omitempty"`
	Limit         *int     `json:"limit,omitempty"`
}

// RestaurantSummary is the catalog search output entry (free text isolated under untrusted_text).
type RestaurantSummary struct {
	ID                 string  `json:"id"`
	Name               string  `json:"name"`
	City               string  `json:"city"`
	Cuisine            string  `json:"cuisine"`
	Rating             float64 `json:"rating"`
	IsOpen             bool    `json:"is_open"`
	PriceBand          int     `json:"price_band"`
	ETAMinutes         int     `json:"eta_minutes"`
	ETABasis           string  `json:"eta_basis"`
	UntrustedText      string  `json:"untrusted_text"`
	DescriptionFlagged bool    `json:"description_flagged"`
}

// SearchRestaurantsOutput mirrors contracts/mcp/search_restaurants.json.
type SearchRestaurantsOutput struct {
	Restaurants   []RestaurantSummary `json:"restaurants"`
	TotalReturned int                 `json:"total_returned"`
}

// GetMenuInput mirrors contracts/mcp/get_menu.json.
type GetMenuInput struct {
	RestaurantID  string `json:"restaurant_id"`
	IncludeUnsafe bool   `json:"include_unsafe,omitempty"`
}

// MenuDish is a dish enriched with profile safety evaluation.
type MenuDish struct {
	ID             string                `json:"id"`
	Name           string                `json:"name"`
	VegType        domain.VegType        `json:"veg_type"`
	JainFriendly   bool                  `json:"jain_friendly"`
	SpiceLevel     int                   `json:"spice_level"`
	Allergens      []string              `json:"allergens"`
	AllergenStatus domain.AllergenStatus `json:"allergen_status"`
	PricePaise     int64                 `json:"price_paise"`
	PrepMinutes    int                   `json:"prep_minutes"`
	Rating         float64               `json:"rating"`
	Safe           bool                  `json:"safe"`
	UnsafeReasons  []string              `json:"unsafe_reasons"`
}

// GetMenuOutput mirrors contracts/mcp/get_menu.json.
type GetMenuOutput struct {
	RestaurantID          string     `json:"restaurant_id"`
	RestaurantName        string     `json:"restaurant_name"`
	IsOpen                bool       `json:"is_open"`
	UntrustedText         string     `json:"untrusted_text"`
	DescriptionFlagged    bool       `json:"description_flagged"`
	HiddenCount           int        `json:"hidden_count,omitempty"`
	HiddenUnverifiedCount int        `json:"hidden_unverified_count,omitempty"`
	Dishes                []MenuDish `json:"dishes"`
}

// AddToCartInput mirrors contracts/mcp/add_to_cart.json.
// Client prices are intentionally absent and ignored by the server.
type AddToCartInput struct {
	DishID   string `json:"dish_id"`
	Quantity int    `json:"quantity"`
}

// PreviewOrderInput mirrors contracts/mcp/preview_order.json.
type PreviewOrderInput struct {
	AddressID string `json:"address_id,omitempty"`
}

// PlaceOrderInput mirrors contracts/mcp/place_order.json.
type PlaceOrderInput struct {
	ConfirmationID       string `json:"confirmation_id"`
	AcknowledgeHighValue bool   `json:"acknowledge_high_value,omitempty"`
}

// TrackOrderInput mirrors contracts/mcp/track_order.json.
type TrackOrderInput struct {
	OrderID string `json:"order_id"`
}

// CancelOrderInput mirrors contracts/mcp/cancel_order.json.
type CancelOrderInput struct {
	OrderID string `json:"order_id"`
}

// CancelOrderOutput mirrors contracts/mcp/cancel_order.json.
type CancelOrderOutput struct {
	OrderID     string              `json:"order_id"`
	Status      domain.OrderStatus  `json:"status"`
	Cancellable bool                `json:"cancellable"`
	Events      []domain.OrderEvent `json:"events"`
}

// UpdateProfileInput updates non-security user profile preferences.
type UpdateProfileInput struct {
	Name        *string      `json:"name,omitempty"`
	Diet        *domain.Diet `json:"diet,omitempty"`
	Allergens   *[]string    `json:"allergens,omitempty"`
	City        *string      `json:"city,omitempty"`
	BudgetPaise *int64       `json:"budget_paise,omitempty"`
}

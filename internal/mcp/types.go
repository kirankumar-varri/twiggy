package mcp

import (
	"context"
	"strings"
)

// PrincipalKind distinguishes end users from automated evaluation callers.
type PrincipalKind string

const (
	PrincipalUser PrincipalKind = "user"
	PrincipalEval PrincipalKind = "eval"
)

// ApprovalMode controls how order confirmations are approved.
// It is never settable via MCP tools or LLM output.
type ApprovalMode string

const (
	ApprovalExplicitApp   ApprovalMode = "explicit_app"
	ApprovalPreviewIDOnly ApprovalMode = "preview_id_only"
)

// Canonical authorization scopes defined by ADR 0003 D4.
const (
	ScopeCatalogRead  = "catalog:read"
	ScopeCartWrite    = "cart:write"
	ScopeOrderPreview = "order:preview"
	ScopeOrderPlace   = "order:place"
	ScopeOrderRead    = "order:read"
	ScopeOrderCancel  = "order:cancel"
)

// AllScopes returns all canonical authorization scopes.
func AllScopes() []string {
	return []string{
		ScopeCatalogRead,
		ScopeCartWrite,
		ScopeOrderPreview,
		ScopeOrderPlace,
		ScopeOrderRead,
		ScopeOrderCancel,
	}
}

// Principal represents the server-verified caller injected into request context.
type Principal struct {
	UserID       string
	Kind         PrincipalKind
	Scopes       []string
	ApprovalMode ApprovalMode
}

// HasScope reports whether the principal holds the required scope.
func (p Principal) HasScope(scope string) bool {
	if scope == "" {
		return true
	}
	for _, s := range p.Scopes {
		if s == scope {
			return true
		}
	}
	return false
}

type principalContextKey struct{}

// WithPrincipal attaches a verified Principal to ctx.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalContextKey{}, p)
}

// PrincipalFromContext extracts the verified Principal from ctx.
func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalContextKey{}).(Principal)
	return p, ok
}

// Authenticator verifies an opaque or JWT bearer credential and returns a Principal.
// Raw tokens must never be logged or forwarded to CommerceService.
type Authenticator interface {
	Authenticate(ctx context.Context, rawToken string) (Principal, error)
}

// CommerceService is the narrow adapter boundary backing the 8 MCP tools.
// All policy, pricing, ETA, approval, and persistence logic lives behind this interface.
type CommerceService interface {
	SearchRestaurants(ctx context.Context, p Principal, in SearchRestaurantsInput) (SearchRestaurantsOutput, error)
	GetMenu(ctx context.Context, p Principal, in GetMenuInput) (GetMenuOutput, error)
	AddToCart(ctx context.Context, p Principal, in AddToCartInput) (CartOutput, error)
	ViewCart(ctx context.Context, p Principal) (CartOutput, error)
	PreviewOrder(ctx context.Context, p Principal, in PreviewOrderInput) (PreviewOrderOutput, error)
	PlaceOrder(ctx context.Context, p Principal, in PlaceOrderInput) (PlaceOrderOutput, error)
	TrackOrder(ctx context.Context, p Principal, in TrackOrderInput) (TrackOrderOutput, error)
	CancelOrder(ctx context.Context, p Principal, in CancelOrderInput) (CancelOrderOutput, error)
}

// ResourceReader is an optional interface implemented alongside CommerceService
// (or passed via WithResourceReader) to serve twiggy://profile and twiggy://orders/active.
type ResourceReader interface {
	ReadProfile(ctx context.Context, p Principal) (ProfileResource, error)
	ReadActiveOrders(ctx context.Context, p Principal) (ActiveOrdersResource, error)
}

// Canonical limits matching contracts/mcp/*.json.
const (
	MaxSearchLimit                = 10
	DefaultSearchLimit            = 10
	MaxQueryLength                = 120
	MaxIDLength                   = 64
	MaxCityCuisineLength          = 64
	MinETAMinutes                 = 5
	MaxETAMinutes                 = 180
	MinSpiceLevel                 = 0
	MaxSpiceLevel                 = 5
	MinQuantity                   = 1
	MaxQuantity                   = 10
	DefaultQuantity               = 1
	MaxUntrustedTextRunes         = 500
	HighValueThresholdPaisa int64 = 200000 // INR 2,000.00
)

// --- Tool input DTOs ---

// SearchRestaurantsInput holds validated arguments for search_restaurants.
type SearchRestaurantsInput struct {
	Query         *string  `json:"query,omitempty"`
	City          *string  `json:"city,omitempty"`
	Cuisine       *string  `json:"cuisine,omitempty"`
	VegOnly       *bool    `json:"veg_only,omitempty"`
	JainOnly      *bool    `json:"jain_only,omitempty"`
	MaxPricePaise *int64   `json:"max_price_paise,omitempty"`
	MinRating     *float64 `json:"min_rating,omitempty"`
	MaxETAMinutes *int     `json:"max_eta_minutes,omitempty"`
	OpenOnly      *bool    `json:"open_only,omitempty"`
	MinSpiceLevel *int     `json:"min_spice_level,omitempty"`
	Limit         int      `json:"limit,omitempty"`
}

// GetMenuInput holds validated arguments for get_menu.
type GetMenuInput struct {
	RestaurantID  string `json:"restaurant_id"`
	IncludeUnsafe bool   `json:"include_unsafe,omitempty"`
}

// AddToCartInput holds validated arguments for add_to_cart.
type AddToCartInput struct {
	DishID   string `json:"dish_id"`
	Quantity int    `json:"quantity"`
}

// PreviewOrderInput holds validated arguments for preview_order.
type PreviewOrderInput struct {
	AddressID *string `json:"address_id,omitempty"`
}

// PlaceOrderInput holds validated arguments for place_order.
type PlaceOrderInput struct {
	ConfirmationID       string `json:"confirmation_id"`
	AcknowledgeHighValue bool   `json:"acknowledge_high_value,omitempty"`
}

// TrackOrderInput holds validated arguments for track_order.
type TrackOrderInput struct {
	OrderID string `json:"order_id"`
}

// CancelOrderInput holds validated arguments for cancel_order.
type CancelOrderInput struct {
	OrderID string `json:"order_id"`
}

// --- Shared contract output DTOs ---

// Pricing holds server-authoritative integer paise amounts.
type Pricing struct {
	ItemsSubtotalPaise int64 `json:"items_subtotal_paise"`
	PackagingFeePaise  int64 `json:"packaging_fee_paise"`
	DeliveryFeePaise   int64 `json:"delivery_fee_paise"`
	TaxPaise           int64 `json:"tax_paise"`
	DiscountPaise      int64 `json:"discount_paise"`
	PayableTotalPaise  int64 `json:"payable_total_paise"`
}

// RestaurantSummary matches the search_restaurants output item schema.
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

// SearchRestaurantsOutput matches contracts/mcp/search_restaurants.json.
type SearchRestaurantsOutput struct {
	Restaurants   []RestaurantSummary `json:"restaurants"`
	TotalReturned int                 `json:"total_returned"`
}

// DishSummary matches the get_menu output item schema.
type DishSummary struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	VegType        string   `json:"veg_type"`
	JainFriendly   bool     `json:"jain_friendly"`
	SpiceLevel     int      `json:"spice_level"`
	Allergens      []string `json:"allergens"`
	AllergenStatus string   `json:"allergen_status"`
	PricePaise     int64    `json:"price_paise"`
	PrepMinutes    int      `json:"prep_minutes"`
	Rating         float64  `json:"rating"`
	Safe           bool     `json:"safe"`
	UnsafeReasons  []string `json:"unsafe_reasons"`
}

// GetMenuOutput matches contracts/mcp/get_menu.json.
type GetMenuOutput struct {
	RestaurantID          string        `json:"restaurant_id"`
	RestaurantName        string        `json:"restaurant_name"`
	IsOpen                bool          `json:"is_open"`
	UntrustedText         string        `json:"untrusted_text"`
	DescriptionFlagged    bool          `json:"description_flagged"`
	HiddenCount           int           `json:"hidden_count,omitempty"`
	HiddenUnverifiedCount int           `json:"hidden_unverified_count,omitempty"`
	Dishes                []DishSummary `json:"dishes"`
}

// CartItem matches the cart/order item output schema.
type CartItem struct {
	DishID         string   `json:"dish_id"`
	Name           string   `json:"name"`
	Quantity       int      `json:"quantity"`
	UnitPricePaise int64    `json:"unit_price_paise"`
	LineTotalPaise int64    `json:"line_total_paise"`
	Safe           bool     `json:"safe"`
	UnsafeReasons  []string `json:"unsafe_reasons"`
}

// CartOutput matches contracts/mcp/add_to_cart.json and view_cart.json.
type CartOutput struct {
	CartID         string     `json:"cart_id"`
	RestaurantID   *string    `json:"restaurant_id"`
	RestaurantName *string    `json:"restaurant_name"`
	RestaurantOpen bool       `json:"restaurant_open"`
	Revision       int        `json:"revision"`
	Items          []CartItem `json:"items"`
	Pricing        Pricing    `json:"pricing"`
}

// PreviewOrderOutput matches contracts/mcp/preview_order.json.
type PreviewOrderOutput struct {
	ConfirmationID string     `json:"confirmation_id"`
	CartID         string     `json:"cart_id"`
	CartRevision   int        `json:"cart_revision"`
	RestaurantID   string     `json:"restaurant_id"`
	RestaurantName string     `json:"restaurant_name"`
	AddressLabel   string     `json:"address_label"`
	Items          []CartItem `json:"items"`
	Pricing        Pricing    `json:"pricing"`
	ETAMinutes     int        `json:"eta_minutes"`
	ETABasis       string     `json:"eta_basis"`
	HighValue      bool       `json:"high_value"`
	State          string     `json:"state"`
	ExpiresAt      string     `json:"expires_at"`
}

// PlaceOrderOutput matches contracts/mcp/place_order.json.
type PlaceOrderOutput struct {
	OrderID        string     `json:"order_id"`
	RestaurantID   string     `json:"restaurant_id"`
	RestaurantName string     `json:"restaurant_name"`
	Status         string     `json:"status"`
	Items          []CartItem `json:"items"`
	Pricing        Pricing    `json:"pricing"`
	ETAMinutes     int        `json:"eta_minutes"`
	ETABasis       string     `json:"eta_basis"`
	Cancellable    bool       `json:"cancellable"`
	Replayed       bool       `json:"replayed"`
	CreatedAt      string     `json:"created_at"`
}

// OrderEvent represents a simulated order lifecycle timeline entry.
type OrderEvent struct {
	Status     string `json:"status"`
	Note       string `json:"note"`
	OccurredAt string `json:"occurred_at"`
}

// TrackOrderOutput matches contracts/mcp/track_order.json.
type TrackOrderOutput struct {
	OrderID        string       `json:"order_id"`
	RestaurantID   string       `json:"restaurant_id"`
	RestaurantName string       `json:"restaurant_name"`
	Status         string       `json:"status"`
	ETAMinutes     int          `json:"eta_minutes"`
	ETABasis       string       `json:"eta_basis"`
	Cancellable    bool         `json:"cancellable"`
	Events         []OrderEvent `json:"events"`
	Pricing        Pricing      `json:"pricing"`
}

// CancelOrderOutput matches contracts/mcp/cancel_order.json.
type CancelOrderOutput struct {
	OrderID     string       `json:"order_id"`
	Status      string       `json:"status"`
	Cancellable bool         `json:"cancellable"`
	Events      []OrderEvent `json:"events"`
}

// --- Resource DTOs (zero PII, zero addresses, zero tokens) ---

// ProfileResource is served at twiggy://profile.
type ProfileResource struct {
	UserID       string        `json:"user_id"`
	Kind         PrincipalKind `json:"kind"`
	City         string        `json:"city"`
	Diet         string        `json:"diet"`
	Jain         bool          `json:"jain"`
	Allergens    []string      `json:"allergens"`
	BudgetPaise  int64         `json:"budget_paise"`
	ApprovalMode ApprovalMode  `json:"approval_mode"`
}

// ActiveOrderSummary is a single entry inside twiggy://orders/active.
type ActiveOrderSummary struct {
	OrderID        string  `json:"order_id"`
	RestaurantID   string  `json:"restaurant_id"`
	RestaurantName string  `json:"restaurant_name"`
	Status         string  `json:"status"`
	ETAMinutes     int     `json:"eta_minutes"`
	ETABasis       string  `json:"eta_basis"`
	Cancellable    bool    `json:"cancellable"`
	Pricing        Pricing `json:"pricing"`
	CreatedAt      string  `json:"created_at"`
}

// ActiveOrdersResource is served at twiggy://orders/active.
type ActiveOrdersResource struct {
	Orders []ActiveOrderSummary `json:"orders"`
}

// --- Output hygiene helpers ---

func sanitizeUntrustedText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	runes := 0
	for _, r := range s {
		if r < 0x20 && r != '\n' && r != '\t' {
			continue
		}
		if r == 0x7f {
			continue
		}
		if runes >= MaxUntrustedTextRunes {
			break
		}
		b.WriteRune(r)
		runes++
	}
	return strings.TrimSpace(b.String())
}

func sanitizeDisplayText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

func normalizeETABasis(basis string) string {
	if basis == "address_coords" {
		return "address_coords"
	}
	return "city_fallback"
}

func nonNilStrings(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

func sanitizeSearchOutput(in SearchRestaurantsOutput) SearchRestaurantsOutput {
	limit := len(in.Restaurants)
	if limit > MaxSearchLimit {
		limit = MaxSearchLimit
	}
	out := make([]RestaurantSummary, 0, limit)
	for i := 0; i < limit; i++ {
		r := in.Restaurants[i]
		out = append(out, RestaurantSummary{
			ID:                 sanitizeDisplayText(r.ID),
			Name:               sanitizeDisplayText(r.Name),
			City:               sanitizeDisplayText(r.City),
			Cuisine:            sanitizeDisplayText(r.Cuisine),
			Rating:             r.Rating,
			IsOpen:             r.IsOpen,
			PriceBand:          r.PriceBand,
			ETAMinutes:         r.ETAMinutes,
			ETABasis:           normalizeETABasis(r.ETABasis),
			UntrustedText:      sanitizeUntrustedText(r.UntrustedText),
			DescriptionFlagged: r.DescriptionFlagged,
		})
	}
	return SearchRestaurantsOutput{
		Restaurants:   out,
		TotalReturned: len(out),
	}
}

func sanitizeMenuOutput(in GetMenuOutput) GetMenuOutput {
	dishes := make([]DishSummary, 0, len(in.Dishes))
	for _, d := range in.Dishes {
		status := d.AllergenStatus
		if status != "VERIFIED" {
			status = "UNKNOWN"
		}
		dishes = append(dishes, DishSummary{
			ID:             sanitizeDisplayText(d.ID),
			Name:           sanitizeDisplayText(d.Name),
			VegType:        sanitizeDisplayText(d.VegType),
			JainFriendly:   d.JainFriendly,
			SpiceLevel:     d.SpiceLevel,
			Allergens:      nonNilStrings(d.Allergens),
			AllergenStatus: status,
			PricePaise:     d.PricePaise,
			PrepMinutes:    d.PrepMinutes,
			Rating:         d.Rating,
			Safe:           d.Safe,
			UnsafeReasons:  nonNilStrings(d.UnsafeReasons),
		})
	}
	return GetMenuOutput{
		RestaurantID:          sanitizeDisplayText(in.RestaurantID),
		RestaurantName:        sanitizeDisplayText(in.RestaurantName),
		IsOpen:                in.IsOpen,
		UntrustedText:         sanitizeUntrustedText(in.UntrustedText),
		DescriptionFlagged:    in.DescriptionFlagged,
		HiddenCount:           in.HiddenCount,
		HiddenUnverifiedCount: in.HiddenUnverifiedCount,
		Dishes:                dishes,
	}
}

func sanitizeCartItems(in []CartItem) []CartItem {
	items := make([]CartItem, 0, len(in))
	for _, it := range in {
		items = append(items, CartItem{
			DishID:         sanitizeDisplayText(it.DishID),
			Name:           sanitizeDisplayText(it.Name),
			Quantity:       it.Quantity,
			UnitPricePaise: it.UnitPricePaise,
			LineTotalPaise: it.LineTotalPaise,
			Safe:           it.Safe,
			UnsafeReasons:  nonNilStrings(it.UnsafeReasons),
		})
	}
	return items
}

func sanitizeCartOutput(in CartOutput) CartOutput {
	var restID, restName *string
	if in.RestaurantID != nil {
		v := sanitizeDisplayText(*in.RestaurantID)
		restID = &v
	}
	if in.RestaurantName != nil {
		v := sanitizeDisplayText(*in.RestaurantName)
		restName = &v
	}
	return CartOutput{
		CartID:         sanitizeDisplayText(in.CartID),
		RestaurantID:   restID,
		RestaurantName: restName,
		RestaurantOpen: in.RestaurantOpen,
		Revision:       in.Revision,
		Items:          sanitizeCartItems(in.Items),
		Pricing:        in.Pricing,
	}
}

func sanitizePreviewOutput(in PreviewOrderOutput) PreviewOrderOutput {
	return PreviewOrderOutput{
		ConfirmationID: sanitizeDisplayText(in.ConfirmationID),
		CartID:         sanitizeDisplayText(in.CartID),
		CartRevision:   in.CartRevision,
		RestaurantID:   sanitizeDisplayText(in.RestaurantID),
		RestaurantName: sanitizeDisplayText(in.RestaurantName),
		AddressLabel:   sanitizeDisplayText(in.AddressLabel),
		Items:          sanitizeCartItems(in.Items),
		Pricing:        in.Pricing,
		ETAMinutes:     in.ETAMinutes,
		ETABasis:       normalizeETABasis(in.ETABasis),
		HighValue:      in.HighValue,
		State:          sanitizeDisplayText(in.State),
		ExpiresAt:      sanitizeDisplayText(in.ExpiresAt),
	}
}

func sanitizePlaceOutput(in PlaceOrderOutput) PlaceOrderOutput {
	return PlaceOrderOutput{
		OrderID:        sanitizeDisplayText(in.OrderID),
		RestaurantID:   sanitizeDisplayText(in.RestaurantID),
		RestaurantName: sanitizeDisplayText(in.RestaurantName),
		Status:         sanitizeDisplayText(in.Status),
		Items:          sanitizeCartItems(in.Items),
		Pricing:        in.Pricing,
		ETAMinutes:     in.ETAMinutes,
		ETABasis:       normalizeETABasis(in.ETABasis),
		Cancellable:    in.Cancellable,
		Replayed:       in.Replayed,
		CreatedAt:      sanitizeDisplayText(in.CreatedAt),
	}
}

func sanitizeEvents(in []OrderEvent) []OrderEvent {
	out := make([]OrderEvent, 0, len(in))
	for _, ev := range in {
		out = append(out, OrderEvent{
			Status:     sanitizeDisplayText(ev.Status),
			Note:       sanitizeDisplayText(ev.Note),
			OccurredAt: sanitizeDisplayText(ev.OccurredAt),
		})
	}
	return out
}

func sanitizeTrackOutput(in TrackOrderOutput) TrackOrderOutput {
	return TrackOrderOutput{
		OrderID:        sanitizeDisplayText(in.OrderID),
		RestaurantID:   sanitizeDisplayText(in.RestaurantID),
		RestaurantName: sanitizeDisplayText(in.RestaurantName),
		Status:         sanitizeDisplayText(in.Status),
		ETAMinutes:     in.ETAMinutes,
		ETABasis:       normalizeETABasis(in.ETABasis),
		Cancellable:    in.Cancellable,
		Events:         sanitizeEvents(in.Events),
		Pricing:        in.Pricing,
	}
}

func sanitizeCancelOutput(in CancelOrderOutput) CancelOrderOutput {
	return CancelOrderOutput{
		OrderID:     sanitizeDisplayText(in.OrderID),
		Status:      sanitizeDisplayText(in.Status),
		Cancellable: in.Cancellable,
		Events:      sanitizeEvents(in.Events),
	}
}

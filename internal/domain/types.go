package domain

import "time"

// User stores account and dietary/safety profile fields.
type User struct {
	ID                       string        `json:"id"`
	Email                    string        `json:"email"`
	Name                     string        `json:"name"`
	Diet                     Diet          `json:"diet"`
	Allergens                []string      `json:"allergens"`
	AllergenProfileCompleted bool          `json:"allergen_profile_completed"`
	City                     string        `json:"city"`
	BudgetPaise              *int64        `json:"budget_paise,omitempty"`
	ApprovalMode             ApprovalMode  `json:"approval_mode"`
	Kind                     PrincipalKind `json:"kind"`
	CreatedAt                time.Time     `json:"created_at"`
}

// Address represents a saved delivery location scoped to a single user.
type Address struct {
	ID        string   `json:"id"`
	UserID    string   `json:"user_id"`
	Label     string   `json:"label"`
	Line1     string   `json:"line1"`
	City      string   `json:"city"`
	Lat       *float64 `json:"lat,omitempty"`
	Lng       *float64 `json:"lng,omitempty"`
	IsDefault bool     `json:"is_default"`
}

// Restaurant represents a catalog restaurant with sanitised free text.
type Restaurant struct {
	ID                   string  `json:"id"`
	Name                 string  `json:"name"`
	City                 string  `json:"city"`
	Cuisine              string  `json:"cuisine"`
	UntrustedDescription string  `json:"untrusted_text"`
	DescriptionFlagged   bool    `json:"description_flagged"`
	Lat                  float64 `json:"lat"`
	Lng                  float64 `json:"lng"`
	Rating               float64 `json:"rating"`
	OpenHours            string  `json:"open_hours"`
	IsOpen               bool    `json:"is_open"`
	PriceBand            int     `json:"price_band"`
}

// Dish represents a catalog menu item with derived allergen status.
type Dish struct {
	ID             string         `json:"id"`
	RestaurantID   string         `json:"restaurant_id"`
	Name           string         `json:"name"`
	Description    string         `json:"description,omitempty"`
	Ingredients    string         `json:"ingredients,omitempty"`
	VegType        VegType        `json:"veg_type"`
	JainFriendly   bool           `json:"jain_friendly"`
	SpiceLevel     int            `json:"spice_level"`
	Allergens      []string       `json:"allergens"`
	MayContain     []string       `json:"may_contain,omitempty"`
	AllergenStatus AllergenStatus `json:"allergen_status"`
	PricePaise     int64          `json:"price_paise"`
	PrepMinutes    int            `json:"prep_minutes"`
	Rating         float64        `json:"rating"`
}

// CartItem is a single line in a cart, preview, or order snapshot.
type CartItem struct {
	DishID         string   `json:"dish_id"`
	Name           string   `json:"name"`
	Quantity       int      `json:"quantity"`
	UnitPricePaise int64    `json:"unit_price_paise"`
	LineTotalPaise int64    `json:"line_total_paise"`
	Safe           bool     `json:"safe"`
	UnsafeReasons  []string `json:"unsafe_reasons"`
}

// Cart holds the caller's single-restaurant shopping cart.
type Cart struct {
	CartID         string         `json:"cart_id"`
	UserID         string         `json:"-"`
	RestaurantID   *string        `json:"restaurant_id"`
	RestaurantName *string        `json:"restaurant_name"`
	RestaurantOpen bool           `json:"restaurant_open"`
	Revision       int            `json:"revision"`
	Items          []CartItem     `json:"items"`
	Pricing        PriceBreakdown `json:"pricing"`
}

// OrderPreview is the caller-facing summary returned by preview_order / approveOrder.
type OrderPreview struct {
	ConfirmationID string         `json:"confirmation_id"`
	CartID         string         `json:"cart_id"`
	CartRevision   int            `json:"cart_revision"`
	RestaurantID   string         `json:"restaurant_id"`
	RestaurantName string         `json:"restaurant_name"`
	AddressLabel   string         `json:"address_label"`
	Items          []CartItem     `json:"items"`
	Pricing        PriceBreakdown `json:"pricing"`
	ETAMinutes     int            `json:"eta_minutes"`
	ETABasis       string         `json:"eta_basis"`
	HighValue      bool           `json:"high_value"`
	State          ApprovalState  `json:"state"`
	ExpiresAt      time.Time      `json:"expires_at"`
}

// OrderEvent captures a state transition in an order's timeline.
type OrderEvent struct {
	Status     OrderStatus `json:"status"`
	Note       string      `json:"note"`
	OccurredAt time.Time   `json:"occurred_at"`
}

// Order represents a placed simulated order.
type Order struct {
	OrderID        string         `json:"order_id"`
	UserID         string         `json:"-"`
	RestaurantID   string         `json:"restaurant_id"`
	RestaurantName string         `json:"restaurant_name"`
	Status         OrderStatus    `json:"status"`
	Items          []CartItem     `json:"items"`
	Pricing        PriceBreakdown `json:"pricing"`
	ETAMinutes     int            `json:"eta_minutes"`
	ETABasis       string         `json:"eta_basis"`
	Cancellable    bool           `json:"cancellable"`
	Replayed       bool           `json:"replayed"`
	Events         []OrderEvent   `json:"events"`
	CreatedAt      time.Time      `json:"created_at"`
	UpdatedAt      time.Time      `json:"-"`
}

// IngestFinding quarantines raw untrusted text flagged during catalog ingestion.
type IngestFinding struct {
	ID         string    `json:"id"`
	EntityType string    `json:"entity_type"`
	EntityID   string    `json:"entity_id"`
	Field      string    `json:"field"`
	Rule       string    `json:"rule"`
	RawText    string    `json:"raw_text"`
	Sanitised  string    `json:"sanitised"`
	CreatedAt  time.Time `json:"created_at"`
}

// AuditEntry captures a redacted security/business event.
type AuditEntry struct {
	ID         string            `json:"id"`
	ActorID    string            `json:"actor_id"`
	Action     string            `json:"action"`
	EntityType string            `json:"entity_type"`
	EntityID   string            `json:"entity_id"`
	Outcome    string            `json:"outcome"`
	Metadata   map[string]string `json:"metadata,omitempty"`
	OccurredAt time.Time         `json:"occurred_at"`
}

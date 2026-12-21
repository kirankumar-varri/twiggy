package domain

import "strings"

// Diet represents a user's dietary preference.
type Diet string

const (
	DietVeg    Diet = "VEG"
	DietJain   Diet = "JAIN"
	DietEgg    Diet = "EGG"
	DietNonVeg Diet = "NONVEG"
)

// ParseDiet normalizes and validates a diet string.
func ParseDiet(s string) (Diet, bool) {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "VEG", "VEGETARIAN":
		return DietVeg, true
	case "JAIN":
		return DietJain, true
	case "EGG", "EGGETARIAN":
		return DietEgg, true
	case "NONVEG", "NON_VEG", "NON-VEG":
		return DietNonVeg, true
	default:
		return "", false
	}
}

// VegType represents a dish's classification in the catalog.
type VegType string

const (
	VegTypeVeg    VegType = "veg"
	VegTypeEgg    VegType = "egg"
	VegTypeNonVeg VegType = "nonveg"
)

// ParseVegType normalizes and validates a dish veg_type value.
func ParseVegType(s string) (VegType, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "veg":
		return VegTypeVeg, true
	case "egg":
		return VegTypeEgg, true
	case "nonveg":
		return VegTypeNonVeg, true
	default:
		return "", false
	}
}

// ApprovalMode controls how order previews are approved before placement.
type ApprovalMode string

const (
	ApprovalModeExplicitApp   ApprovalMode = "explicit_app"
	ApprovalModePreviewIDOnly ApprovalMode = "preview_id_only"
)

// ParseApprovalMode normalizes and validates an approval mode string.
func ParseApprovalMode(s string) (ApprovalMode, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "explicit_app":
		return ApprovalModeExplicitApp, true
	case "preview_id_only":
		return ApprovalModePreviewIDOnly, true
	default:
		return "", false
	}
}

// AllergenStatus describes confidence in a dish's declared allergen list.
type AllergenStatus string

const (
	AllergenStatusVerified AllergenStatus = "VERIFIED"
	AllergenStatusUnknown  AllergenStatus = "UNKNOWN"
)

// ApprovalState tracks the single-use lifecycle of an order preview.
type ApprovalState string

const (
	ApprovalStatePending  ApprovalState = "PENDING"
	ApprovalStateApproved ApprovalState = "APPROVED"
	ApprovalStateConsumed ApprovalState = "CONSUMED"
	ApprovalStateExpired  ApprovalState = "EXPIRED"
)

// OrderStatus tracks simulated order progression.
type OrderStatus string

const (
	OrderStatusPlaced         OrderStatus = "PLACED"
	OrderStatusAccepted       OrderStatus = "ACCEPTED"
	OrderStatusPreparing      OrderStatus = "PREPARING"
	OrderStatusOutForDelivery OrderStatus = "OUT_FOR_DELIVERY"
	OrderStatusDelivered      OrderStatus = "DELIVERED"
	OrderStatusCancelled      OrderStatus = "CANCELLED"
)

// CanCancel reports whether an order in this status may be cancelled.
func (s OrderStatus) CanCancel() bool {
	switch s {
	case OrderStatusPlaced, OrderStatusAccepted, OrderStatusPreparing:
		return true
	default:
		return false
	}
}

// PrincipalKind distinguishes end users from automated evaluation callers.
type PrincipalKind string

const (
	PrincipalKindUser PrincipalKind = "user"
	PrincipalKindEval PrincipalKind = "eval"
)

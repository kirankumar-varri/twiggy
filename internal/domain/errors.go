package domain

import (
	"errors"
	"net/http"
)

// ErrorCode enumerates the canonical error codes defined in ADR 0003 D6.
type ErrorCode string

const (
	ErrUnauthenticated        ErrorCode = "UNAUTHENTICATED"
	ErrForbidden              ErrorCode = "FORBIDDEN"
	ErrNotFound               ErrorCode = "NOT_FOUND"
	ErrValidation             ErrorCode = "VALIDATION_ERROR"
	ErrRateLimited            ErrorCode = "RATE_LIMITED"
	ErrRestaurantClosed       ErrorCode = "RESTAURANT_CLOSED"
	ErrAllergenConflict       ErrorCode = "ALLERGEN_CONFLICT"
	ErrAllergenUnverified     ErrorCode = "ALLERGEN_UNVERIFIED"
	ErrDietViolation          ErrorCode = "DIET_VIOLATION"
	ErrBudgetExceeded         ErrorCode = "BUDGET_EXCEEDED"
	ErrHighValueAckRequired   ErrorCode = "HIGH_VALUE_ACK_REQUIRED"
	ErrCartEmpty              ErrorCode = "CART_EMPTY"
	ErrCartChanged            ErrorCode = "CART_CHANGED"
	ErrCartRestaurantConflict ErrorCode = "CART_RESTAURANT_CONFLICT"
	ErrCartLimitExceeded      ErrorCode = "CART_LIMIT_EXCEEDED"
	ErrConfirmationRequired   ErrorCode = "CONFIRMATION_REQUIRED"
	ErrConfirmationExpired    ErrorCode = "CONFIRMATION_EXPIRED"
	ErrConfirmationInvalid    ErrorCode = "CONFIRMATION_INVALID"
	ErrOrderNotCancellable    ErrorCode = "ORDER_NOT_CANCELLABLE"
	ErrInternal               ErrorCode = "INTERNAL"
)

// AllErrorCodes lists every canonical error code for contract verification.
var AllErrorCodes = []ErrorCode{
	ErrUnauthenticated,
	ErrForbidden,
	ErrNotFound,
	ErrValidation,
	ErrRateLimited,
	ErrRestaurantClosed,
	ErrAllergenConflict,
	ErrAllergenUnverified,
	ErrDietViolation,
	ErrBudgetExceeded,
	ErrHighValueAckRequired,
	ErrCartEmpty,
	ErrCartChanged,
	ErrCartRestaurantConflict,
	ErrCartLimitExceeded,
	ErrConfirmationRequired,
	ErrConfirmationExpired,
	ErrConfirmationInvalid,
	ErrOrderNotCancellable,
	ErrInternal,
}

// DomainError is the structured error returned across commerce, policy, approval, GraphQL, and MCP.
type DomainError struct {
	Code       ErrorCode `json:"code"`
	Message    string    `json:"message"`
	Suggestion string    `json:"suggestion"`
	Retryable  bool      `json:"retryable"`
	Reasons    []string  `json:"reasons,omitempty"`
}

func (e *DomainError) Error() string {
	if e == nil {
		return ""
	}
	return string(e.Code) + ": " + e.Message
}

// HTTPStatus maps the domain error code to an HTTP status code.
func (e *DomainError) HTTPStatus() int {
	if e == nil {
		return http.StatusOK
	}
	switch e.Code {
	case ErrUnauthenticated:
		return http.StatusUnauthorized
	case ErrForbidden:
		return http.StatusForbidden
	case ErrNotFound:
		return http.StatusNotFound
	case ErrValidation, ErrCartEmpty, ErrHighValueAckRequired:
		return http.StatusBadRequest
	case ErrRateLimited:
		return http.StatusTooManyRequests
	case ErrRestaurantClosed,
		ErrAllergenConflict,
		ErrAllergenUnverified,
		ErrDietViolation,
		ErrBudgetExceeded,
		ErrCartChanged,
		ErrCartRestaurantConflict,
		ErrCartLimitExceeded,
		ErrConfirmationRequired,
		ErrConfirmationExpired,
		ErrConfirmationInvalid,
		ErrOrderNotCancellable:
		return http.StatusConflict
	default:
		return http.StatusInternalServerError
	}
}

// NewError builds a DomainError with canonical suggestion and retryable defaults.
func NewError(code ErrorCode, message string) *DomainError {
	suggestion, retryable := defaultMeta(code)
	return &DomainError{
		Code:       code,
		Message:    message,
		Suggestion: suggestion,
		Retryable:  retryable,
	}
}

// NewErrorWithReasons builds a DomainError carrying explicit violation reasons.
func NewErrorWithReasons(code ErrorCode, message string, reasons []string) *DomainError {
	err := NewError(code, message)
	if len(reasons) > 0 {
		err.Reasons = append([]string(nil), reasons...)
	}
	return err
}

// AsDomainError unwraps err into a *DomainError if present.
func AsDomainError(err error) (*DomainError, bool) {
	if err == nil {
		return nil, false
	}
	var de *DomainError
	if errors.As(err, &de) && de != nil {
		return de, true
	}
	return nil, false
}

func defaultMeta(code ErrorCode) (string, bool) {
	switch code {
	case ErrUnauthenticated:
		return "Provide a valid bearer token.", false
	case ErrForbidden:
		return "Verify your account permissions or channel for this action.", false
	case ErrNotFound:
		return "Verify the identifier exists and belongs to your account.", false
	case ErrValidation:
		return "Fix the invalid input fields and try again.", false
	case ErrRateLimited:
		return "Wait briefly before retrying.", true
	case ErrRestaurantClosed:
		return "Choose an open restaurant instead.", false
	case ErrAllergenConflict:
		return "Propose a safe alternative dish without conflicting allergens.", false
	case ErrAllergenUnverified:
		return "Choose a dish with VERIFIED allergen information.", false
	case ErrDietViolation:
		return "Choose a dish matching the user's dietary preference.", false
	case ErrBudgetExceeded:
		return "Choose lower-priced dishes or adjust the budget.", false
	case ErrHighValueAckRequired:
		return "Ask for a second explicit confirmation before retrying with acknowledge_high_value=true.", false
	case ErrCartEmpty:
		return "Add at least one safe dish before previewing.", false
	case ErrCartChanged:
		return "Create a new order preview for the updated cart.", false
	case ErrCartRestaurantConflict:
		return "Ask the user before switching restaurants or clearing the cart.", false
	case ErrCartLimitExceeded:
		return "Reduce dish quantities or line count within cart limits.", false
	case ErrConfirmationRequired:
		return "Ask the user to explicitly approve the preview first.", false
	case ErrConfirmationExpired:
		return "Create a new order preview and ask for fresh approval.", false
	case ErrConfirmationInvalid:
		return "Create a new order preview and use its confirmation_id.", false
	case ErrOrderNotCancellable:
		return "Inform the user the order can no longer be cancelled.", false
	default:
		return "Please try again later.", true
	}
}

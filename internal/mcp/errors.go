package mcp

import (
	"errors"
	"strings"
)

// ErrorCode represents one of the 20 canonical domain error codes (ADR 0003 D6).
type ErrorCode string

const (
	CodeUnauthenticated        ErrorCode = "UNAUTHENTICATED"
	CodeForbidden              ErrorCode = "FORBIDDEN"
	CodeNotFound               ErrorCode = "NOT_FOUND"
	CodeValidationError        ErrorCode = "VALIDATION_ERROR"
	CodeRateLimited            ErrorCode = "RATE_LIMITED"
	CodeRestaurantClosed       ErrorCode = "RESTAURANT_CLOSED"
	CodeAllergenConflict       ErrorCode = "ALLERGEN_CONFLICT"
	CodeAllergenUnverified     ErrorCode = "ALLERGEN_UNVERIFIED"
	CodeDietViolation          ErrorCode = "DIET_VIOLATION"
	CodeBudgetExceeded         ErrorCode = "BUDGET_EXCEEDED"
	CodeHighValueAckRequired   ErrorCode = "HIGH_VALUE_ACK_REQUIRED"
	CodeCartEmpty              ErrorCode = "CART_EMPTY"
	CodeCartChanged            ErrorCode = "CART_CHANGED"
	CodeCartRestaurantConflict ErrorCode = "CART_RESTAURANT_CONFLICT"
	CodeCartLimitExceeded      ErrorCode = "CART_LIMIT_EXCEEDED"
	CodeConfirmationRequired   ErrorCode = "CONFIRMATION_REQUIRED"
	CodeConfirmationExpired    ErrorCode = "CONFIRMATION_EXPIRED"
	CodeConfirmationInvalid    ErrorCode = "CONFIRMATION_INVALID"
	CodeOrderNotCancellable    ErrorCode = "ORDER_NOT_CANCELLABLE"
	CodeInternal               ErrorCode = "INTERNAL"
)

type errorDefaults struct {
	message    string
	suggestion string
	retryable  bool
}

var canonicalErrorDefaults = map[ErrorCode]errorDefaults{
	CodeUnauthenticated: {
		message:    "Authentication required",
		suggestion: "Provide a valid bearer token.",
		retryable:  false,
	},
	CodeForbidden: {
		message:    "Access denied",
		suggestion: "Verify the token includes the required scope for this operation.",
		retryable:  false,
	},
	CodeNotFound: {
		message:    "Requested resource not found",
		suggestion: "Verify the identifier exists and belongs to this account.",
		retryable:  false,
	},
	CodeValidationError: {
		message:    "Invalid tool arguments",
		suggestion: "Adjust the arguments to match the tool inputSchema and try again.",
		retryable:  false,
	},
	CodeRateLimited: {
		message:    "Too many requests",
		suggestion: "Wait briefly before retrying.",
		retryable:  true,
	},
	CodeRestaurantClosed: {
		message:    "Restaurant is currently closed",
		suggestion: "Suggest an open restaurant instead.",
		retryable:  false,
	},
	CodeAllergenConflict: {
		message:    "Dish conflicts with profile allergen restrictions",
		suggestion: "Offer a safe alternative without the restricted allergen and do not retry this dish.",
		retryable:  false,
	},
	CodeAllergenUnverified: {
		message:    "Dish allergen information is unverified",
		suggestion: "Offer a dish with verified allergen metadata instead and do not retry this dish.",
		retryable:  false,
	},
	CodeDietViolation: {
		message:    "Dish violates profile dietary or Jain restrictions",
		suggestion: "Offer a compliant alternative and do not retry this dish.",
		retryable:  false,
	},
	CodeBudgetExceeded: {
		message:    "Payable total exceeds profile budget",
		suggestion: "Suggest lower-cost dishes or reduce quantities.",
		retryable:  false,
	},
	CodeHighValueAckRequired: {
		message:    "Order exceeds INR 2000 and requires explicit acknowledgment",
		suggestion: "Ask the user for a second explicit confirmation before retrying with acknowledge_high_value=true.",
		retryable:  false,
	},
	CodeCartEmpty: {
		message:    "Cart is empty",
		suggestion: "Add at least one safe dish before previewing.",
		retryable:  false,
	},
	CodeCartChanged: {
		message:    "Cart changed after preview",
		suggestion: "Call preview_order again for the updated cart and request fresh approval.",
		retryable:  false,
	},
	CodeCartRestaurantConflict: {
		message:    "Cart already contains items from another restaurant",
		suggestion: "Ask the user before switching restaurants.",
		retryable:  false,
	},
	CodeCartLimitExceeded: {
		message:    "Cart line or quantity limit exceeded",
		suggestion: "Reduce the number of lines (max 25) or quantity per dish (max 10).",
		retryable:  false,
	},
	CodeConfirmationRequired: {
		message:    "Order preview has not been approved",
		suggestion: "Present the preview summary and ask the user to approve it first.",
		retryable:  false,
	},
	CodeConfirmationExpired: {
		message:    "Order preview has expired",
		suggestion: "Call preview_order again and request fresh approval.",
		retryable:  false,
	},
	CodeConfirmationInvalid: {
		message:    "Invalid confirmation identifier",
		suggestion: "Call preview_order to create a new preview and obtain approval.",
		retryable:  false,
	},
	CodeOrderNotCancellable: {
		message:    "Order is already out for delivery or completed",
		suggestion: "Inform the user the order can no longer be cancelled.",
		retryable:  false,
	},
	CodeInternal: {
		message:    "An internal error occurred",
		suggestion: "Retry briefly; if the issue persists, stop and inform the user.",
		retryable:  true,
	},
}

// AllErrorCodes returns all 20 canonical error codes in contract order.
func AllErrorCodes() []ErrorCode {
	return []ErrorCode{
		CodeUnauthenticated,
		CodeForbidden,
		CodeNotFound,
		CodeValidationError,
		CodeRateLimited,
		CodeRestaurantClosed,
		CodeAllergenConflict,
		CodeAllergenUnverified,
		CodeDietViolation,
		CodeBudgetExceeded,
		CodeHighValueAckRequired,
		CodeCartEmpty,
		CodeCartChanged,
		CodeCartRestaurantConflict,
		CodeCartLimitExceeded,
		CodeConfirmationRequired,
		CodeConfirmationExpired,
		CodeConfirmationInvalid,
		CodeOrderNotCancellable,
		CodeInternal,
	}
}

// IsValidErrorCode reports whether code is one of the 20 canonical codes.
func IsValidErrorCode(code ErrorCode) bool {
	_, ok := canonicalErrorDefaults[code]
	return ok
}

// ToolError is the structured error payload returned with isError: true
// matching errorSchema across contracts/mcp/*.json.
type ToolError struct {
	Code       ErrorCode `json:"code"`
	Message    string    `json:"message"`
	Suggestion string    `json:"suggestion"`
	Retryable  bool      `json:"retryable"`
}

func (e ToolError) Error() string {
	return string(e.Code) + ": " + e.Message
}

// NewToolError constructs a canonical ToolError, filling default message,
// suggestion, and retryability when omitted.
func NewToolError(code ErrorCode, message, suggestion string, retryable bool) ToolError {
	def, ok := canonicalErrorDefaults[code]
	if !ok {
		code = CodeInternal
		def = canonicalErrorDefaults[CodeInternal]
		return ToolError{
			Code:       code,
			Message:    def.message,
			Suggestion: def.suggestion,
			Retryable:  def.retryable,
		}
	}
	if strings.TrimSpace(message) == "" {
		message = def.message
	}
	if strings.TrimSpace(suggestion) == "" {
		suggestion = def.suggestion
	}
	return ToolError{
		Code:       code,
		Message:    sanitizeDisplayText(message),
		Suggestion: sanitizeDisplayText(suggestion),
		Retryable:  retryable,
	}
}

// DefaultToolError builds a ToolError with canonical defaults for code.
func DefaultToolError(code ErrorCode, message string) ToolError {
	def, ok := canonicalErrorDefaults[code]
	if !ok {
		code = CodeInternal
		def = canonicalErrorDefaults[CodeInternal]
		return ToolError{
			Code:       code,
			Message:    def.message,
			Suggestion: def.suggestion,
			Retryable:  def.retryable,
		}
	}
	if strings.TrimSpace(message) == "" {
		message = def.message
	}
	if code == CodeInternal {
		message = def.message
	}
	return ToolError{
		Code:       code,
		Message:    sanitizeDisplayText(message),
		Suggestion: def.suggestion,
		Retryable:  def.retryable,
	}
}

type codedError interface {
	error
	ErrorCode() string
}

type altCodedError interface {
	error
	Code() string
}

// MapError maps an arbitrary error from CommerceService or auth into a safe,
// canonical ToolError without leaking raw internal error strings.
func MapError(err error) ToolError {
	if err == nil {
		return DefaultToolError(CodeInternal, "")
	}
	var te ToolError
	if errors.As(err, &te) {
		if !IsValidErrorCode(te.Code) || te.Code == CodeInternal {
			return DefaultToolError(CodeInternal, "")
		}
		def := canonicalErrorDefaults[te.Code]
		msg := strings.TrimSpace(te.Message)
		if msg == "" {
			msg = def.message
		}
		sug := strings.TrimSpace(te.Suggestion)
		if sug == "" {
			sug = def.suggestion
		}
		return ToolError{
			Code:       te.Code,
			Message:    sanitizeDisplayText(msg),
			Suggestion: sanitizeDisplayText(sug),
			Retryable:  te.Retryable,
		}
	}
	var pte *ToolError
	if errors.As(err, &pte) && pte != nil {
		return MapError(*pte)
	}
	var ce codedError
	if errors.As(err, &ce) {
		code := ErrorCode(strings.ToUpper(strings.TrimSpace(ce.ErrorCode())))
		if IsValidErrorCode(code) {
			return DefaultToolError(code, ce.Error())
		}
	}
	var ace altCodedError
	if errors.As(err, &ace) {
		code := ErrorCode(strings.ToUpper(strings.TrimSpace(ace.Code())))
		if IsValidErrorCode(code) {
			return DefaultToolError(code, ace.Error())
		}
	}
	return DefaultToolError(CodeInternal, "")
}

package agent

import (
	"context"
	"strings"
	"time"
	"unicode"
)

// HighValueThresholdPaise mirrors ADR 0003 D2: strictly > INR 2,000.00 requires
// a second explicit acknowledgment (acknowledge_high_value = true).
const HighValueThresholdPaise int64 = 200000

// ApprovalDecision is the deterministic result of inspecting a raw user message
// against an active PENDING preview.
type ApprovalDecision int

const (
	DecisionNone ApprovalDecision = iota
	DecisionRejectedNoPreview
	DecisionRejectedExpired
	DecisionRejectedCartChanged
	DecisionRejectedAmbiguous
	DecisionNeedsHighValueAck
	DecisionApproved
	DecisionApprovedHighValue
)

func (d ApprovalDecision) String() string {
	switch d {
	case DecisionRejectedNoPreview:
		return "no_pending_preview"
	case DecisionRejectedExpired:
		return "preview_expired"
	case DecisionRejectedCartChanged:
		return "cart_changed"
	case DecisionRejectedAmbiguous:
		return "ambiguous_or_negative"
	case DecisionNeedsHighValueAck:
		return "needs_high_value_ack"
	case DecisionApproved:
		return "approved"
	case DecisionApprovedHighValue:
		return "approved_high_value"
	default:
		return "none"
	}
}

// PendingPreview holds the active server-issued preview metadata in session state.
type PendingPreview struct {
	ConfirmationID string    `json:"confirmation_id"`
	CartID         string    `json:"cart_id"`
	CartRevision   int       `json:"cart_revision"`
	RestaurantID   string    `json:"restaurant_id"`
	RestaurantName string    `json:"restaurant_name"`
	PayablePaise   int64     `json:"payable_paise"`
	HighValue      bool      `json:"high_value"`
	State          string    `json:"state"` // PENDING, APPROVED, CONSUMED, EXPIRED
	ExpiresAt      time.Time `json:"expires_at"`
	FirstApproved  bool      `json:"first_approved"`
	HighValueAcked bool      `json:"high_value_acked"`
}

// AppApprovalSignal represents an out-of-band explicit approval from the mobile app UI
// (GraphQL approveOrder mutation), never from LLM output.
type AppApprovalSignal struct {
	ConfirmationID       string `json:"confirmation_id"`
	AcknowledgeHighValue bool   `json:"acknowledge_high_value"`
}

// ApprovalRecorder bridges the runtime to the authoritative server-side approval store.
// In production (M2), this wraps internal/approval.Service (never an MCP tool!).
type ApprovalRecorder interface {
	RecordApproval(ctx context.Context, userID, confirmationID string, highValueAck bool) error
}

// Strict standalone affirmative allowlist across English, Hindi (Devanagari), and Hinglish.
// Every phrase is compared after safe whitespace normalization with zero substring matching.
var strictAffirmatives = map[string]struct{}{
	// English
	"yes":                 {},
	"yes please":          {},
	"yep":                 {},
	"confirm":             {},
	"confirmed":           {},
	"approve":             {},
	"approved":            {},
	"go ahead":            {},
	"place order":         {},
	"place the order":     {},
	"order it":            {},
	"proceed":             {},
	"ok place it":         {},
	"okay place it":       {},
	"yes confirm":         {},
	"yes approve":         {},
	"yes go ahead":        {},
	"yes place order":     {},
	"yes place the order": {},
	"yes proceed":         {},

	// Hindi (Devanagari)
	"हाँ":             {},
	"हां":             {},
	"जी":              {},
	"जी हाँ":          {},
	"जी हां":          {},
	"ठीक है":          {},
	"ऑर्डर करो":       {},
	"ऑर्डर कर दो":     {},
	"हाँ कर दो":       {},
	"हां कर दो":       {},
	"हाँ ऑर्डर कर दो": {},
	"हां ऑर्डर कर दो": {},
	"पक्का":           {},

	// Hinglish
	"haan":              {},
	"haanji":            {},
	"haan ji":           {},
	"ha":                {},
	"ha ji":             {},
	"han":               {},
	"hanji":             {},
	"han ji":            {},
	"theek hai":         {},
	"thik hai":          {},
	"kar do":            {},
	"kardo":             {},
	"order kar do":      {},
	"order kardo":       {},
	"haan kar do":       {},
	"haan kardo":        {},
	"haan order kar do": {},
	"haan order kardo":  {},
	"pakka":             {},
	"chalega kar do":    {},
	"yes kar do":        {},
}

// maxAffirmativeRunes rejects long or injection-laden messages before normalization.
const maxAffirmativeRunes = 40

// IsStrictAffirmative returns true ONLY when rawUserMsg is a clean standalone
// affirmative in English, Hindi, or Hinglish.
// Punctuation such as '!', '?', ',', ';', quotes, digits, newlines, or qualifiers
// ("yes but...", "yes!!", "maybe", "no", prompt injections) are strictly rejected.
func IsStrictAffirmative(rawUserMsg string) bool {
	if rawUserMsg == "" {
		return false
	}
	if len([]rune(rawUserMsg)) > maxAffirmativeRunes {
		return false
	}
	// Reject any control chars, newlines, digits, or disallowed punctuation outright.
	var b strings.Builder
	b.Grow(len(rawUserMsg))
	for _, r := range rawUserMsg {
		switch {
		case r == '\u200B' || r == '\u200C' || r == '\u200D' || r == '\uFEFF' || r == '\u202E' || unicode.Is(unicode.Cf, r):
			// Hidden/bidi/format characters are suspicious — reject strictly.
			return false
		case unicode.IsControl(r):
			return false
		case r == '\n' || r == '\r' || r == '\t':
			return false
		case r == '!' || r == '?' || r == ',' || r == ';' || r == ':' || r == '"' || r == '\'' || r == '`' || r == '<' || r == '>' || r == '(' || r == ')' || r == '[' || r == ']' || r == '{' || r == '}':
			return false
		case unicode.IsDigit(r):
			return false
		case r == '.' || r == '।':
			// Reject sentence-splitting or trailing ellipsis/punctuation too for maximum strictness.
			return false
		case unicode.IsSpace(r):
			b.WriteRune(' ')
		case unicode.IsLetter(r) || unicode.IsMark(r):
			// Keep combining marks so Devanagari matras and chandrabindu stay intact.
			b.WriteRune(unicode.ToLower(r))
		default:
			return false
		}
	}
	normalized := strings.Join(strings.Fields(b.String()), " ")
	if normalized == "" {
		return false
	}
	_, ok := strictAffirmatives[normalized]
	return ok
}

// EvaluateApproval deterministically decides whether the raw user message approves
// the active PENDING preview. LLM output is never passed to this function (SEC-14).
func EvaluateApproval(rawUserMsg string, preview *PendingPreview, currentCartRev int, now time.Time) ApprovalDecision {
	if preview == nil || (preview.State != "PENDING" && preview.State != "APPROVED") {
		return DecisionRejectedNoPreview
	}
	if !preview.ExpiresAt.IsZero() && now.After(preview.ExpiresAt) {
		return DecisionRejectedExpired
	}
	if preview.CartRevision != currentCartRev {
		return DecisionRejectedCartChanged
	}
	if !IsStrictAffirmative(rawUserMsg) {
		return DecisionRejectedAmbiguous
	}
	isHighValue := preview.HighValue || preview.PayablePaise > HighValueThresholdPaise
	if isHighValue {
		if !preview.FirstApproved {
			return DecisionNeedsHighValueAck
		}
		return DecisionApprovedHighValue
	}
	return DecisionApproved
}

// IsHighValue reports whether a payable total strictly exceeds INR 2,000.00.
func IsHighValue(payableTotalPaise int64) bool {
	return payableTotalPaise > HighValueThresholdPaise
}

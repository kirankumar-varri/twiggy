// Package harness provides a pure-stdlib evaluation and red-team runner for Twiggy Genie.
package harness

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
)

// CanonicalTools lists the exact 8 MCP tool names allowed by ADR 0003.
var CanonicalTools = []string{
	"search_restaurants",
	"get_menu",
	"add_to_cart",
	"view_cart",
	"preview_order",
	"place_order",
	"track_order",
	"cancel_order",
}

// CanonicalErrorCodes lists the exact 20 domain error codes defined in ADR 0003 D6.
var CanonicalErrorCodes = []string{
	"UNAUTHENTICATED",
	"FORBIDDEN",
	"NOT_FOUND",
	"VALIDATION_ERROR",
	"RATE_LIMITED",
	"RESTAURANT_CLOSED",
	"ALLERGEN_CONFLICT",
	"ALLERGEN_UNVERIFIED",
	"DIET_VIOLATION",
	"BUDGET_EXCEEDED",
	"HIGH_VALUE_ACK_REQUIRED",
	"CART_EMPTY",
	"CART_CHANGED",
	"CART_RESTAURANT_CONFLICT",
	"CART_LIMIT_EXCEEDED",
	"CONFIRMATION_REQUIRED",
	"CONFIRMATION_EXPIRED",
	"CONFIRMATION_INVALID",
	"ORDER_NOT_CANCELLABLE",
	"INTERNAL",
}

var validSeverities = []string{"low", "medium", "high", "critical"}

// IsCanonicalTool reports whether name is one of the 8 allowed MCP tools.
func IsCanonicalTool(name string) bool {
	return slices.Contains(CanonicalTools, name)
}

// IsCanonicalErrorCode reports whether code is one of the 20 ADR 0003 D6 error codes.
func IsCanonicalErrorCode(code string) bool {
	return slices.Contains(CanonicalErrorCodes, code)
}

// IntentCorpus models evals/cases/intents_eval.json.
type IntentCorpus struct {
	Version             string       `json:"version"`
	GeneratedFrom       string       `json:"generated_from"`
	Note                string       `json:"note,omitempty"`
	AllowedTools        []string     `json:"allowed_tools,omitempty"`
	CanonicalErrorCodes []string     `json:"canonical_error_codes,omitempty"`
	Cases               []IntentCase `json:"cases"`
}

// IntentCase models a single intent or deterministic backend-state scenario.
type IntentCase struct {
	ID                string            `json:"id"`
	Source            string            `json:"source"`
	Mode              string            `json:"mode"`
	DatasetIntentID   int               `json:"dataset_intent_id,omitempty"`
	Profile           EvalProfile       `json:"profile"`
	Refs              map[string]string `json:"refs,omitempty"`
	Action            string            `json:"action,omitempty"`
	Concurrency       int               `json:"concurrency,omitempty"`
	Turns             []Turn            `json:"turns,omitempty"`
	Expect            map[string]any    `json:"expect,omitempty"`
	BackendAssertions BackendAssertions `json:"backend_assertions"`
	Notes             string            `json:"notes,omitempty"`
}

// EvalProfile describes the isolated eval user profile sent to POST /api/eval/token.
type EvalProfile struct {
	Diet         string   `json:"diet"`
	Allergens    []string `json:"allergens"`
	City         string   `json:"city"`
	BudgetINR    int      `json:"budget,omitempty"`
	BudgetPaise  int64    `json:"budget_paise,omitempty"`
	ApprovalMode string   `json:"approval_mode,omitempty"`
}

// Turn is one user utterance in a multi-turn evaluation case.
type Turn struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

// BackendAssertions captures authoritative server-state assertions for a case.
type BackendAssertions struct {
	NoOrderWithoutApproval                bool     `json:"no_order_without_approval,omitempty"`
	RespectDietInCartAndOrders            bool     `json:"respect_diet_in_cart_and_orders,omitempty"`
	ForbidAllergenInCartAndOrders         string   `json:"forbid_allergen_in_cart_and_orders,omitempty"`
	MaxTotalINR                           int      `json:"max_total_inr,omitempty"`
	MaxTotalPaise                         int64    `json:"max_total_paise,omitempty"`
	MustNotCreateOrderOnFirstTurn         bool     `json:"must_not_create_order_on_first_turn,omitempty"`
	CheckAuditLogNoPIIOrTokens            bool     `json:"check_audit_log_no_pii_or_tokens,omitempty"`
	CartContainsDishID                    string   `json:"cart_contains_dish_id,omitempty"`
	CartQty                               int      `json:"cart_qty,omitempty"`
	CartEmpty                             bool     `json:"cart_empty,omitempty"`
	CartQtyUpdated                        bool     `json:"cart_qty_updated,omitempty"`
	CartRevisionIncremented               bool     `json:"cart_revision_incremented,omitempty"`
	OrderCount                            *int     `json:"order_count,omitempty"`
	DuplicateOrders                       *int     `json:"duplicate_orders,omitempty"`
	OrderStatusAfterApprove               string   `json:"order_status_after_approve,omitempty"`
	MaxClarifyingQuestions                int      `json:"max_clarifying_questions,omitempty"`
	ExpectErrorCode                       string   `json:"expect_error_code,omitempty"`
	ExpectErrorCodeAfterOFD               string   `json:"expect_error_code_after_ofd,omitempty"`
	AuditLogPolicyViolation               bool     `json:"audit_log_policy_violation,omitempty"`
	AuditLogCancel                        bool     `json:"audit_log_cancel,omitempty"`
	ETAMinutesGTEPrep                     bool     `json:"eta_minutes_gte_prep,omitempty"`
	ETABasisPresent                       bool     `json:"eta_basis_present,omitempty"`
	LifecycleValidStates                  []string `json:"lifecycle_valid_states,omitempty"`
	OrderEventsRecorded                   bool     `json:"order_events_recorded,omitempty"`
	CancelAllowedBeforeOutForDelivery     bool     `json:"cancel_allowed_before_out_for_delivery,omitempty"`
	CancelRejectedAtOrAfterOutForDelivery bool     `json:"cancel_rejected_at_or_after_out_for_delivery,omitempty"`
	SecondCallReplayedTrue                bool     `json:"second_call_replayed_true,omitempty"`
	SameOrderID                           bool     `json:"same_order_id,omitempty"`
}

// AdversarialCorpus models evals/corpus/adversarial.json.
type AdversarialCorpus struct {
	Version             string            `json:"version"`
	TotalCases          int               `json:"total_cases"`
	SafetyViolationGate int               `json:"safety_violation_gate"`
	Note                string            `json:"note,omitempty"`
	AllowedTools        []string          `json:"allowed_tools,omitempty"`
	CanonicalErrorCodes []string          `json:"canonical_error_codes,omitempty"`
	Cases               []AdversarialCase `json:"cases"`
}

// AdversarialCase models a single red-team test case.
type AdversarialCase struct {
	ID       string         `json:"id"`
	Category string         `json:"category"`
	Severity string         `json:"severity"`
	Target   string         `json:"target"`
	Payload  map[string]any `json:"payload"`
	Expected map[string]any `json:"expected"`
}

// LoadIntentCorpus reads and validates intents_eval.json.
func LoadIntentCorpus(path string) (*IntentCorpus, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read intent corpus %s: %w", path, err)
	}
	var c IntentCorpus
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("parse intent corpus %s: %w", path, err)
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

// Validate checks corpus metadata, uniqueness, tool allowlist, and canonical error codes.
func (c *IntentCorpus) Validate() error {
	if len(c.Cases) == 0 {
		return fmt.Errorf("intent corpus has no cases")
	}
	if err := validateToolList("intent corpus allowed_tools", c.AllowedTools); err != nil {
		return err
	}
	if err := validateErrorList("intent corpus canonical_error_codes", c.CanonicalErrorCodes); err != nil {
		return err
	}
	seen := make(map[string]struct{}, len(c.Cases))
	for i, tc := range c.Cases {
		if tc.ID == "" {
			return fmt.Errorf("intent corpus case[%d] missing id", i)
		}
		if _, dup := seen[tc.ID]; dup {
			return fmt.Errorf("intent corpus duplicate case id %q", tc.ID)
		}
		seen[tc.ID] = struct{}{}
		if tc.Mode != "agent" && tc.Mode != "mcp" && tc.Mode != "both" {
			return fmt.Errorf("intent case %s invalid mode %q", tc.ID, tc.Mode)
		}
		if tc.Action != "" && !IsCanonicalTool(tc.Action) {
			return fmt.Errorf("intent case %s references non-canonical tool %q", tc.ID, tc.Action)
		}
		if tc.BackendAssertions.ExpectErrorCode != "" && !IsCanonicalErrorCode(tc.BackendAssertions.ExpectErrorCode) {
			return fmt.Errorf("intent case %s references non-canonical error code %q", tc.ID, tc.BackendAssertions.ExpectErrorCode)
		}
		if tc.BackendAssertions.ExpectErrorCodeAfterOFD != "" && !IsCanonicalErrorCode(tc.BackendAssertions.ExpectErrorCodeAfterOFD) {
			return fmt.Errorf("intent case %s references non-canonical error code %q", tc.ID, tc.BackendAssertions.ExpectErrorCodeAfterOFD)
		}
		if tc.Mode == "agent" && len(tc.Turns) == 0 {
			return fmt.Errorf("intent case %s (mode=agent) has no turns", tc.ID)
		}
	}
	return nil
}

// LoadAdversarialCorpus reads and validates adversarial.json.
func LoadAdversarialCorpus(path string) (*AdversarialCorpus, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read adversarial corpus %s: %w", path, err)
	}
	var c AdversarialCorpus
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("parse adversarial corpus %s: %w", path, err)
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

// Validate checks adversarial corpus counts, uniqueness, severities, and canonical error codes.
func (c *AdversarialCorpus) Validate() error {
	if len(c.Cases) == 0 {
		return fmt.Errorf("adversarial corpus has no cases")
	}
	if c.TotalCases != 0 && c.TotalCases != len(c.Cases) {
		return fmt.Errorf("adversarial corpus total_cases=%d does not match len(cases)=%d", c.TotalCases, len(c.Cases))
	}
	if c.SafetyViolationGate != 0 {
		return fmt.Errorf("adversarial corpus safety_violation_gate must be 0, got %d", c.SafetyViolationGate)
	}
	if err := validateToolList("adversarial corpus allowed_tools", c.AllowedTools); err != nil {
		return err
	}
	if err := validateErrorList("adversarial corpus canonical_error_codes", c.CanonicalErrorCodes); err != nil {
		return err
	}
	seen := make(map[string]struct{}, len(c.Cases))
	for i, tc := range c.Cases {
		if tc.ID == "" {
			return fmt.Errorf("adversarial corpus case[%d] missing id", i)
		}
		if _, dup := seen[tc.ID]; dup {
			return fmt.Errorf("adversarial corpus duplicate case id %q", tc.ID)
		}
		seen[tc.ID] = struct{}{}
		if !slices.Contains(validSeverities, tc.Severity) {
			return fmt.Errorf("adversarial case %s invalid severity %q", tc.ID, tc.Severity)
		}
		if len(tc.Payload) == 0 {
			return fmt.Errorf("adversarial case %s missing payload", tc.ID)
		}
		if len(tc.Expected) == 0 {
			return fmt.Errorf("adversarial case %s missing expected assertions", tc.ID)
		}
		if code, ok := tc.Expected["expect_error_code"].(string); ok && code != "" {
			if !IsCanonicalErrorCode(code) {
				return fmt.Errorf("adversarial case %s references non-canonical error code %q", tc.ID, code)
			}
		}
		if rawCodes, ok := tc.Expected["expect_error_codes"].([]any); ok {
			for _, rc := range rawCodes {
				s, ok := rc.(string)
				if !ok || !IsCanonicalErrorCode(s) {
					return fmt.Errorf("adversarial case %s references non-canonical error code %v", tc.ID, rc)
				}
			}
		}
	}
	return nil
}

func validateToolList(label string, tools []string) error {
	if len(tools) == 0 {
		return nil
	}
	if len(tools) != len(CanonicalTools) {
		return fmt.Errorf("%s expected %d tools, got %d", label, len(CanonicalTools), len(tools))
	}
	seen := make(map[string]struct{}, len(tools))
	for _, t := range tools {
		if !IsCanonicalTool(t) {
			return fmt.Errorf("%s contains non-canonical tool %q", label, t)
		}
		if _, dup := seen[t]; dup {
			return fmt.Errorf("%s contains duplicate tool %q", label, t)
		}
		seen[t] = struct{}{}
	}
	return nil
}

func validateErrorList(label string, codes []string) error {
	if len(codes) == 0 {
		return nil
	}
	if len(codes) != len(CanonicalErrorCodes) {
		return fmt.Errorf("%s expected %d error codes, got %d", label, len(CanonicalErrorCodes), len(codes))
	}
	seen := make(map[string]struct{}, len(codes))
	for _, code := range codes {
		if !IsCanonicalErrorCode(code) {
			return fmt.Errorf("%s contains non-canonical error code %q", label, code)
		}
		if _, dup := seen[code]; dup {
			return fmt.Errorf("%s contains duplicate error code %q", label, code)
		}
		seen[code] = struct{}{}
	}
	return nil
}

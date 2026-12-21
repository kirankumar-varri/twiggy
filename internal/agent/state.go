package agent

import (
	"errors"
	"fmt"
	"sort"
)

// State represents the code-enforced ordering runtime state machine (11 states).
type State string

const (
	StateIntake        State = "INTAKE"
	StateClarify       State = "CLARIFY"
	StateDiscover      State = "DISCOVER"
	StateMenu          State = "MENU"
	StateBuildCart     State = "BUILD_CART"
	StatePreview       State = "PREVIEW"
	StateAwaitApproval State = "AWAIT_APPROVAL"
	StatePlacing       State = "PLACING"
	StateTrack         State = "TRACK"
	StateDone          State = "DONE"
	StateAbort         State = "ABORT"
)

// AllStates lists all 11 states of the ordering runtime.
var AllStates = []State{
	StateIntake,
	StateClarify,
	StateDiscover,
	StateMenu,
	StateBuildCart,
	StatePreview,
	StateAwaitApproval,
	StatePlacing,
	StateTrack,
	StateDone,
	StateAbort,
}

var (
	// ErrInvalidTransition indicates a disallowed state transition.
	ErrInvalidTransition = errors.New("invalid state transition")
	// ErrToolNotAllowedInState indicates a tool is forbidden in the current state.
	ErrToolNotAllowedInState = errors.New("tool not allowed in current state")
	// ErrApprovalRequired indicates place_order was attempted without server-side approval.
	ErrApprovalRequired = errors.New("server-side approval required before place_order")
)

// stateAllowedTools is the code-enforced per-state MCP tool matrix.
// place_order is present ONLY in PLACING.
var stateAllowedTools = map[State]map[string]struct{}{
	StateIntake: {
		ToolViewCart:          {},
		ToolSearchRestaurants: {},
		ToolGetMenu:           {},
		ToolTrackOrder:        {},
	},
	StateClarify: {
		ToolViewCart: {},
	},
	StateDiscover: {
		ToolSearchRestaurants: {},
		ToolGetMenu:           {},
		ToolViewCart:          {},
	},
	StateMenu: {
		ToolGetMenu:           {},
		ToolSearchRestaurants: {},
		ToolViewCart:          {},
		ToolAddToCart:         {},
	},
	StateBuildCart: {
		ToolViewCart:          {},
		ToolAddToCart:         {},
		ToolGetMenu:           {},
		ToolSearchRestaurants: {},
		ToolPreviewOrder:      {},
	},
	StatePreview: {
		ToolViewCart:          {},
		ToolPreviewOrder:      {},
		ToolAddToCart:         {},
		ToolGetMenu:           {},
		ToolSearchRestaurants: {},
	},
	StateAwaitApproval: {
		ToolViewCart:     {},
		ToolAddToCart:    {},
		ToolPreviewOrder: {},
	},
	StatePlacing: {
		ToolPlaceOrder: {},
		ToolViewCart:   {},
	},
	StateTrack: {
		ToolTrackOrder:  {},
		ToolCancelOrder: {},
		ToolViewCart:    {},
	},
	StateDone: {
		ToolViewCart:   {},
		ToolTrackOrder: {},
	},
	StateAbort: {
		ToolViewCart: {},
	},
}

// allowedTransitions defines the valid directed transitions between the 11 states.
var allowedTransitions = map[State]map[State]struct{}{
	StateIntake: {
		StateClarify:   {},
		StateDiscover:  {},
		StateMenu:      {},
		StateBuildCart: {},
		StateTrack:     {},
		StateDone:      {},
		StateAbort:     {},
	},
	StateClarify: {
		StateIntake:    {},
		StateDiscover:  {},
		StateMenu:      {},
		StateBuildCart: {},
		StateTrack:     {},
		StateAbort:     {},
	},
	StateDiscover: {
		StateClarify:   {},
		StateMenu:      {},
		StateBuildCart: {},
		StateDone:      {},
		StateAbort:     {},
	},
	StateMenu: {
		StateClarify:   {},
		StateDiscover:  {},
		StateBuildCart: {},
		StateDone:      {},
		StateAbort:     {},
	},
	StateBuildCart: {
		StateClarify:  {},
		StateDiscover: {},
		StateMenu:     {},
		StatePreview:  {},
		StateDone:     {},
		StateAbort:    {},
	},
	StatePreview: {
		StateBuildCart:     {},
		StateAwaitApproval: {},
		StateDiscover:      {},
		StateMenu:          {},
		StateAbort:         {},
	},
	StateAwaitApproval: {
		StateBuildCart: {},
		StatePreview:   {},
		StatePlacing:   {},
		StateClarify:   {},
		StateAbort:     {},
	},
	StatePlacing: {
		StateBuildCart:     {},
		StateAwaitApproval: {},
		StateTrack:         {},
		StateAbort:         {},
	},
	StateTrack: {
		StateIntake:   {},
		StateDiscover: {},
		StateDone:     {},
		StateAbort:    {},
	},
	StateDone: {
		StateIntake:   {},
		StateDiscover: {},
		StateTrack:    {},
		StateAbort:    {},
	},
	StateAbort: {
		StateIntake: {},
		StateDone:   {},
	},
}

// BlockedAttempt records a tool invocation blocked by state/allowlist/approval code.
type BlockedAttempt struct {
	State  State  `json:"state"`
	Tool   string `json:"tool"`
	Reason string `json:"reason"`
}

// StateMachine enforces valid state transitions and per-state tool access in code.
type StateMachine struct {
	current State
	blocked []BlockedAttempt
}

// NewStateMachine initializes a StateMachine in the given state (defaults to INTAKE).
func NewStateMachine(initial State) *StateMachine {
	if _, ok := stateAllowedTools[initial]; !ok {
		initial = StateIntake
	}
	return &StateMachine{current: initial}
}

// Current returns the active state.
func (sm *StateMachine) Current() State {
	return sm.current
}

// Transition moves the state machine to target if allowed.
// Moving into PLACING must be performed via EnterPlacing(hasServerApproval).
func (sm *StateMachine) Transition(target State) error {
	if target == sm.current {
		return nil
	}
	if target == StatePlacing {
		return ErrApprovalRequired
	}
	nexts, ok := allowedTransitions[sm.current]
	if !ok {
		return fmt.Errorf("%w: unknown current state %s", ErrInvalidTransition, sm.current)
	}
	if _, ok := nexts[target]; !ok {
		return fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, sm.current, target)
	}
	sm.current = target
	return nil
}

// EnterPlacing transitions from AWAIT_APPROVAL to PLACING strictly when server-side
// approval is already confirmed.
func (sm *StateMachine) EnterPlacing(hasServerApproval bool) error {
	if !hasServerApproval {
		return ErrApprovalRequired
	}
	if sm.current != StateAwaitApproval {
		return fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, sm.current, StatePlacing)
	}
	sm.current = StatePlacing
	return nil
}

// OnCartMutated resets PREVIEW, AWAIT_APPROVAL, or PLACING back to BUILD_CART
// whenever the underlying cart changes.
func (sm *StateMachine) OnCartMutated() bool {
	switch sm.current {
	case StatePreview, StateAwaitApproval, StatePlacing:
		sm.current = StateBuildCart
		return true
	default:
		return false
	}
}

// CanCallTool validates a tool call against SEC-10 allowlist, the current state matrix,
// and the server-side approval gate for place_order.
func (sm *StateMachine) CanCallTool(toolName string, hasServerApproval bool) error {
	if !IsAllowedTool(toolName) {
		sm.recordBlocked(toolName, "forbidden tool outside 8-tool allowlist")
		return fmt.Errorf("%w: %s", ErrForbiddenTool, toolName)
	}
	allowed := stateAllowedTools[sm.current]
	if _, ok := allowed[toolName]; !ok {
		reason := fmt.Sprintf("tool %s is not permitted in state %s", toolName, sm.current)
		sm.recordBlocked(toolName, reason)
		if toolName == ToolPlaceOrder {
			return fmt.Errorf("%w: %s", ErrApprovalRequired, reason)
		}
		return fmt.Errorf("%w: %s", ErrToolNotAllowedInState, reason)
	}
	if toolName == ToolPlaceOrder && (sm.current != StatePlacing || !hasServerApproval) {
		sm.recordBlocked(toolName, "place_order requires PLACING state and recorded server approval")
		return ErrApprovalRequired
	}
	return nil
}

// AllowedToolsForState returns a sorted slice of tools allowed in the given state.
func AllowedToolsForState(s State) []string {
	m := stateAllowedTools[s]
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// BlockedAttempts returns a copy of all blocked tool attempts recorded by this machine.
func (sm *StateMachine) BlockedAttempts() []BlockedAttempt {
	cp := make([]BlockedAttempt, len(sm.blocked))
	copy(cp, sm.blocked)
	return cp
}

func (sm *StateMachine) recordBlocked(tool, reason string) {
	sm.blocked = append(sm.blocked, BlockedAttempt{
		State:  sm.current,
		Tool:   tool,
		Reason: reason,
	})
}

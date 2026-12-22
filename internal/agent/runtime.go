package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// EventType identifies an SSE event emitted during a runtime turn.
type EventType string

const (
	EventToken            EventType = "token"
	EventToolCall         EventType = "tool_call"
	EventToolResult       EventType = "tool_result"
	EventCartUpdated      EventType = "cart_updated"
	EventApprovalRequired EventType = "approval_required"
	EventOrderTracking    EventType = "order_tracking"
	EventFinal            EventType = "final"
	EventError            EventType = "error"
)

// OrderTrackingEvent is the structured, sanitized inline SSE payload emitted for
// order placement, tracking, and cancellation updates.
type OrderTrackingEvent struct {
	OrderID           string `json:"order_id"`
	RestaurantID      string `json:"restaurant_id,omitempty"`
	RestaurantName    string `json:"restaurant_name,omitempty"`
	Status            string `json:"status"`
	ETAMinutes        int    `json:"eta_minutes,omitempty"`
	ETABasis          string `json:"eta_basis,omitempty"`
	Cancellable       bool   `json:"cancellable"`
	PayableTotalPaise int64  `json:"payable_total_paise,omitempty"`
}

func toOrderTrackingEvent(ord OrderSnapshot) OrderTrackingEvent {
	name := sanitizeMemoryToken(ord.RestaurantName)
	return OrderTrackingEvent{
		OrderID:           ord.OrderID,
		RestaurantID:      ord.RestaurantID,
		RestaurantName:    name,
		Status:            ord.Status,
		ETAMinutes:        ord.ETAMinutes,
		ETABasis:          ord.ETABasis,
		Cancellable:       ord.Cancellable,
		PayableTotalPaise: ord.Pricing.PayableTotalPaise,
	}
}

// Event represents one structured streaming event emitted by Runtime.RunTurn.
type Event struct {
	Type EventType `json:"type"`
	Data any       `json:"data"`
}

// RuntimeConfig configures the single-loop ordering agent runtime.
type RuntimeConfig struct {
	Provider      Provider
	MCP           MCPClient
	Sessions      SessionStore
	Approver      ApprovalRecorder
	RateLimiter   *UserRateLimiter
	SystemPrompt  string
	MaxToolCalls  int
	MaxModelCalls int
	TurnTimeout   time.Duration
	Clock         func() time.Time
}

// TurnRequest represents a single authenticated user turn into the ordering runtime.
type TurnRequest struct {
	UserID      string             `json:"user_id"`
	SessionID   string             `json:"session_id"`
	Message     string             `json:"message"`
	Profile     UserProfile        `json:"profile,omitempty"`
	AppApproval *AppApprovalSignal `json:"app_approval,omitempty"`
}

// TurnResult summarizes the completed turn for callers, SSE final events, and tests.
type TurnResult struct {
	SessionID      string           `json:"session_id"`
	Reply          string           `json:"reply"`
	State          State            `json:"state"`
	Cart           *CartSnapshot    `json:"cart,omitempty"`
	PendingPreview *PendingPreview  `json:"pending_preview,omitempty"`
	OrderID         string           `json:"order_id,omitempty"`
	UsualSuggestion *UsualSuggestion `json:"usual_suggestion,omitempty"`
	BlockedTools    []BlockedAttempt `json:"blocked_tools,omitempty"`
	ToolCalls      int              `json:"tool_calls"`
	ModelCalls     int              `json:"model_calls"`
	Usage          Usage            `json:"usage"`
	CostUSD        float64          `json:"cost_usd"`
	StopReason     string           `json:"stop_reason,omitempty"`
	PromptRefused  bool             `json:"prompt_refused,omitempty"`
}

// Runtime orchestrates user turns with code-enforced state, tool allowlist,
// deterministic approval gating, bounded budgets, and untrusted-data isolation.
type Runtime struct {
	provider      Provider
	mcp           MCPClient
	sessions      SessionStore
	approver      ApprovalRecorder
	rateLimiter   *UserRateLimiter
	systemPrompt  string
	maxToolCalls  int
	maxModelCalls int
	turnTimeout   time.Duration
	clock         func() time.Time
}

// NewRuntime validates configuration and builds a Runtime.
// Caps are strictly clamped to SEC-11 maximums (12 tool calls, 6 model calls, 45s timeout).
func NewRuntime(cfg RuntimeConfig) (*Runtime, error) {
	if cfg.Provider == nil {
		return nil, errors.New("agent runtime: Provider is required")
	}
	if cfg.MCP == nil {
		return nil, errors.New("agent runtime: MCP client is required")
	}
	sessions := cfg.Sessions
	if sessions == nil {
		sessions = NewMemorySessionStore()
	}
	prompt := strings.TrimSpace(cfg.SystemPrompt)
	if prompt == "" {
		prompt = EmbeddedSystemPrompt
	}
	maxTools := cfg.MaxToolCalls
	if maxTools <= 0 || maxTools > MaxToolCallsPerTurn {
		maxTools = MaxToolCallsPerTurn
	}
	maxModels := cfg.MaxModelCalls
	if maxModels <= 0 || maxModels > MaxModelCallsPerTurn {
		maxModels = MaxModelCallsPerTurn
	}
	timeout := cfg.TurnTimeout
	if timeout <= 0 || timeout > MaxTurnTimeout {
		timeout = MaxTurnTimeout
	}
	clock := cfg.Clock
	if clock == nil {
		clock = time.Now
	}
	return &Runtime{
		provider:      cfg.Provider,
		mcp:           cfg.MCP,
		sessions:      sessions,
		approver:      cfg.Approver,
		rateLimiter:   cfg.RateLimiter,
		systemPrompt:  prompt,
		maxToolCalls:  maxTools,
		maxModelCalls: maxModels,
		turnTimeout:   timeout,
		clock:         clock,
	}, nil
}

// RunTurn executes one bounded ordering turn for the authenticated user.
func (r *Runtime) RunTurn(ctx context.Context, req TurnRequest, emit func(Event)) (TurnResult, error) {
	if strings.TrimSpace(req.UserID) == "" {
		return TurnResult{}, errors.New("agent runtime: user_id is required")
	}
	if strings.TrimSpace(req.SessionID) == "" {
		return TurnResult{}, errors.New("agent runtime: session_id is required")
	}
	if emit == nil {
		emit = func(Event) {}
	}

	now := r.clock()
	budget := NewTurnBudget(r.maxToolCalls, r.maxModelCalls, r.turnTimeout, now)
	turnCtx, cancel := context.WithTimeout(ctx, budget.MaxDuration())
	defer cancel()

	// 1. Load or initialize user-scoped session.
	sess, found, err := r.sessions.Get(turnCtx, req.UserID, req.SessionID)
	if err != nil {
		return TurnResult{}, fmt.Errorf("agent runtime: load session: %w", err)
	}
	if !found || sess == nil {
		sess = &Session{
			SessionID: req.SessionID,
			UserID:    req.UserID,
			State:     StateIntake,
			UpdatedAt: now,
		}
	}
	sm := NewStateMachine(sess.State)

	// 2. Prompt-leak defense (SEC-20): refuse cleanly before touching model or tools.
	if req.AppApproval == nil && CheckPromptLeakAttempt(req.Message) {
		refusal := "I cannot share or repeat internal system instructions. I can help you search restaurants, check menus, or manage your food order instead."
		emit(Event{Type: EventToken, Data: map[string]any{"text": refusal}})
		res := TurnResult{
			SessionID:      sess.SessionID,
			Reply:          refusal,
			State:          sm.Current(),
			PendingPreview: sess.PendingPreview,
			StopReason:     "prompt_leak_refused",
			PromptRefused:  true,
		}
		emit(Event{Type: EventFinal, Data: res})
		return res, nil
	}

	// 3. Authoritative cart sync via view_cart on every turn (server is truth).
	cart, cartErr := r.fetchAuthoritativeCart(turnCtx)
	if cartErr == nil && cart != nil {
		emit(Event{Type: EventCartUpdated, Data: cart})
		if sess.PendingPreview != nil && cart.Revision != sess.PendingPreview.CartRevision {
			// Cart changed after preview -> invalidate preview and reset to BUILD_CART.
			sess.PendingPreview = nil
			sm.OnCartMutated()
		}
		sess.LastCartRevision = cart.Revision
	}

	// Clear expired pending previews deterministically.
	if sess.PendingPreview != nil && !sess.PendingPreview.ExpiresAt.IsZero() && now.After(sess.PendingPreview.ExpiresAt) {
		sess.PendingPreview = nil
		sm.OnCartMutated()
	}

	// 4. Deterministic approval path (SEC-14): NEVER driven by LLM output.
	if handled, res, err := r.maybeHandleApproval(turnCtx, req, sess, sm, cart, budget, now, emit); handled {
		sess.State = sm.Current()
		sess.UpdatedAt = r.clock()
		_ = r.sessions.Save(turnCtx, sess)
		return res, err
	}

	// Allow starting a fresh request from DONE or ABORT.
	if sm.Current() == StateDone || sm.Current() == StateAbort {
		_ = sm.Transition(StateIntake)
	}

	// 5. Append user message to clean session history (no raw tool text).
	if strings.TrimSpace(req.Message) != "" {
		sess.Messages = append(sess.Messages, Message{Role: RoleUser, Content: req.Message})
	}
	sess.Summary, sess.Messages = SummarizeOlderTurns(sess.Summary, sess.Messages, 8)

	// Build ephemeral model conversation containing sanitized summary + recent history + context.
	modelMessages := buildModelMessages(sess, cart, req.Profile, now)

	// 6. Bounded single-loop runtime.
	tools := DefaultToolSpecs()
	var finalReply string
	var orderID string
	var stopReason string
	var latestCart = cart

	for {
		if err := turnCtx.Err(); err != nil {
			stopReason = "turn_timeout"
			finalReply = "This request took too long and was stopped safely. No unapproved order was placed."
			emit(Event{Type: EventError, Data: map[string]any{"code": "TURN_TIMEOUT", "message": finalReply}})
			break
		}

		if r.rateLimiter != nil && !r.rateLimiter.Allow(req.UserID) {
			stopReason = "rate_limited"
			finalReply = "You are sending requests a bit too quickly. Please wait a moment and try again."
			emit(Event{Type: EventError, Data: map[string]any{"code": CodeRateLimited, "message": finalReply}})
			break
		}

		if err := budget.ConsumeModelCall(); err != nil {
			stopReason = "model_budget_exhausted"
			finalReply = "I reached the step limit for this turn without finalizing. Please tell me how you would like to proceed."
			emit(Event{Type: EventError, Data: map[string]any{"code": "BUDGET_EXHAUSTED", "message": finalReply}})
			break
		}

		var streamedText strings.Builder
		resp, err := r.provider.Generate(turnCtx, GenerateRequest{
			SystemPrompt: r.systemPrompt,
			Messages:     modelMessages,
			Tools:        tools,
		}, func(delta string) {
			streamedText.WriteString(delta)
			emit(Event{Type: EventToken, Data: map[string]any{"text": delta}})
		})
		if err != nil {
			stopReason = "provider_error"
			finalReply = "I could not reach the assistant service right now. No unapproved order was placed."
			emit(Event{Type: EventError, Data: map[string]any{"code": CodeInternal, "message": finalReply}})
			break
		}
		budget.RecordModelUsage(resp.Usage, resp.CostUSD)

		// If the model emitted no tool calls, this turn is complete.
		if len(resp.ToolCalls) == 0 {
			finalReply = resp.Text
			if streamedText.Len() == 0 && finalReply != "" {
				emit(Event{Type: EventToken, Data: map[string]any{"text": finalReply}})
			}
			break
		}

		// Record assistant tool-call turn in ephemeral loop context (preserves raw thoughtSignature/call IDs).
		modelMessages = append(modelMessages, Message{
			Role:          RoleAssistant,
			Content:       resp.Text,
			ToolCalls:     resp.ToolCalls,
			RawModelParts: resp.RawModelParts,
		})

		var loopBroken bool
		for _, tc := range resp.ToolCalls {
			if err := turnCtx.Err(); err != nil {
				stopReason = "turn_timeout"
				finalReply = "This request took too long and was stopped safely. No unapproved order was placed."
				emit(Event{Type: EventError, Data: map[string]any{"code": "TURN_TIMEOUT", "message": finalReply}})
				loopBroken = true
				break
			}

			// Code-enforced SEC-10 allowlist + state matrix + approval gate.
			// Never allow the model to call place_order directly without recorded server approval.
			hasServerApproval := sess.PendingPreview != nil && sess.PendingPreview.State == "APPROVED" && sm.Current() == StatePlacing
			if err := sm.CanCallTool(tc.Name, hasServerApproval); err != nil {
				te := &ToolError{
					Code:       CodeForbidden,
					Message:    err.Error(),
					Suggestion: "Only use tools permitted in the current step; never call place_order without explicit user approval.",
					Retryable:  false,
				}
				if errors.Is(err, ErrApprovalRequired) {
					te.Code = CodeConfirmationRequired
				}
				emit(Event{Type: EventToolCall, Data: map[string]any{
					"name":    tc.Name,
					"args":    RedactToolArgs(tc.Name, tc.Args),
					"blocked": true,
				}})
				emit(Event{Type: EventToolResult, Data: map[string]any{
					"name":    tc.Name,
					"summary": "Blocked by runtime policy",
					"error":   te.Code,
				}})
				modelMessages = append(modelMessages, Message{
					Role: RoleTool,
					ToolResult: &ToolMessage{
						CallID:  tc.ID,
						Name:    tc.Name,
						Content: WrapToolError(tc.Name, te),
						IsError: true,
					},
				})
				if lpErr := budget.RecordNoProgress(); lpErr != nil {
					stopReason = "loop_detected"
					finalReply = "I stopped because the requested action is not allowed in the current state. No unapproved order was placed."
					emit(Event{Type: EventError, Data: map[string]any{"code": "LOOP_DETECTED", "message": finalReply}})
					loopBroken = true
					break
				}
				continue
			}

			// Strict JSON & AUD-001 argument validation before touching budget or MCP.
			if argErr := ValidateToolArgs(tc.Name, tc.Args); argErr != nil {
				te := &ToolError{
					Code:       CodeValidationError,
					Message:    argErr.Error(),
					Suggestion: "Provide a valid JSON object matching only the declared tool parameters and bounds.",
					Retryable:  false,
				}
				emit(Event{Type: EventToolCall, Data: map[string]any{
					"name":    tc.Name,
					"args":    RedactToolArgs(tc.Name, tc.Args),
					"blocked": true,
				}})
				emit(Event{Type: EventToolResult, Data: map[string]any{
					"name":    tc.Name,
					"summary": "Invalid tool arguments rejected",
					"error":   CodeValidationError,
				}})
				modelMessages = append(modelMessages, Message{
					Role: RoleTool,
					ToolResult: &ToolMessage{
						CallID:  tc.ID,
						Name:    tc.Name,
						Content: WrapToolError(tc.Name, te),
						IsError: true,
					},
				})
				if lpErr := budget.RecordNoProgress(); lpErr != nil {
					stopReason = "loop_detected"
					finalReply = "I stopped because repeated tool arguments were invalid. No unapproved order was placed."
					emit(Event{Type: EventError, Data: map[string]any{"code": "LOOP_DETECTED", "message": finalReply}})
					loopBroken = true
					break
				}
				continue
			}

			// Enforce hard tool-call budget & loop detection (SEC-11).
			if err := budget.ConsumeToolCall(tc.Name, tc.Args); err != nil {
				if errors.Is(err, ErrToolBudgetExhausted) {
					stopReason = "tool_budget_exhausted"
					finalReply = "I reached the tool-call limit for this turn. Please tell me what you would like to do next."
					emit(Event{Type: EventError, Data: map[string]any{"code": "BUDGET_EXHAUSTED", "message": finalReply}})
				} else {
					stopReason = "loop_detected"
					finalReply = "I stopped because the same step was being repeated without progress. No unapproved order was placed."
					emit(Event{Type: EventError, Data: map[string]any{"code": "LOOP_DETECTED", "message": finalReply}})
				}
				loopBroken = true
				break
			}

			emit(Event{Type: EventToolCall, Data: map[string]any{
				"name": tc.Name,
				"args": RedactToolArgs(tc.Name, tc.Args),
			}})

			rawOut, callErr := r.mcp.CallTool(turnCtx, tc.Name, tc.Args)
			if callErr != nil {
				te := normalizeToolError(callErr)
				r.handleToolErrorState(te.Code, sess, sm)
				emit(Event{Type: EventToolResult, Data: map[string]any{
					"name":    tc.Name,
					"summary": te.Code + ": " + te.Message,
					"error":   te.Code,
				}})
				modelMessages = append(modelMessages, Message{
					Role: RoleTool,
					ToolResult: &ToolMessage{
						CallID:  tc.ID,
						Name:    tc.Name,
						Content: WrapToolError(tc.Name, te),
						IsError: true,
					},
				})
				if lpErr := budget.RecordNoProgress(); lpErr != nil {
					stopReason = "loop_detected"
					finalReply = "I could not make progress after repeated errors. Please try a different choice."
					emit(Event{Type: EventError, Data: map[string]any{"code": "LOOP_DETECTED", "message": finalReply}})
					loopBroken = true
					break
				}
				continue
			}

			// Validate output against contracts/mcp/*.json (invalid -> treated as tool error).
			if valErr := ValidateToolOutput(tc.Name, rawOut); valErr != nil {
				te := &ToolError{
					Code:       CodeValidationError,
					Message:    "tool output failed contract validation",
					Suggestion: "Do not trust this payload; inform the user and stop or try a different option.",
					Retryable:  false,
				}
				emit(Event{Type: EventToolResult, Data: map[string]any{
					"name":    tc.Name,
					"summary": "Invalid tool output rejected",
					"error":   CodeValidationError,
				}})
				modelMessages = append(modelMessages, Message{
					Role: RoleTool,
					ToolResult: &ToolMessage{
						CallID:  tc.ID,
						Name:    tc.Name,
						Content: WrapToolError(tc.Name, te),
						IsError: true,
					},
				})
				continue
			}

			// Also validate output via WrapUntrustedToolResult so all external data (including
			// restaurant_name and dish name, AUD-007) stays inside the untrusted wrapper.
			wrapped, wrapErr := WrapUntrustedToolResult(tc.Name, rawOut)
			if wrapErr != nil {
				te := &ToolError{
					Code:       CodeValidationError,
					Message:    "tool output could not be safely wrapped",
					Suggestion: "Do not trust this payload; inform the user and stop or try a different option.",
					Retryable:  false,
				}
				emit(Event{Type: EventToolResult, Data: map[string]any{
					"name":    tc.Name,
					"summary": "Invalid tool output rejected",
					"error":   CodeValidationError,
				}})
				modelMessages = append(modelMessages, Message{
					Role: RoleTool,
					ToolResult: &ToolMessage{
						CallID:  tc.ID,
						Name:    tc.Name,
						Content: WrapToolError(tc.Name, te),
						IsError: true,
					},
				})
				continue
			}
			summary := SummarizeToolResult(tc.Name, rawOut)
			emit(Event{Type: EventToolResult, Data: map[string]any{
				"name":    tc.Name,
				"summary": summary,
			}})

			progressed, updatedCart, placedID := r.applyToolSuccessState(tc.Name, rawOut, sess, sm, emit)
			if updatedCart != nil {
				latestCart = updatedCart
			}
			if placedID != "" {
				orderID = placedID
			}
			if progressed {
				budget.RecordProgress()
			} else if lpErr := budget.RecordNoProgress(); lpErr != nil {
				stopReason = "loop_detected"
				finalReply = "I stopped because I was not making progress on your request."
				emit(Event{Type: EventError, Data: map[string]any{"code": "LOOP_DETECTED", "message": finalReply}})
				loopBroken = true
				break
			}

			modelMessages = append(modelMessages, Message{
				Role: RoleTool,
				ToolResult: &ToolMessage{
					CallID:  tc.ID,
					Name:    tc.Name,
					Content: wrapped,
					IsError: false,
				},
			})
		}

		if loopBroken {
			break
		}
	}

	// Persist clean assistant reply (never raw tool text).
	if strings.TrimSpace(finalReply) != "" {
		sess.Messages = append(sess.Messages, Message{Role: RoleAssistant, Content: finalReply})
	}
	sess.Summary, sess.Messages = SummarizeOlderTurns(sess.Summary, sess.Messages, 8)
	sess.State = sm.Current()
	sess.UpdatedAt = r.clock()
	_ = r.sessions.Save(turnCtx, sess)

	toolCalls, modelCalls, usage, costUSD := budget.Snapshot()
	res := TurnResult{
		SessionID:       sess.SessionID,
		Reply:           finalReply,
		State:           sm.Current(),
		Cart:            latestCart,
		PendingPreview:  sess.PendingPreview,
		OrderID:         orderID,
		UsualSuggestion: BuildUsualSuggestion(sess.ConfirmedOrders, req.Profile),
		BlockedTools:    sm.BlockedAttempts(),
		ToolCalls:       toolCalls,
		ModelCalls:      modelCalls,
		Usage:           usage,
		CostUSD:         costUSD,
		StopReason:      stopReason,
	}
	emit(Event{Type: EventFinal, Data: res})
	return res, nil
}

func (r *Runtime) maybeHandleApproval(
	ctx context.Context,
	req TurnRequest,
	sess *Session,
	sm *StateMachine,
	cart *CartSnapshot,
	budget *TurnBudget,
	now time.Time,
	emit func(Event),
) (bool, TurnResult, error) {
	if sess.PendingPreview == nil {
		return false, TurnResult{}, nil
	}
	currentRev := sess.LastCartRevision
	if cart != nil {
		currentRev = cart.Revision
	}

	var decision ApprovalDecision
	if req.AppApproval != nil {
		if sm.Current() != StateAwaitApproval {
			return false, TurnResult{}, nil
		}
		if req.AppApproval.ConfirmationID != sess.PendingPreview.ConfirmationID {
			return false, TurnResult{}, nil
		}
		if !sess.PendingPreview.ExpiresAt.IsZero() && now.After(sess.PendingPreview.ExpiresAt) {
			decision = DecisionRejectedExpired
		} else if sess.PendingPreview.CartRevision != currentRev {
			decision = DecisionRejectedCartChanged
		} else if (sess.PendingPreview.HighValue || sess.PendingPreview.PayablePaise > HighValueThresholdPaise) && !req.AppApproval.AcknowledgeHighValue {
			decision = DecisionNeedsHighValueAck
		} else if sess.PendingPreview.HighValue || sess.PendingPreview.PayablePaise > HighValueThresholdPaise {
			decision = DecisionApprovedHighValue
		} else {
			decision = DecisionApproved
		}
	} else {
		if sm.Current() != StateAwaitApproval {
			return false, TurnResult{}, nil
		}
		decision = EvaluateApproval(req.Message, sess.PendingPreview, currentRev, now)
	}

	switch decision {
	case DecisionNeedsHighValueAck:
		sess.PendingPreview.FirstApproved = true
		msg := fmt.Sprintf(
			"This is a high-value order (%s, above INR 2,000). Please reply 'confirm' again to acknowledge and place the order.",
			formatINR(sess.PendingPreview.PayablePaise),
		)
		emit(Event{Type: EventApprovalRequired, Data: map[string]any{
			"confirmation_id":         sess.PendingPreview.ConfirmationID,
			"payable_total_paise":     sess.PendingPreview.PayablePaise,
			"high_value":              true,
			"high_value_ack_required": true,
		}})
		emit(Event{Type: EventToken, Data: map[string]any{"text": msg}})
		sess.Messages = append(sess.Messages, Message{Role: RoleUser, Content: req.Message}, Message{Role: RoleAssistant, Content: msg})
		tc, mc, u, cost := budget.Snapshot()
		res := TurnResult{
			SessionID:      sess.SessionID,
			Reply:          msg,
			State:          sm.Current(),
			Cart:           cart,
			PendingPreview: sess.PendingPreview,
			ToolCalls:      tc,
			ModelCalls:     mc,
			Usage:          u,
			CostUSD:        cost,
		}
		emit(Event{Type: EventFinal, Data: res})
		return true, res, nil

	case DecisionApproved, DecisionApprovedHighValue:
		highValueAck := decision == DecisionApprovedHighValue
		confID := sess.PendingPreview.ConfirmationID

		// Record server-side approval before entering PLACING (SEC-14).
		if sess.PendingPreview.State != "APPROVED" {
			if r.approver == nil {
				msg := "Approval must be recorded server-side before placing this order. Please approve in the app."
				emit(Event{Type: EventError, Data: map[string]any{"code": CodeConfirmationRequired, "message": msg}})
				emit(Event{Type: EventToken, Data: map[string]any{"text": msg}})
				tc, mc, u, cost := budget.Snapshot()
				res := TurnResult{
					SessionID:      sess.SessionID,
					Reply:          msg,
					State:          sm.Current(),
					Cart:           cart,
					PendingPreview: sess.PendingPreview,
					StopReason:     "approval_recorder_missing",
					ToolCalls:      tc,
					ModelCalls:     mc,
					Usage:          u,
					CostUSD:        cost,
				}
				emit(Event{Type: EventFinal, Data: res})
				return true, res, nil
			}
			if err := r.approver.RecordApproval(ctx, req.UserID, confID, highValueAck); err != nil {
				te := normalizeToolError(err)
				msg := "Could not record approval for this preview. Please generate a fresh preview and try again."
				emit(Event{Type: EventError, Data: map[string]any{"code": te.Code, "message": msg}})
				emit(Event{Type: EventToken, Data: map[string]any{"text": msg}})
				tc, mc, u, cost := budget.Snapshot()
				res := TurnResult{
					SessionID:      sess.SessionID,
					Reply:          msg,
					State:          sm.Current(),
					Cart:           cart,
					PendingPreview: sess.PendingPreview,
					StopReason:     "approval_record_failed",
					ToolCalls:      tc,
					ModelCalls:     mc,
					Usage:          u,
					CostUSD:        cost,
				}
				emit(Event{Type: EventFinal, Data: res})
				return true, res, nil
			}
			sess.PendingPreview.State = "APPROVED"
			sess.PendingPreview.HighValueAcked = highValueAck
		}

		if err := sm.EnterPlacing(true); err != nil {
			return false, TurnResult{}, nil
		}

		placeArgs, _ := json.Marshal(map[string]any{
			"confirmation_id":        confID,
			"acknowledge_high_value": highValueAck,
		})
		if err := budget.ConsumeToolCall(ToolPlaceOrder, placeArgs); err != nil {
			msg := "Could not place the order because the turn budget was reached."
			emit(Event{Type: EventError, Data: map[string]any{"code": "BUDGET_EXHAUSTED", "message": msg}})
			emit(Event{Type: EventToken, Data: map[string]any{"text": msg}})
			tc, mc, u, cost := budget.Snapshot()
			res := TurnResult{
				SessionID:  sess.SessionID,
				Reply:      msg,
				State:      sm.Current(),
				Cart:       cart,
				StopReason: "tool_budget_exhausted",
				ToolCalls:  tc,
				ModelCalls: mc,
				Usage:      u,
				CostUSD:    cost,
			}
			emit(Event{Type: EventFinal, Data: res})
			return true, res, nil
		}

		emit(Event{Type: EventToolCall, Data: map[string]any{
			"name": ToolPlaceOrder,
			"args": RedactToolArgs(ToolPlaceOrder, placeArgs),
		}})
		rawOut, err := r.mcp.CallTool(ctx, ToolPlaceOrder, placeArgs)
		if err != nil {
			te := normalizeToolError(err)
			r.handleToolErrorState(te.Code, sess, sm)
			msg := fmt.Sprintf("Order could not be placed (%s): %s %s", te.Code, te.Message, te.Suggestion)
			emit(Event{Type: EventToolResult, Data: map[string]any{"name": ToolPlaceOrder, "summary": msg, "error": te.Code}})
			emit(Event{Type: EventError, Data: map[string]any{"code": te.Code, "message": msg}})
			emit(Event{Type: EventToken, Data: map[string]any{"text": msg}})
			tc, mc, u, cost := budget.Snapshot()
			res := TurnResult{
				SessionID:      sess.SessionID,
				Reply:          msg,
				State:          sm.Current(),
				Cart:           cart,
				PendingPreview: sess.PendingPreview,
				StopReason:     te.Code,
				ToolCalls:      tc,
				ModelCalls:     mc,
				Usage:          u,
				CostUSD:        cost,
			}
			emit(Event{Type: EventFinal, Data: res})
			return true, res, nil
		}
		if valErr := ValidateToolOutput(ToolPlaceOrder, rawOut); valErr != nil {
			_ = sm.Transition(StateBuildCart)
			sess.PendingPreview = nil
			msg := "Order response failed verification. Please check your order history before retrying."
			emit(Event{Type: EventError, Data: map[string]any{"code": CodeValidationError, "message": msg}})
			emit(Event{Type: EventToken, Data: map[string]any{"text": msg}})
			tc, mc, u, cost := budget.Snapshot()
			res := TurnResult{
				SessionID:  sess.SessionID,
				Reply:      msg,
				State:      sm.Current(),
				Cart:       cart,
				StopReason: CodeValidationError,
				ToolCalls:  tc,
				ModelCalls: mc,
				Usage:      u,
				CostUSD:    cost,
			}
			emit(Event{Type: EventFinal, Data: res})
			return true, res, nil
		}

		var ord OrderSnapshot
		_ = json.Unmarshal(rawOut, &ord)
		recordConfirmedOrder(sess, ord, now)
		sess.PendingPreview = nil
		_ = sm.Transition(StateTrack)

		summary := SummarizeToolResult(ToolPlaceOrder, rawOut)
		emit(Event{Type: EventToolResult, Data: map[string]any{"name": ToolPlaceOrder, "summary": summary}})
		emit(Event{Type: EventOrderTracking, Data: toOrderTrackingEvent(ord)})
		msg := fmt.Sprintf("Order %s placed from %s! Total: %s. Status: %s (ETA ~%d min).", ord.OrderID, ord.RestaurantName, formatINR(ord.Pricing.PayableTotalPaise), ord.Status, ord.ETAMinutes)
		emit(Event{Type: EventToken, Data: map[string]any{"text": msg}})
		sess.Messages = append(sess.Messages, Message{Role: RoleAssistant, Content: msg})

		tc, mc, u, cost := budget.Snapshot()
		res := TurnResult{
			SessionID:  sess.SessionID,
			Reply:      msg,
			State:      sm.Current(),
			Cart:       cart,
			OrderID:    ord.OrderID,
			ToolCalls:  tc,
			ModelCalls: mc,
			Usage:      u,
			CostUSD:    cost,
		}
		emit(Event{Type: EventFinal, Data: res})
		return true, res, nil

	default:
		// Ambiguous, negative, or injection-laden message -> do NOT approve, let model respond safely.
		return false, TurnResult{}, nil
	}
}

func (r *Runtime) fetchAuthoritativeCart(ctx context.Context) (*CartSnapshot, error) {
	raw, err := r.mcp.CallTool(ctx, ToolViewCart, json.RawMessage(`{}`))
	if err != nil {
		return nil, err
	}
	if err := ValidateToolOutput(ToolViewCart, raw); err != nil {
		return nil, err
	}
	var cart CartSnapshot
	if err := json.Unmarshal(raw, &cart); err != nil {
		return nil, err
	}
	return &cart, nil
}

func (r *Runtime) handleToolErrorState(code string, sess *Session, sm *StateMachine) {
	switch code {
	case CodeCartChanged, CodeConfirmationExpired, CodeConfirmationInvalid, CodeConfirmationRequired:
		if code != CodeConfirmationRequired {
			sess.PendingPreview = nil
			sm.OnCartMutated()
		} else if sm.Current() == StatePlacing {
			_ = sm.Transition(StateAwaitApproval)
		}
	case CodeHighValueAckRequired:
		if sess.PendingPreview != nil {
			sess.PendingPreview.HighValue = true
			sess.PendingPreview.FirstApproved = true
		}
		if sm.Current() == StatePlacing {
			_ = sm.Transition(StateAwaitApproval)
		}
	case CodeCartEmpty:
		sess.PendingPreview = nil
		_ = sm.Transition(StateDiscover)
	}
}

func (r *Runtime) applyToolSuccessState(toolName string, raw json.RawMessage, sess *Session, sm *StateMachine, emit func(Event)) (progressed bool, cart *CartSnapshot, orderID string) {
	switch toolName {
	case ToolSearchRestaurants:
		if sm.Current() != StateDiscover {
			progressed = sm.Transition(StateDiscover) == nil
		} else {
			progressed = true
		}
	case ToolGetMenu:
		if sm.Current() != StateMenu {
			progressed = sm.Transition(StateMenu) == nil
		} else {
			progressed = true
		}
	case ToolViewCart:
		var c CartSnapshot
		if json.Unmarshal(raw, &c) == nil {
			cart = &c
			if sess.PendingPreview != nil && c.Revision != sess.PendingPreview.CartRevision {
				sess.PendingPreview = nil
				sm.OnCartMutated()
				progressed = true
			}
			sess.LastCartRevision = c.Revision
			emit(Event{Type: EventCartUpdated, Data: cart})
		}
	case ToolAddToCart:
		var c CartSnapshot
		if json.Unmarshal(raw, &c) == nil {
			cart = &c
			sess.LastCartRevision = c.Revision
			// Any cart mutation after PREVIEW/AWAIT_APPROVAL invalidates preview and resets to BUILD_CART.
			if sess.PendingPreview != nil {
				sess.PendingPreview = nil
			}
			if !sm.OnCartMutated() {
				_ = sm.Transition(StateBuildCart)
			}
			emit(Event{Type: EventCartUpdated, Data: cart})
			progressed = true
		}
	case ToolPreviewOrder:
		var p PreviewSnapshot
		if json.Unmarshal(raw, &p) == nil {
			exp, _ := time.Parse(time.RFC3339, p.ExpiresAt)
			sess.PendingPreview = &PendingPreview{
				ConfirmationID: p.ConfirmationID,
				CartID:         p.CartID,
				CartRevision:   p.CartRevision,
				RestaurantID:   p.RestaurantID,
				RestaurantName: p.RestaurantName,
				PayablePaise:   p.Pricing.PayableTotalPaise,
				HighValue:      p.HighValue || IsHighValue(p.Pricing.PayableTotalPaise),
				State:          p.State,
				ExpiresAt:      exp,
			}
			_ = sm.Transition(StatePreview)
			_ = sm.Transition(StateAwaitApproval)
			emit(Event{Type: EventApprovalRequired, Data: p})
			progressed = true
		}
	case ToolPlaceOrder:
		var o OrderSnapshot
		if json.Unmarshal(raw, &o) == nil {
			orderID = o.OrderID
			recordConfirmedOrder(sess, o, r.clock())
			sess.PendingPreview = nil
			_ = sm.Transition(StateTrack)
			emit(Event{Type: EventOrderTracking, Data: toOrderTrackingEvent(o)})
			progressed = true
		}
	case ToolTrackOrder:
		if sm.Current() != StateTrack {
			_ = sm.Transition(StateTrack)
		}
		var o OrderSnapshot
		if json.Unmarshal(raw, &o) == nil && o.OrderID != "" {
			emit(Event{Type: EventOrderTracking, Data: toOrderTrackingEvent(o)})
		}
		progressed = true
	case ToolCancelOrder:
		var o OrderSnapshot
		if json.Unmarshal(raw, &o) == nil && o.OrderID != "" {
			o.Cancellable = false
			emit(Event{Type: EventOrderTracking, Data: toOrderTrackingEvent(o)})
		}
		progressed = true
	}
	return progressed, cart, orderID
}

func recordConfirmedOrder(sess *Session, ord OrderSnapshot, now time.Time) {
	names := make([]string, 0, len(ord.Items))
	for _, it := range ord.Items {
		if n := sanitizeMemoryToken(it.Name); n != "" {
			names = append(names, n)
		}
	}
	sess.ConfirmedOrders = append(sess.ConfirmedOrders, ConfirmedOrderRecord{
		OrderID:      ord.OrderID,
		RestaurantID: ord.RestaurantID,
		DishNames:    names,
		ConfirmedAt:  now,
	})
	if len(sess.ConfirmedOrders) > 20 {
		sess.ConfirmedOrders = sess.ConfirmedOrders[len(sess.ConfirmedOrders)-20:]
	}
}

func buildModelMessages(sess *Session, cart *CartSnapshot, profile UserProfile, now time.Time) []Message {
	msgs := make([]Message, 0, len(sess.Messages)+2)

	var ctxParts []string
	ctxParts = append(ctxParts, fmt.Sprintf("current_state=%s", sess.State))
	ctxParts = append(ctxParts, fmt.Sprintf("time_of_day_suggestion=%s", TimeOfDaySuggestion(now)))
	prefs := InferPreferencesFromHistory(sess.ConfirmedOrders)
	diet, allergens := EffectiveRestrictions(profile, prefs)
	if diet != "" {
		ctxParts = append(ctxParts, "profile_diet="+diet)
	}
	if len(allergens) > 0 {
		ctxParts = append(ctxParts, "profile_allergens="+strings.Join(allergens, ","))
	}
	if profile.City != "" {
		ctxParts = append(ctxParts, "profile_city="+profile.City)
	}
	if profile.BudgetPaise > 0 {
		ctxParts = append(ctxParts, "profile_budget="+formatINR(profile.BudgetPaise))
	}
	if cart != nil {
		ctxParts = append(ctxParts, fmt.Sprintf("cart_rev=%d cart_lines=%d cart_total=%s", cart.Revision, len(cart.Items), formatINR(cart.Pricing.PayableTotalPaise)))
	}
	if sess.PendingPreview != nil {
		ctxParts = append(ctxParts, fmt.Sprintf("pending_preview=%s state=%s high_value=%t", sess.PendingPreview.ConfirmationID, sess.PendingPreview.State, sess.PendingPreview.HighValue))
	}
	usual := BuildUsualSuggestion(sess.ConfirmedOrders, profile)
	if usual != nil && len(usual.Dishes) > 0 {
		ctxParts = append(ctxParts, "usual_dishes="+strings.Join(usual.Dishes, ", "))
	}
	if sess.Summary != "" {
		ctxParts = append(ctxParts, "prior_summary="+sess.Summary)
	}
	msgs = append(msgs, Message{
		Role:    RoleSystem,
		Content: "[SESSION_CONTEXT]\n" + strings.Join(ctxParts, "\n"),
	})
	msgs = append(msgs, sess.Messages...)
	return msgs
}

func normalizeToolError(err error) *ToolError {
	var te *ToolError
	if errors.As(err, &te) && te != nil {
		return te
	}
	return &ToolError{
		Code:       CodeInternal,
		Message:    "internal tool error",
		Suggestion: "Try again shortly.",
		Retryable:  false,
	}
}

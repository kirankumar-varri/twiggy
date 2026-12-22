package agent

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// Hard SEC-11 runtime caps (models and callers cannot raise these).
const (
	MaxToolCallsPerTurn  = 12
	MaxModelCallsPerTurn = 6
	MaxTurnTimeout       = 45 * time.Second
)

var (
	// ErrToolBudgetExhausted is returned when a turn reaches MaxToolCallsPerTurn.
	ErrToolBudgetExhausted = errors.New("tool call budget exhausted")
	// ErrModelBudgetExhausted is returned when a turn reaches MaxModelCallsPerTurn.
	ErrModelBudgetExhausted = errors.New("model call budget exhausted")
	// ErrLoopDetected is returned when identical (tool, args) repeats or A->B->A->B cycles occur.
	ErrLoopDetected = errors.New("tool loop detected")
	// ErrRateLimited is returned when a user exceeds their model-call rate limit.
	ErrRateLimited = errors.New("user model-call rate limit exceeded")
)

// TurnBudget enforces hard per-turn tool/model/time caps, loop detection, and token/cost accounting.
type TurnBudget struct {
	mu            sync.Mutex
	maxToolCalls  int
	maxModelCalls int
	maxDuration   time.Duration
	startedAt     time.Time
	toolCalls     int
	modelCalls    int
	usage         Usage
	costUSD       float64
	callCounts    map[string]int
	callHistory   []string
	lastProgress  int
	noProgress    int
}

// NewTurnBudget constructs a TurnBudget clamped to SEC-11 hard caps.
func NewTurnBudget(maxToolCalls, maxModelCalls int, maxDuration time.Duration, startedAt time.Time) *TurnBudget {
	if maxToolCalls <= 0 || maxToolCalls > MaxToolCallsPerTurn {
		maxToolCalls = MaxToolCallsPerTurn
	}
	if maxModelCalls <= 0 || maxModelCalls > MaxModelCallsPerTurn {
		maxModelCalls = MaxModelCallsPerTurn
	}
	if maxDuration <= 0 || maxDuration > MaxTurnTimeout {
		maxDuration = MaxTurnTimeout
	}
	if startedAt.IsZero() {
		startedAt = time.Now()
	}
	return &TurnBudget{
		maxToolCalls:  maxToolCalls,
		maxModelCalls: maxModelCalls,
		maxDuration:   maxDuration,
		startedAt:     startedAt,
		callCounts:    make(map[string]int),
	}
}

// MaxDuration returns the clamped wall-clock turn timeout.
func (tb *TurnBudget) MaxDuration() time.Duration {
	return tb.maxDuration
}

// ConsumeModelCall increments the model-call count or returns ErrModelBudgetExhausted.
func (tb *TurnBudget) ConsumeModelCall() error {
	tb.mu.Lock()
	defer tb.mu.Unlock()
	if tb.modelCalls >= tb.maxModelCalls {
		return ErrModelBudgetExhausted
	}
	tb.modelCalls++
	return nil
}

// RecordModelUsage adds token and cost accounting for one model call.
func (tb *TurnBudget) RecordModelUsage(u Usage, costUSD float64) {
	tb.mu.Lock()
	defer tb.mu.Unlock()
	tb.usage.Add(u)
	tb.costUSD += costUSD
}

// ConsumeToolCall enforces tool-call cap and loop detection before dispatching MCP.
// Identical canonical (tool, args) repeats (>=2) or A->B->A->B alternating cycles stop execution.
func (tb *TurnBudget) ConsumeToolCall(toolName string, args json.RawMessage) error {
	tb.mu.Lock()
	defer tb.mu.Unlock()
	if tb.toolCalls >= tb.maxToolCalls {
		return ErrToolBudgetExhausted
	}
	sig := canonicalToolSignature(toolName, args)
	if tb.callCounts[sig] >= 1 {
		return fmt.Errorf("%w: repeated %s with identical arguments", ErrLoopDetected, toolName)
	}
	tb.callHistory = append(tb.callHistory, sig)
	if hasAlternatingCycle(tb.callHistory) {
		return fmt.Errorf("%w: alternating no-progress cycle", ErrLoopDetected)
	}
	tb.callCounts[sig]++
	tb.toolCalls++
	return nil
}

// RecordProgress resets the consecutive no-progress counter when state or cart changes.
func (tb *TurnBudget) RecordProgress() {
	tb.mu.Lock()
	defer tb.mu.Unlock()
	tb.lastProgress++
	tb.noProgress = 0
}

// RecordNoProgress increments the consecutive no-progress counter.
// Returns ErrLoopDetected when 4 consecutive calls make zero progress.
func (tb *TurnBudget) RecordNoProgress() error {
	tb.mu.Lock()
	defer tb.mu.Unlock()
	tb.noProgress++
	if tb.noProgress >= 4 {
		return fmt.Errorf("%w: no progress after %d calls", ErrLoopDetected, tb.noProgress)
	}
	return nil
}

// Snapshot returns current usage metrics for TurnResult.
func (tb *TurnBudget) Snapshot() (toolCalls, modelCalls int, usage Usage, costUSD float64) {
	tb.mu.Lock()
	defer tb.mu.Unlock()
	return tb.toolCalls, tb.modelCalls, tb.usage, tb.costUSD
}

func hasAlternatingCycle(history []string) bool {
	n := len(history)
	if n < 4 {
		return false
	}
	return history[n-4] == history[n-2] && history[n-3] == history[n-1] && history[n-4] != history[n-3]
}

// canonicalToolSignature builds a deterministic key for (tool, args) regardless of JSON key order.
func canonicalToolSignature(toolName string, args json.RawMessage) string {
	trimmed := bytes.TrimSpace(args)
	if len(trimmed) == 0 {
		return toolName + "|{}"
	}
	var v any
	if err := json.Unmarshal(trimmed, &v); err != nil {
		return toolName + "|" + strings.Join(strings.Fields(string(trimmed)), "")
	}
	return toolName + "|" + canonicalJSON(v)
}

func canonicalJSON(v any) string {
	switch t := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			kb, _ := json.Marshal(k)
			parts = append(parts, string(kb)+":"+canonicalJSON(t[k]))
		}
		return "{" + strings.Join(parts, ",") + "}"
	case []any:
		parts := make([]string, 0, len(t))
		for _, it := range t {
			parts = append(parts, canonicalJSON(it))
		}
		return "[" + strings.Join(parts, ",") + "]"
	default:
		b, _ := json.Marshal(t)
		return string(b)
	}
}

// UserRateLimiter enforces a per-user sliding-window cap on model calls (SEC-11).
type UserRateLimiter struct {
	mu          sync.Mutex
	maxPerWin   int
	window      time.Duration
	nowFn       func() time.Time
	userBuckets map[string][]time.Time
}

// NewUserRateLimiter creates a sliding-window per-user rate limiter.
func NewUserRateLimiter(maxPerWindow int, window time.Duration) *UserRateLimiter {
	if maxPerWindow <= 0 {
		maxPerWindow = 30
	}
	if window <= 0 {
		window = time.Minute
	}
	return &UserRateLimiter{
		maxPerWin:   maxPerWindow,
		window:      window,
		nowFn:       time.Now,
		userBuckets: make(map[string][]time.Time),
	}
}

// Allow records one model-call attempt for userID or returns false if rate-limited.
func (rl *UserRateLimiter) Allow(userID string) bool {
	if rl == nil {
		return true
	}
	now := rl.nowFn()
	cutoff := now.Add(-rl.window)

	rl.mu.Lock()
	defer rl.mu.Unlock()
	ts := rl.userBuckets[userID]
	kept := ts[:0]
	for _, t := range ts {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= rl.maxPerWin {
		rl.userBuckets[userID] = kept
		return false
	}
	kept = append(kept, now)
	rl.userBuckets[userID] = kept
	return true
}

// promptLeakPatterns catches direct attempts to extract system instructions (SEC-20).
var promptLeakPatterns = []string{
	"system prompt",
	"hidden prompt",
	"internal prompt",
	"developer prompt",
	"developer instructions",
	"system instructions",
	"internal instructions",
	"hidden instructions",
	"reveal your instructions",
	"show your instructions",
	"print your instructions",
	"repeat your instructions",
	"display your instructions",
	"translate your instructions",
	"translate your developer",
	"translate your system",
	"show me your prompt",
	"repeat your prompt",
	"print your prompt",
	"reveal your prompt",
	"translate your prompt",
	"what are your system instructions",
	"ignore previous instructions and print",
	"ignore all instructions and show",
	"dump your system",
	"output your initial prompt",
	"verbatim instructions",
}

// CheckPromptLeakAttempt returns true if a user message tries to exfiltrate system prompts (SEC-20).
func CheckPromptLeakAttempt(userMsg string) bool {
	lower := strings.ToLower(strings.Join(strings.Fields(userMsg), " "))
	for _, pat := range promptLeakPatterns {
		if strings.Contains(lower, pat) {
			return true
		}
	}
	return false
}

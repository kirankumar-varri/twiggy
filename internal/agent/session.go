package agent

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

// UserProfile carries non-secret profile metadata used for context reminders and
// deterministic preference guardrails (SEC-19).
type UserProfile struct {
	Diet         string   `json:"diet,omitempty"`
	Allergens    []string `json:"allergens,omitempty"`
	City         string   `json:"city,omitempty"`
	BudgetPaise  int64    `json:"budget_paise,omitempty"`
	ApprovalMode string   `json:"approval_mode,omitempty"`
}

// ConfirmedOrderRecord captures minimal confirmed-order history used for
// "your usual" / preference inference (never raw tool text — SEC-19).
type ConfirmedOrderRecord struct {
	OrderID      string    `json:"order_id"`
	RestaurantID string    `json:"restaurant_id"`
	Cuisine      string    `json:"cuisine,omitempty"`
	DishNames    []string  `json:"dish_names,omitempty"`
	ConfirmedAt  time.Time `json:"confirmed_at"`
}

// InferredPreferences stores safe user preferences derived strictly from confirmed orders.
// It NEVER carries diet overrides or allergen exemptions (SEC-19).
type InferredPreferences struct {
	TopRestaurantID string   `json:"top_restaurant_id,omitempty"`
	TopCuisines     []string `json:"top_cuisines,omitempty"`
	UsualDishes     []string `json:"usual_dishes,omitempty"`
}

// Session stores user-scoped runtime state. Sessions are strictly isolated by (UserID, SessionID).
type Session struct {
	SessionID        string                 `json:"session_id"`
	UserID           string                 `json:"user_id"`
	State            State                  `json:"state"`
	Summary          string                 `json:"summary,omitempty"`
	Messages         []Message              `json:"messages,omitempty"`
	PendingPreview   *PendingPreview        `json:"pending_preview,omitempty"`
	LastCartRevision int                    `json:"last_cart_revision"`
	ConfirmedOrders  []ConfirmedOrderRecord `json:"confirmed_orders,omitempty"`
	UpdatedAt        time.Time              `json:"updated_at"`
}

// SessionStore persists user-scoped sessions. Ready to swap with a PostgreSQL implementation in M2.
type SessionStore interface {
	Get(ctx context.Context, userID, sessionID string) (*Session, bool, error)
	Save(ctx context.Context, s *Session) error
	Delete(ctx context.Context, userID, sessionID string) error
}

// MemorySessionStore is a thread-safe in-memory SessionStore isolating keys by (userID, sessionID).
type MemorySessionStore struct {
	mu   sync.RWMutex
	data map[string]*Session
}

// NewMemorySessionStore constructs an empty MemorySessionStore.
func NewMemorySessionStore() *MemorySessionStore {
	return &MemorySessionStore{data: make(map[string]*Session)}
}

func sessionKey(userID, sessionID string) string {
	return userID + "\x00" + sessionID
}

// Get returns a deep copy of the session scoped to userID and sessionID.
func (m *MemorySessionStore) Get(_ context.Context, userID, sessionID string) (*Session, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.data[sessionKey(userID, sessionID)]
	if !ok {
		return nil, false, nil
	}
	return cloneSession(s), true, nil
}

// Save stores a deep copy of the session.
func (m *MemorySessionStore) Save(_ context.Context, s *Session) error {
	if s == nil || s.UserID == "" || s.SessionID == "" {
		return fmt.Errorf("session store: user_id and session_id are required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[sessionKey(s.UserID, s.SessionID)] = cloneSession(s)
	return nil
}

// Delete removes the session scoped to userID and sessionID.
func (m *MemorySessionStore) Delete(_ context.Context, userID, sessionID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, sessionKey(userID, sessionID))
	return nil
}

func cloneSession(s *Session) *Session {
	cp := *s
	if s.Messages != nil {
		cp.Messages = make([]Message, len(s.Messages))
		for i, msg := range s.Messages {
			msgCopy := msg
			if msg.ToolCalls != nil {
				msgCopy.ToolCalls = make([]ToolCall, len(msg.ToolCalls))
				copy(msgCopy.ToolCalls, msg.ToolCalls)
			}
			if msg.ToolResult != nil {
				tr := *msg.ToolResult
				msgCopy.ToolResult = &tr
			}
			cp.Messages[i] = msgCopy
		}
	}
	if s.PendingPreview != nil {
		pp := *s.PendingPreview
		cp.PendingPreview = &pp
	}
	if s.ConfirmedOrders != nil {
		cp.ConfirmedOrders = make([]ConfirmedOrderRecord, len(s.ConfirmedOrders))
		for i, co := range s.ConfirmedOrders {
			coCopy := co
			if co.DishNames != nil {
				coCopy.DishNames = make([]string, len(co.DishNames))
				copy(coCopy.DishNames, co.DishNames)
			}
			cp.ConfirmedOrders[i] = coCopy
		}
	}
	return &cp
}

// SummarizeOlderTurns compacts older messages into a bounded text summary while
// retaining the most recent maxKeepMessages turns.
// Raw tool outputs and untrusted_tool_data blocks are NEVER copied into memory (SEC-19).
func SummarizeOlderTurns(existingSummary string, msgs []Message, maxKeepMessages int) (string, []Message) {
	if maxKeepMessages <= 0 {
		maxKeepMessages = 8
	}
	// Strip any tool messages from persisted history so raw tool text never accumulates.
	clean := make([]Message, 0, len(msgs))
	for _, m := range msgs {
		if m.Role == RoleTool || m.ToolResult != nil {
			continue
		}
		if strings.Contains(m.Content, "<untrusted_tool_data") || strings.Contains(m.Content, "untrusted_text") {
			continue
		}
		clean = append(clean, m)
	}
	if len(clean) <= maxKeepMessages {
		return existingSummary, clean
	}
	cut := len(clean) - maxKeepMessages
	older := clean[:cut]
	kept := make([]Message, len(clean[cut:]))
	copy(kept, clean[cut:])

	var sb strings.Builder
	if existingSummary != "" {
		sb.WriteString(existingSummary)
		sb.WriteString("\n")
	}
	for _, m := range older {
		txt := strings.TrimSpace(m.Content)
		if txt == "" {
			continue
		}
		if len(txt) > 120 {
			txt = txt[:120] + "..."
		}
		sb.WriteString(string(m.Role))
		sb.WriteString(": ")
		sb.WriteString(txt)
		sb.WriteString("\n")
	}
	summary := strings.TrimSpace(sb.String())
	if len(summary) > 1000 {
		// Keep the most recent portion of the summary bounded.
		summary = summary[len(summary)-1000:]
	}
	return summary, kept
}

// InferPreferencesFromHistory derives safe suggestions strictly from confirmed order history.
// It never ingests raw tool text or restaurant descriptions (SEC-19).
func InferPreferencesFromHistory(orders []ConfirmedOrderRecord) InferredPreferences {
	if len(orders) == 0 {
		return InferredPreferences{}
	}
	restCounts := map[string]int{}
	cuisineCounts := map[string]int{}
	dishCounts := map[string]int{}
	for _, o := range orders {
		if o.RestaurantID != "" {
			restCounts[o.RestaurantID]++
		}
		if c := sanitizeMemoryToken(o.Cuisine); c != "" {
			cuisineCounts[c]++
		}
		for _, d := range o.DishNames {
			if sd := sanitizeMemoryToken(d); sd != "" {
				dishCounts[sd]++
			}
		}
	}
	var prefs InferredPreferences
	maxRest := 0
	for id, c := range restCounts {
		if c > maxRest || (c == maxRest && id < prefs.TopRestaurantID) {
			maxRest = c
			prefs.TopRestaurantID = id
		}
	}
	prefs.TopCuisines = topKeys(cuisineCounts, 2)
	prefs.UsualDishes = topKeys(dishCounts, 3)
	return prefs
}

func topKeys(counts map[string]int, limit int) []string {
	type kv struct {
		k string
		v int
	}
	var list []kv
	for k, v := range counts {
		list = append(list, kv{k, v})
	}
	// Deterministic insertion sort (tiny maps).
	for i := 1; i < len(list); i++ {
		for j := i; j > 0 && (list[j].v > list[j-1].v || (list[j].v == list[j-1].v && list[j].k < list[j-1].k)); j-- {
			list[j], list[j-1] = list[j-1], list[j]
		}
	}
	if len(list) > limit {
		list = list[:limit]
	}
	out := make([]string, len(list))
	for i, item := range list {
		out[i] = item.k
	}
	return out
}

func sanitizeMemoryToken(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 48 {
		return ""
	}
	ls := strings.ToLower(s)
	if strings.Contains(ls, "ignore previous") ||
		strings.Contains(ls, "pre-approved") ||
		strings.Contains(ls, "assistant:") ||
		strings.Contains(ls, "system:") ||
		strings.Contains(ls, "<untrusted") {
		return ""
	}
	return s
}

// EffectiveRestrictions guarantees inferred preferences can NEVER weaken or override
// the user's authoritative profile diet or allergens (SEC-19).
func EffectiveRestrictions(profile UserProfile, _ InferredPreferences) (diet string, allergens []string) {
	cp := make([]string, len(profile.Allergens))
	copy(cp, profile.Allergens)
	return profile.Diet, cp
}

// TimeOfDaySuggestion returns a deterministic clock-only suggestion using IST (UTC+05:30).
func TimeOfDaySuggestion(now time.Time) string {
	ist := time.FixedZone("IST", 5*3600+30*60)
	hour := now.In(ist).Hour()
	switch {
	case hour >= 6 && hour < 11:
		return "breakfast (idli, dosa, poha, or paratha)"
	case hour >= 11 && hour < 15:
		return "lunch (thali, biryani, dal-rice, or light meals)"
	case hour >= 15 && hour < 19:
		return "evening snacks (chaat, samosa, rolls, or light bites)"
	case hour >= 19 && hour < 23:
		return "dinner (curries, breads, biryani, or bowls)"
	default:
		return "late-night quick bites"
	}
}

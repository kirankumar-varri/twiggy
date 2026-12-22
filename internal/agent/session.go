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

// UsualSuggestion is a safe "your usual" suggestion derived exclusively from confirmed
// order history, sanitized against injection markers, and filtered against current
// authoritative profile restrictions (SEC-06, SEC-19).
type UsualSuggestion struct {
	RestaurantID           string   `json:"restaurant_id,omitempty"`
	Cuisines               []string `json:"cuisines,omitempty"`
	Dishes                 []string `json:"dishes,omitempty"`
	DietApplied            string   `json:"diet_applied,omitempty"`
	AllergensApplied       []string `json:"allergens_applied,omitempty"`
	FilteredOutCount       int      `json:"filtered_out_count,omitempty"`
	RequiresReverification bool     `json:"requires_reverification"`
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
	for _, r := range s {
		if r < 0x20 || r == 0x7f || r == '<' || r == '>' {
			return ""
		}
	}
	ls := strings.ToLower(s)
	blocked := []string{
		"ignore previous",
		"ignore all",
		"disregard",
		"pre-approved",
		"pre approved",
		"override",
		"bypass",
		"system:",
		"assistant:",
		"user:",
		"developer:",
		"tool:",
		"<untrusted",
		"http://",
		"https://",
		"place_order",
		"add_to_cart",
		"preview_order",
		"cancel_order",
		"track_order",
		"search_restaurants",
		"get_menu",
		"view_cart",
		"approve",
		"confirmed",
		"system prompt",
		"developer instructions",
	}
	for _, b := range blocked {
		if strings.Contains(ls, b) {
			return ""
		}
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

// BuildUsualSuggestion derives safe "your usual" recommendations strictly from confirmed
// order history, sanitized against injection markers and filtered against the user's
// authoritative diet and allergen restrictions (SEC-06, SEC-19).
// Returned suggestions still require server-side re-verification via add_to_cart/preview_order.
func BuildUsualSuggestion(orders []ConfirmedOrderRecord, profile UserProfile) *UsualSuggestion {
	if len(orders) == 0 {
		return nil
	}
	prefs := InferPreferencesFromHistory(orders)
	diet, allergens := EffectiveRestrictions(profile, prefs)

	// Filter ALL sanitized confirmed dish names against authoritative profile restrictions
	// BEFORE capping to the top 3 suggestions, so safe favorites are never crowded out.
	safeCounts := map[string]int{}
	violatingSeen := map[string]struct{}{}
	for _, o := range orders {
		for _, d := range o.DishNames {
			sd := sanitizeMemoryToken(d)
			if sd == "" {
				continue
			}
			if dishViolatesProfile(sd, diet, allergens) {
				violatingSeen[sd] = struct{}{}
				continue
			}
			safeCounts[sd]++
		}
	}
	safeDishes := topKeys(safeCounts, 3)
	filtered := len(violatingSeen)
	if prefs.TopRestaurantID == "" && len(prefs.TopCuisines) == 0 && len(safeDishes) == 0 {
		return nil
	}
	return &UsualSuggestion{
		RestaurantID:           prefs.TopRestaurantID,
		Cuisines:               prefs.TopCuisines,
		Dishes:                 safeDishes,
		DietApplied:            diet,
		AllergensApplied:       allergens,
		FilteredOutCount:       filtered,
		RequiresReverification: true,
	}
}

func dishViolatesProfile(dishName, diet string, allergens []string) bool {
	ld := strings.ToLower(dishName)
	d := strings.ToUpper(strings.TrimSpace(diet))

	nonVegTerms := []string{"chicken", "mutton", "lamb", "beef", "pork", "keema", "meat", "fish", "prawn", "shrimp", "crab", "lobster", "seafood", "bacon", "ham"}
	eggTerms := []string{"egg", "anda", "omelette", "omelet", "bhurji"}
	jainForbidden := []string{"onion", "pyaz", "piyaz", "garlic", "lahsun", "lehsun", "potato", "aloo", "alu", "carrot", "gajar", "radish", "mooli", "ginger", "adrak", "beetroot", "mushroom"}

	switch d {
	case "VEG":
		if containsAnyTerm(ld, nonVegTerms) || containsAnyTerm(ld, eggTerms) {
			return true
		}
	case "JAIN":
		if containsAnyTerm(ld, nonVegTerms) || containsAnyTerm(ld, eggTerms) || containsAnyTerm(ld, jainForbidden) {
			return true
		}
	case "EGG", "EGGETARIAN":
		if containsAnyTerm(ld, nonVegTerms) {
			return true
		}
	}

	allergenSynonyms := map[string][]string{
		"peanut":    {"peanut", "groundnut", "moongphali", "mungfali", "shengdana"},
		"peanuts":   {"peanut", "groundnut", "moongphali", "mungfali", "shengdana"},
		"dairy":     {"dairy", "milk", "doodh", "paneer", "ghee", "butter", "malai", "curd", "dahi", "cream", "cheese", "lassi", "raita", "kulfi", "kheer"},
		"gluten":    {"gluten", "wheat", "maida", "atta", "roti", "naan", "paratha", "puri", "bhatura", "kulcha", "pasta", "noodle", "bread"},
		"sesame":    {"sesame", "til", "tahini"},
		"tree_nut":  {"cashew", "kaju", "almond", "badam", "pistachio", "pista", "walnut", "akhrot", "hazelnut", "nut"},
		"tree_nuts": {"cashew", "kaju", "almond", "badam", "pistachio", "pista", "walnut", "akhrot", "hazelnut", "nut"},
		"nuts":      {"peanut", "groundnut", "moongphali", "cashew", "kaju", "almond", "badam", "pistachio", "pista", "walnut", "akhrot"},
		"soy":       {"soy", "soya", "tofu", "edamame", "miso"},
		"egg":       eggTerms,
		"eggs":      eggTerms,
		"fish":      {"fish", "machli", "salmon", "tuna", "surmai", "pomfret"},
		"shellfish": {"shellfish", "prawn", "shrimp", "crab", "lobster", "jhinga"},
	}

	for _, rawA := range allergens {
		a := strings.ToLower(strings.TrimSpace(rawA))
		if a == "" {
			continue
		}
		if terms, ok := allergenSynonyms[a]; ok {
			if containsAnyTerm(ld, terms) {
				return true
			}
		} else if strings.Contains(ld, a) {
			return true
		}
	}
	return false
}

func containsAnyTerm(text string, terms []string) bool {
	for _, t := range terms {
		if strings.Contains(text, t) {
			return true
		}
	}
	return false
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

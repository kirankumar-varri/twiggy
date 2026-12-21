package commerce

import (
	"crypto/rand"
	"encoding/hex"
	"sort"
	"sync"
	"time"

	"github.com/kirankumar-varri/twiggy/internal/domain"
)

type cartLine struct {
	dishID   string
	quantity int
}

type storedCart struct {
	cartID       string
	userID       string
	restaurantID string
	revision     int
	items        map[string]cartLine
}

// MemoryStore is a thread-safe in-memory repository for catalog, profiles, carts, orders, findings, and audits.
// Live PostgreSQL wiring swaps this with a pgx implementation behind the same commerce operations.
type MemoryStore struct {
	mu          sync.RWMutex
	restaurants map[string]domain.Restaurant
	dishes      map[string]domain.Dish
	dishesByR   map[string][]string
	users       map[string]domain.User
	addresses   map[string]map[string]domain.Address // userID -> addrID -> Address
	carts       map[string]*storedCart               // userID -> cart
	orders      map[string]*domain.Order
	ordersByU   map[string][]string
	findings    map[string]domain.IngestFinding
	audits      []domain.AuditEntry
}

// NewMemoryStore constructs an empty in-memory commerce store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		restaurants: make(map[string]domain.Restaurant),
		dishes:      make(map[string]domain.Dish),
		dishesByR:   make(map[string][]string),
		users:       make(map[string]domain.User),
		addresses:   make(map[string]map[string]domain.Address),
		carts:       make(map[string]*storedCart),
		orders:      make(map[string]*domain.Order),
		ordersByU:   make(map[string][]string),
		findings:    make(map[string]domain.IngestFinding),
	}
}

// UpsertRestaurant idempotently inserts or updates a restaurant.
func (s *MemoryStore) UpsertRestaurant(r domain.Restaurant) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.restaurants[r.ID] = r
}

// UpsertDish idempotently inserts or updates a dish and its restaurant index.
func (s *MemoryStore) UpsertDish(d domain.Dish) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d.Allergens = append([]string(nil), d.Allergens...)
	d.MayContain = append([]string(nil), d.MayContain...)
	_, existed := s.dishes[d.ID]
	s.dishes[d.ID] = d
	if !existed {
		s.dishesByR[d.RestaurantID] = append(s.dishesByR[d.RestaurantID], d.ID)
		sort.Strings(s.dishesByR[d.RestaurantID])
	}
}

// UpsertIngestFinding idempotently records a quarantined untrusted-text finding.
func (s *MemoryStore) UpsertIngestFinding(f domain.IngestFinding) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := f.EntityType + "|" + f.EntityID + "|" + f.Field + "|" + f.Rule
	f.ID = key
	s.findings[key] = f
}

// IngestFindings returns all quarantined ingest findings sorted by ID.
func (s *MemoryStore) IngestFindings() []domain.IngestFinding {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.IngestFinding, 0, len(s.findings))
	for _, f := range s.findings {
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// RestaurantCount returns the number of loaded restaurants.
func (s *MemoryStore) RestaurantCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.restaurants)
}

// DishCount returns the number of loaded dishes.
func (s *MemoryStore) DishCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.dishes)
}

// GetRestaurant returns a restaurant by ID.
func (s *MemoryStore) GetRestaurant(id string) (domain.Restaurant, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.restaurants[id]
	return r, ok
}

// UpsertUser stores or replaces a user profile.
func (s *MemoryStore) UpsertUser(u domain.User) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u.Allergens = append([]string(nil), u.Allergens...)
	if u.BudgetPaise != nil {
		b := *u.BudgetPaise
		u.BudgetPaise = &b
	}
	s.users[u.ID] = u
}

// GetUser returns a user profile by ID.
func (s *MemoryStore) GetUser(id string) (domain.User, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	u, ok := s.users[id]
	if !ok {
		return domain.User{}, false
	}
	u.Allergens = append([]string(nil), u.Allergens...)
	if u.BudgetPaise != nil {
		b := *u.BudgetPaise
		u.BudgetPaise = &b
	}
	return u, true
}

// RecordAudit appends a redacted audit log entry (satisfies auth.AuditSink & approval.AuditSink).
func (s *MemoryStore) RecordAudit(entry domain.AuditEntry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if entry.ID == "" {
		entry.ID = newID("aud_")
	}
	if entry.OccurredAt.IsZero() {
		entry.OccurredAt = time.Now().UTC()
	}
	s.audits = append(s.audits, entry)
}

// AuditLogs returns a copy of all recorded audit entries.
func (s *MemoryStore) AuditLogs() []domain.AuditEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.AuditEntry, len(s.audits))
	copy(out, s.audits)
	return out
}

func (s *MemoryStore) getOrCreateCartLocked(userID string) *storedCart {
	c, ok := s.carts[userID]
	if !ok {
		c = &storedCart{
			cartID: newID("cart_"),
			userID: userID,
			items:  make(map[string]cartLine),
		}
		s.carts[userID] = c
	}
	return c
}

func (s *MemoryStore) defaultAddressLocked(userID string) *domain.Address {
	addrs := s.addresses[userID]
	if len(addrs) == 0 {
		return nil
	}
	var fallback *domain.Address
	for _, a := range addrs {
		cp := a
		if a.IsDefault {
			return &cp
		}
		if fallback == nil {
			fallback = &cp
		}
	}
	return fallback
}

func newID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

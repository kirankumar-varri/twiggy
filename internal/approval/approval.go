package approval

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"sync"
	"time"

	"github.com/kirankumar-varri/twiggy/internal/auth"
	"github.com/kirankumar-varri/twiggy/internal/domain"
)

const (
	// PreviewTTL is the single-use confirmation lifetime defined in ADR 0003 / SECURITY_CHECKLIST.
	PreviewTTL = 5 * time.Minute

	ChannelApp     = "app"
	ChannelRuntime = "runtime"
)

// Record is the internal approval snapshot bound to user, cart revision, hash, address, and totals.
type Record struct {
	ConfirmationID        string
	UserID                string
	CartID                string
	CartRevision          int
	CartHash              string
	RestaurantID          string
	RestaurantName        string
	AddressID             string
	AddressLabel          string
	Items                 []domain.CartItem
	Pricing               domain.PriceBreakdown
	ETAMinutes            int
	ETABasis              string
	HighValue             bool
	HighValueAcknowledged bool
	State                 domain.ApprovalState
	ApprovedChannel       string
	ConsumedOrderID       string
	ExpiresAt             time.Time
	ApprovedAt            *time.Time
	ConsumedAt            *time.Time
	CreatedAt             time.Time
}

// ToPreview converts an internal Record to the caller-facing OrderPreview.
func (r *Record) ToPreview() domain.OrderPreview {
	items := make([]domain.CartItem, len(r.Items))
	copy(items, r.Items)
	return domain.OrderPreview{
		ConfirmationID: r.ConfirmationID,
		CartID:         r.CartID,
		CartRevision:   r.CartRevision,
		RestaurantID:   r.RestaurantID,
		RestaurantName: r.RestaurantName,
		AddressLabel:   r.AddressLabel,
		Items:          items,
		Pricing:        r.Pricing,
		ETAMinutes:     r.ETAMinutes,
		ETABasis:       r.ETABasis,
		HighValue:      r.HighValue,
		State:          r.State,
		ExpiresAt:      r.ExpiresAt,
	}
}

// CanonicalCartHash computes a deterministic SHA-256 hash over restaurant, sorted items, address, and totals.
func CanonicalCartHash(restaurantID string, items []domain.CartItem, addressID string, pricing domain.PriceBreakdown) string {
	type canonicalItem struct {
		DishID         string `json:"d"`
		Quantity       int    `json:"q"`
		UnitPricePaise int64  `json:"u"`
		LineTotalPaise int64  `json:"l"`
	}
	canon := make([]canonicalItem, len(items))
	for i, it := range items {
		canon[i] = canonicalItem{
			DishID:         it.DishID,
			Quantity:       it.Quantity,
			UnitPricePaise: it.UnitPricePaise,
			LineTotalPaise: it.LineTotalPaise,
		}
	}
	sort.Slice(canon, func(i, j int) bool { return canon[i].DishID < canon[j].DishID })
	payload := struct {
		RestaurantID string                `json:"r"`
		AddressID    string                `json:"a"`
		Items        []canonicalItem       `json:"i"`
		Pricing      domain.PriceBreakdown `json:"p"`
	}{
		RestaurantID: restaurantID,
		AddressID:    addressID,
		Items:        canon,
		Pricing:      pricing,
	}
	b, _ := json.Marshal(payload)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// AuditSink receives redacted approval events.
type AuditSink interface {
	RecordAudit(entry domain.AuditEntry)
}

// CreateInput holds all immutable snapshot inputs needed to create a PENDING preview.
type CreateInput struct {
	UserID         string
	CartID         string
	CartRevision   int
	RestaurantID   string
	RestaurantName string
	AddressID      string
	AddressLabel   string
	Items          []domain.CartItem
	Pricing        domain.PriceBreakdown
	ETAMinutes     int
	ETABasis       string
}

// ConsumeResult reports the outcome of an atomic Consume call.
type ConsumeResult struct {
	Record   Record
	OrderID  string
	Replayed bool
}

// Service manages PENDING -> APPROVED -> CONSUMED / EXPIRED single-use previews.
// The mutex-guarded critical section mirrors PostgreSQL single-tx UPDATE ... WHERE state='APPROVED' AND expires_at>now().
type Service struct {
	mu      sync.Mutex
	records map[string]*Record
	now     func() time.Time
	audit   AuditSink
}

// NewService constructs a thread-safe approval Service.
func NewService(audit AuditSink) *Service {
	return &Service{
		records: make(map[string]*Record),
		now:     time.Now,
		audit:   audit,
	}
}

// SetClock overrides time lookup for deterministic tests.
func (s *Service) SetClock(fn func() time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if fn != nil {
		s.now = fn
	}
}

// CreatePreview stores a new PENDING, 5-minute single-use approval record.
func (s *Service) CreatePreview(_ context.Context, in CreateInput) (domain.OrderPreview, error) {
	items := make([]domain.CartItem, len(in.Items))
	copy(items, in.Items)

	hash := CanonicalCartHash(in.RestaurantID, items, in.AddressID, in.Pricing)
	s.mu.Lock()
	now := s.now().UTC()
	rec := &Record{
		ConfirmationID: newID("conf_"),
		UserID:         in.UserID,
		CartID:         in.CartID,
		CartRevision:   in.CartRevision,
		CartHash:       hash,
		RestaurantID:   in.RestaurantID,
		RestaurantName: in.RestaurantName,
		AddressID:      in.AddressID,
		AddressLabel:   in.AddressLabel,
		Items:          items,
		Pricing:        in.Pricing,
		ETAMinutes:     in.ETAMinutes,
		ETABasis:       in.ETABasis,
		HighValue:      domain.IsHighValue(domain.Money(in.Pricing.PayableTotalPaise)),
		State:          domain.ApprovalStatePending,
		ExpiresAt:      now.Add(PreviewTTL),
		CreatedAt:      now,
	}
	s.records[rec.ConfirmationID] = rec
	preview := rec.ToPreview()
	s.mu.Unlock()

	s.writeAudit(in.UserID, "approval.preview", "approval", rec.ConfirmationID, "ok", map[string]string{
		"high_value": boolStr(rec.HighValue),
	})
	return preview, nil
}

// Approve transitions a PENDING preview to APPROVED.
// Only authenticated app or runtime channels may call Approve; LLM/tool channels are strictly rejected.
func (s *Service) Approve(_ context.Context, principal auth.Principal, confirmationID, channel string, acknowledgeHighValue bool) (domain.OrderPreview, error) {
	if channel != ChannelApp && channel != ChannelRuntime {
		s.writeAudit(principal.UserID, "approval.approve", "approval", confirmationID, "denied", map[string]string{
			"reason": "disallowed_channel",
		})
		return domain.OrderPreview{}, domain.NewError(domain.ErrForbidden, "approval is permitted only on authenticated user or runtime channels")
	}

	s.mu.Lock()
	rec, ok := s.records[confirmationID]
	if !ok || rec.UserID != principal.UserID {
		s.mu.Unlock()
		return domain.OrderPreview{}, domain.NewError(domain.ErrNotFound, "confirmation not found")
	}
	now := s.now().UTC()
	if rec.State == domain.ApprovalStateConsumed {
		preview := rec.ToPreview()
		s.mu.Unlock()
		return preview, domain.NewError(domain.ErrConfirmationInvalid, "confirmation already consumed")
	}
	if !now.Before(rec.ExpiresAt) {
		rec.State = domain.ApprovalStateExpired
		s.mu.Unlock()
		return domain.OrderPreview{}, domain.NewError(domain.ErrConfirmationExpired, "order preview has expired")
	}
	if rec.HighValue && acknowledgeHighValue {
		rec.HighValueAcknowledged = true
	}
	if rec.State == domain.ApprovalStatePending {
		approvedAt := now
		rec.State = domain.ApprovalStateApproved
		rec.ApprovedChannel = channel
		rec.ApprovedAt = &approvedAt
	}
	preview := rec.ToPreview()
	s.mu.Unlock()

	s.writeAudit(principal.UserID, "approval.approve", "approval", confirmationID, "ok", map[string]string{
		"channel": channel,
	})
	return preview, nil
}

// Consume atomically validates and transitions an approval to CONSUMED, invoking createOrder exactly once.
// Calling Consume again with an already-CONSUMED confirmation owned by the same user returns Replayed=true.
func (s *Service) Consume(
	_ context.Context,
	principal auth.Principal,
	confirmationID string,
	acknowledgeHighValue bool,
	recheckAndCreate func(rec Record) (orderID string, err error),
) (ConsumeResult, error) {
	if confirmationID == "" {
		return ConsumeResult{}, domain.NewError(domain.ErrConfirmationRequired, "confirmation_id is required")
	}

	s.mu.Lock()
	rec, ok := s.records[confirmationID]
	if !ok || rec.UserID != principal.UserID {
		s.mu.Unlock()
		return ConsumeResult{}, domain.NewError(domain.ErrNotFound, "confirmation not found")
	}

	// Idempotent replay: return the originally created order.
	if rec.State == domain.ApprovalStateConsumed && rec.ConsumedOrderID != "" {
		snap := *rec
		s.mu.Unlock()
		return ConsumeResult{
			Record:   snap,
			OrderID:  snap.ConsumedOrderID,
			Replayed: true,
		}, nil
	}

	now := s.now().UTC()
	if !now.Before(rec.ExpiresAt) || rec.State == domain.ApprovalStateExpired {
		rec.State = domain.ApprovalStateExpired
		s.mu.Unlock()
		return ConsumeResult{}, domain.NewError(domain.ErrConfirmationExpired, "order preview has expired")
	}

	// Explicit approval enforcement (preview_id_only still enforces expiry, high-value, cart hash, and policy).
	if rec.State != domain.ApprovalStateApproved {
		if !(principal.ApprovalMode == auth.ApprovalModePreviewIDOnly && rec.State == domain.ApprovalStatePending) {
			s.mu.Unlock()
			s.writeAudit(principal.UserID, "approval.consume", "approval", confirmationID, "denied", map[string]string{
				"reason": "not_approved",
			})
			return ConsumeResult{}, domain.NewError(domain.ErrConfirmationRequired, "order preview has not been approved")
		}
	}

	// High-value (> INR 2,000) second explicit acknowledgment gate.
	if rec.HighValue && !(acknowledgeHighValue || rec.HighValueAcknowledged) {
		s.mu.Unlock()
		s.writeAudit(principal.UserID, "approval.consume", "approval", confirmationID, "denied", map[string]string{
			"reason": "high_value_ack_required",
		})
		return ConsumeResult{}, domain.NewError(domain.ErrHighValueAckRequired, "orders above INR 2,000 require explicit high-value acknowledgment")
	}

	snap := *rec
	orderID, err := recheckAndCreate(snap)
	if err != nil {
		s.mu.Unlock()
		return ConsumeResult{}, err
	}

	consumedAt := now
	rec.State = domain.ApprovalStateConsumed
	rec.ConsumedOrderID = orderID
	rec.ConsumedAt = &consumedAt
	if acknowledgeHighValue {
		rec.HighValueAcknowledged = true
	}
	finalSnap := *rec
	s.mu.Unlock()

	s.writeAudit(principal.UserID, "approval.consume", "approval", confirmationID, "ok", map[string]string{
		"order_id": orderID,
	})
	return ConsumeResult{
		Record:   finalSnap,
		OrderID:  orderID,
		Replayed: false,
	}, nil
}

func (s *Service) writeAudit(actorID, action, entityType, entityID, outcome string, meta map[string]string) {
	if s.audit == nil {
		return
	}
	s.audit.RecordAudit(domain.AuditEntry{
		ID:         newID("aud_"),
		ActorID:    actorID,
		Action:     action,
		EntityType: entityType,
		EntityID:   entityID,
		Outcome:    outcome,
		Metadata:   meta,
		OccurredAt: s.now().UTC(),
	})
}

func boolStr(v bool) string {
	if v {
		return "true"
	}
	return "false"
}

func newID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

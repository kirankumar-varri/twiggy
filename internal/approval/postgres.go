package approval

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kirankumar-varri/twiggy/internal/auth"
	"github.com/kirankumar-varri/twiggy/internal/domain"
	"github.com/kirankumar-varri/twiggy/internal/platform"
)

// PostgresService persists PENDING -> APPROVED -> CONSUMED / EXPIRED approvals in PostgreSQL.
// All queries are strictly parameterized and single-use consumption runs inside a single transaction.
type PostgresService struct {
	pool *pgxpool.Pool
	now  func() time.Time
}

// NewPostgresService constructs a PostgreSQL-backed approval service.
func NewPostgresService(pool *pgxpool.Pool) *PostgresService {
	return &PostgresService{
		pool: pool,
		now:  time.Now,
	}
}

// SetClock overrides time lookup for deterministic tests.
func (s *PostgresService) SetClock(fn func() time.Time) {
	if fn != nil {
		s.now = fn
	}
}

// CreatePreview inserts a new PENDING, 5-minute single-use approval snapshot bound to cart revision and hash.
func (s *PostgresService) CreatePreview(ctx context.Context, in CreateInput) (domain.OrderPreview, error) {
	items := make([]domain.CartItem, len(in.Items))
	copy(items, in.Items)
	hash := CanonicalCartHash(in.RestaurantID, items, in.AddressID, in.Pricing)
	itemsJSON, err := json.Marshal(items)
	if err != nil {
		return domain.OrderPreview{}, domain.NewError(domain.ErrInternal, "failed to serialize preview items")
	}

	now := s.now().UTC()
	exp := now.Add(PreviewTTL)
	id := newID("conf_")
	highValue := domain.IsHighValue(domain.Money(in.Pricing.PayableTotalPaise))

	var addrID *string
	if in.AddressID != "" {
		a := in.AddressID
		addrID = &a
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.OrderPreview{}, platform.MapPGError(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
		INSERT INTO approvals (
			id, user_id, cart_id, cart_revision, cart_hash,
			restaurant_id, address_id, address_label, items_json,
			items_subtotal_paise, packaging_fee_paise, delivery_fee_paise,
			tax_paise, discount_paise, payable_total_paise,
			eta_minutes, eta_basis, high_value, high_value_acknowledged,
			state, expires_at, created_at
		) VALUES (
			$1, $2, $3, $4, $5,
			$6, $7, $8, $9::jsonb,
			$10, $11, $12,
			$13, $14, $15,
			$16, $17, $18, FALSE,
			'PENDING', $19, $20
		)
	`, id, in.UserID, in.CartID, in.CartRevision, hash,
		in.RestaurantID, addrID, in.AddressLabel, string(itemsJSON),
		in.Pricing.ItemsSubtotalPaise, in.Pricing.PackagingFeePaise, in.Pricing.DeliveryFeePaise,
		in.Pricing.TaxPaise, in.Pricing.DiscountPaise, in.Pricing.PayableTotalPaise,
		in.ETAMinutes, in.ETABasis, highValue, exp, now,
	); err != nil {
		return domain.OrderPreview{}, platform.MapPGError(err)
	}

	writeAuditTx(ctx, tx, in.UserID, "approval.preview", "approval", id, "ok", map[string]string{
		"high_value": boolStr(highValue),
	}, now)

	if err := tx.Commit(ctx); err != nil {
		return domain.OrderPreview{}, platform.MapPGError(err)
	}

	return domain.OrderPreview{
		ConfirmationID: id,
		CartID:         in.CartID,
		CartRevision:   in.CartRevision,
		RestaurantID:   in.RestaurantID,
		RestaurantName: in.RestaurantName,
		AddressLabel:   in.AddressLabel,
		Items:          items,
		Pricing:        in.Pricing,
		ETAMinutes:     in.ETAMinutes,
		ETABasis:       in.ETABasis,
		HighValue:      highValue,
		State:          domain.ApprovalStatePending,
		ExpiresAt:      exp,
	}, nil
}

// Approve transitions a PENDING approval to APPROVED. Only ChannelApp and ChannelRuntime are permitted.
func (s *PostgresService) Approve(ctx context.Context, principal auth.Principal, confirmationID, channel string, acknowledgeHighValue bool) (domain.OrderPreview, error) {
	now := s.now().UTC()
	if channel != ChannelApp && channel != ChannelRuntime {
		s.writeAudit(ctx, principal.UserID, "approval.approve", "approval", confirmationID, "denied", map[string]string{
			"reason": "disallowed_channel",
		}, now)
		return domain.OrderPreview{}, domain.NewError(domain.ErrForbidden, "approval is permitted only on authenticated user or runtime channels")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.OrderPreview{}, platform.MapPGError(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rec, err := loadApprovalForUpdate(ctx, tx, confirmationID, principal.UserID)
	if err != nil {
		return domain.OrderPreview{}, err
	}

	if rec.State == domain.ApprovalStateConsumed {
		return rec.ToPreview(), domain.NewError(domain.ErrConfirmationInvalid, "confirmation already consumed")
	}
	if !now.Before(rec.ExpiresAt) || rec.State == domain.ApprovalStateExpired {
		if rec.State != domain.ApprovalStateExpired {
			_, _ = tx.Exec(ctx, `UPDATE approvals SET state = 'EXPIRED' WHERE id = $1 AND user_id = $2`, confirmationID, principal.UserID)
			_ = tx.Commit(ctx)
		}
		return domain.OrderPreview{}, domain.NewError(domain.ErrConfirmationExpired, "order preview has expired")
	}

	newAck := rec.HighValueAcknowledged || (rec.HighValue && acknowledgeHighValue)
	newState := rec.State
	newChannel := rec.ApprovedChannel
	newApprovedAt := rec.ApprovedAt
	if rec.State == domain.ApprovalStatePending {
		newState = domain.ApprovalStateApproved
		newChannel = channel
		t := now
		newApprovedAt = &t
	}

	if _, err := tx.Exec(ctx, `
		UPDATE approvals
		SET state = $1,
		    approved_channel = $2,
		    approved_at = $3,
		    high_value_acknowledged = $4
		WHERE id = $5 AND user_id = $6
	`, string(newState), nullIfEmpty(newChannel), newApprovedAt, newAck, confirmationID, principal.UserID); err != nil {
		return domain.OrderPreview{}, platform.MapPGError(err)
	}

	rec.State = newState
	rec.ApprovedChannel = newChannel
	rec.ApprovedAt = newApprovedAt
	rec.HighValueAcknowledged = newAck

	writeAuditTx(ctx, tx, principal.UserID, "approval.approve", "approval", confirmationID, "ok", map[string]string{
		"channel": channel,
	}, now)

	if err := tx.Commit(ctx); err != nil {
		return domain.OrderPreview{}, platform.MapPGError(err)
	}
	return rec.ToPreview(), nil
}

// ConsumeTx atomically validates, executes recheckAndCreate inside tx, and transitions the approval to CONSUMED.
// Concurrent callers targeting the same approval serialize on the row and receive Replayed=true with the single order ID.
// Callers that want denied-audit and EXPIRED persistence to survive a transaction rollback should use
// ConsumeTxDeferred and invoke the returned post-rollback function after tx.Rollback completes.
func (s *PostgresService) ConsumeTx(
	ctx context.Context,
	tx pgx.Tx,
	principal auth.Principal,
	confirmationID string,
	acknowledgeHighValue bool,
	recheckAndCreate func(tx pgx.Tx, rec Record) (orderID string, err error),
) (ConsumeResult, error) {
	res, _, err := s.consumeTx(ctx, tx, principal, confirmationID, acknowledgeHighValue, recheckAndCreate, false)
	return res, err
}

// ConsumeTxDeferred behaves like ConsumeTx but defers EXPIRED state updates and denied audit writes
// into a post-rollback callback instead of executing them on s.pool while tx holds row locks.
// Callers MUST invoke the returned function only after tx.Rollback(ctx) has completed (or tx.Commit if appropriate).
func (s *PostgresService) ConsumeTxDeferred(
	ctx context.Context,
	tx pgx.Tx,
	principal auth.Principal,
	confirmationID string,
	acknowledgeHighValue bool,
	recheckAndCreate func(tx pgx.Tx, rec Record) (orderID string, err error),
) (ConsumeResult, func(context.Context), error) {
	return s.consumeTx(ctx, tx, principal, confirmationID, acknowledgeHighValue, recheckAndCreate, true)
}

func (s *PostgresService) consumeTx(
	ctx context.Context,
	tx pgx.Tx,
	principal auth.Principal,
	confirmationID string,
	acknowledgeHighValue bool,
	recheckAndCreate func(tx pgx.Tx, rec Record) (orderID string, err error),
	deferPostRollback bool,
) (ConsumeResult, func(context.Context), error) {
	if confirmationID == "" {
		return ConsumeResult{}, nil, domain.NewError(domain.ErrConfirmationRequired, "confirmation_id is required")
	}

	rec, err := loadApprovalForUpdate(ctx, tx, confirmationID, principal.UserID)
	if err != nil {
		return ConsumeResult{}, nil, err
	}

	// Idempotent replay when already consumed by this user.
	if rec.State == domain.ApprovalStateConsumed && rec.ConsumedOrderID != "" {
		return ConsumeResult{
			Record:   rec,
			OrderID:  rec.ConsumedOrderID,
			Replayed: true,
		}, nil, nil
	}

	var dbExpired bool
	if err := tx.QueryRow(ctx, `SELECT expires_at <= NOW() FROM approvals WHERE id = $1 AND user_id = $2`, confirmationID, principal.UserID).Scan(&dbExpired); err != nil {
		return ConsumeResult{}, nil, platform.MapPGError(err)
	}
	if dbExpired || rec.State == domain.ApprovalStateExpired {
		now := s.now().UTC()
		if deferPostRollback {
			uid := principal.UserID
			cid := confirmationID
			markExpired := rec.State != domain.ApprovalStateExpired
			post := func(postCtx context.Context) {
				if markExpired {
					_, _ = s.pool.Exec(postCtx, `UPDATE approvals SET state = 'EXPIRED' WHERE id = $1 AND user_id = $2 AND state <> 'EXPIRED'`, cid, uid)
				}
				s.writeAudit(postCtx, uid, "approval.consume", "approval", cid, "denied", map[string]string{
					"reason": "expired",
				}, now)
			}
			return ConsumeResult{}, post, domain.NewError(domain.ErrConfirmationExpired, "order preview has expired")
		}
		if rec.State != domain.ApprovalStateExpired {
			_, _ = tx.Exec(ctx, `UPDATE approvals SET state = 'EXPIRED' WHERE id = $1 AND user_id = $2 AND state <> 'EXPIRED'`, confirmationID, principal.UserID)
		}
		writeAuditTx(ctx, tx, principal.UserID, "approval.consume", "approval", confirmationID, "denied", map[string]string{
			"reason": "expired",
		}, now)
		return ConsumeResult{}, nil, domain.NewError(domain.ErrConfirmationExpired, "order preview has expired")
	}

	if rec.State != domain.ApprovalStateApproved {
		if !(principal.ApprovalMode == auth.ApprovalModePreviewIDOnly && rec.State == domain.ApprovalStatePending) {
			now := s.now().UTC()
			if deferPostRollback {
				uid := principal.UserID
				cid := confirmationID
				post := func(postCtx context.Context) {
					s.writeAudit(postCtx, uid, "approval.consume", "approval", cid, "denied", map[string]string{
						"reason": "not_approved",
					}, now)
				}
				return ConsumeResult{}, post, domain.NewError(domain.ErrConfirmationRequired, "order preview has not been approved")
			}
			writeAuditTx(ctx, tx, principal.UserID, "approval.consume", "approval", confirmationID, "denied", map[string]string{
				"reason": "not_approved",
			}, now)
			return ConsumeResult{}, nil, domain.NewError(domain.ErrConfirmationRequired, "order preview has not been approved")
		}
	}

	if rec.HighValue && !(acknowledgeHighValue || rec.HighValueAcknowledged) {
		now := s.now().UTC()
		if deferPostRollback {
			uid := principal.UserID
			cid := confirmationID
			post := func(postCtx context.Context) {
				s.writeAudit(postCtx, uid, "approval.consume", "approval", cid, "denied", map[string]string{
					"reason": "high_value_ack_required",
				}, now)
			}
			return ConsumeResult{}, post, domain.NewError(domain.ErrHighValueAckRequired, "orders above INR 2,000 require explicit high-value acknowledgment")
		}
		writeAuditTx(ctx, tx, principal.UserID, "approval.consume", "approval", confirmationID, "denied", map[string]string{
			"reason": "high_value_ack_required",
		}, now)
		return ConsumeResult{}, nil, domain.NewError(domain.ErrHighValueAckRequired, "orders above INR 2,000 require explicit high-value acknowledgment")
	}

	orderID, err := recheckAndCreate(tx, rec)
	if err != nil {
		return ConsumeResult{}, nil, err
	}

	// Atomic conditional transition matching ADR 0003 single-use semantics.
	var updateSQL string
	if principal.ApprovalMode == auth.ApprovalModePreviewIDOnly {
		updateSQL = `
			UPDATE approvals
			SET state = 'CONSUMED',
			    consumed_order_id = $1,
			    consumed_at = NOW(),
			    high_value_acknowledged = (high_value_acknowledged OR $4)
			WHERE id = $2 AND user_id = $3 AND state IN ('APPROVED', 'PENDING') AND expires_at > NOW()
			RETURNING consumed_at
		`
	} else {
		updateSQL = `
			UPDATE approvals
			SET state = 'CONSUMED',
			    consumed_order_id = $1,
			    consumed_at = NOW(),
			    high_value_acknowledged = (high_value_acknowledged OR $4)
			WHERE id = $2 AND user_id = $3 AND state = 'APPROVED' AND expires_at > NOW()
			RETURNING consumed_at
		`
	}

	var consumedAt time.Time
	err = tx.QueryRow(ctx, updateSQL, orderID, confirmationID, principal.UserID, acknowledgeHighValue).Scan(&consumedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			var existingOrderID *string
			qErr := tx.QueryRow(ctx, `SELECT consumed_order_id FROM approvals WHERE id = $1 AND user_id = $2`, confirmationID, principal.UserID).Scan(&existingOrderID)
			if qErr == nil && existingOrderID != nil && *existingOrderID != "" {
				rec.State = domain.ApprovalStateConsumed
				rec.ConsumedOrderID = *existingOrderID
				return ConsumeResult{
					Record:   rec,
					OrderID:  *existingOrderID,
					Replayed: true,
				}, nil, nil
			}
			return ConsumeResult{}, nil, domain.NewError(domain.ErrConfirmationExpired, "order preview has expired or is no longer valid")
		}
		return ConsumeResult{}, nil, platform.MapPGError(err)
	}

	rec.State = domain.ApprovalStateConsumed
	rec.ConsumedOrderID = orderID
	rec.ConsumedAt = &consumedAt
	if acknowledgeHighValue {
		rec.HighValueAcknowledged = true
	}

	writeAuditTx(ctx, tx, principal.UserID, "approval.consume", "approval", confirmationID, "ok", map[string]string{
		"order_id": orderID,
	}, consumedAt)

	return ConsumeResult{
		Record:   rec,
		OrderID:  orderID,
		Replayed: false,
	}, nil, nil
}

func loadApprovalForUpdate(ctx context.Context, tx pgx.Tx, confirmationID, userID string) (Record, error) {
	var (
		rec             Record
		addrID          *string
		itemsJSON       []byte
		stateStr        string
		approvedChannel *string
		consumedOrderID *string
	)
	err := tx.QueryRow(ctx, `
		SELECT a.id, a.user_id, a.cart_id, a.cart_revision, a.cart_hash,
		       a.restaurant_id, r.name, a.address_id, a.address_label, a.items_json,
		       a.items_subtotal_paise, a.packaging_fee_paise, a.delivery_fee_paise,
		       a.tax_paise, a.discount_paise, a.payable_total_paise,
		       a.eta_minutes, a.eta_basis, a.high_value, a.high_value_acknowledged,
		       a.state, a.approved_channel, a.consumed_order_id,
		       a.expires_at, a.approved_at, a.consumed_at, a.created_at
		FROM approvals a
		JOIN restaurants r ON r.id = a.restaurant_id
		WHERE a.id = $1 AND a.user_id = $2
		FOR UPDATE OF a
	`, confirmationID, userID).Scan(
		&rec.ConfirmationID, &rec.UserID, &rec.CartID, &rec.CartRevision, &rec.CartHash,
		&rec.RestaurantID, &rec.RestaurantName, &addrID, &rec.AddressLabel, &itemsJSON,
		&rec.Pricing.ItemsSubtotalPaise, &rec.Pricing.PackagingFeePaise, &rec.Pricing.DeliveryFeePaise,
		&rec.Pricing.TaxPaise, &rec.Pricing.DiscountPaise, &rec.Pricing.PayableTotalPaise,
		&rec.ETAMinutes, &rec.ETABasis, &rec.HighValue, &rec.HighValueAcknowledged,
		&stateStr, &approvedChannel, &consumedOrderID,
		&rec.ExpiresAt, &rec.ApprovedAt, &rec.ConsumedAt, &rec.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Record{}, domain.NewError(domain.ErrNotFound, "confirmation not found")
		}
		return Record{}, platform.MapPGError(err)
	}
	if addrID != nil {
		rec.AddressID = *addrID
	}
	if approvedChannel != nil {
		rec.ApprovedChannel = *approvedChannel
	}
	if consumedOrderID != nil {
		rec.ConsumedOrderID = *consumedOrderID
	}
	rec.State = domain.ApprovalState(stateStr)
	if err := json.Unmarshal(itemsJSON, &rec.Items); err != nil {
		return Record{}, domain.NewError(domain.ErrInternal, "failed to decode approval items")
	}
	return rec, nil
}

func (s *PostgresService) writeAudit(ctx context.Context, actorID, action, entityType, entityID, outcome string, meta map[string]string, now time.Time) {
	if meta == nil {
		meta = map[string]string{}
	}
	metaJSON, _ := json.Marshal(meta)
	_, _ = s.pool.Exec(ctx, `
		INSERT INTO audit_log (id, actor_id, action, entity_type, entity_id, outcome, metadata, occurred_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8)
	`, newID("aud_"), actorID, action, entityType, entityID, outcome, string(metaJSON), now)
}

func writeAuditTx(ctx context.Context, tx pgx.Tx, actorID, action, entityType, entityID, outcome string, meta map[string]string, now time.Time) {
	if meta == nil {
		meta = map[string]string{}
	}
	metaJSON, _ := json.Marshal(meta)
	_, _ = tx.Exec(ctx, `
		INSERT INTO audit_log (id, actor_id, action, entity_type, entity_id, outcome, metadata, occurred_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8)
	`, newID("aud_"), actorID, action, entityType, entityID, outcome, string(metaJSON), now)
}

func nullIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

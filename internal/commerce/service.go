package commerce

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/kirankumar-varri/twiggy/internal/approval"
	"github.com/kirankumar-varri/twiggy/internal/auth"
	"github.com/kirankumar-varri/twiggy/internal/domain"
	"github.com/kirankumar-varri/twiggy/internal/policy"
)

const (
	MaxCartQuantityPerLine = 10
	MaxCartLines           = 25
	DefaultSearchLimit     = 10
	MaxSearchLimit         = 10
)

// Engine implements the single-source commerce, pricing, ETA, policy, and lifecycle logic.
type Engine struct {
	store     *MemoryStore
	approvals *approval.Service
	simSpeed  float64
	now       func() time.Time
}

// NewEngine wires commerce store, approval service, and simulated lifecycle speed.
func NewEngine(store *MemoryStore, approvals *approval.Service, simSpeed float64) *Engine {
	if simSpeed <= 0 {
		simSpeed = 1.0
	}
	return &Engine{
		store:     store,
		approvals: approvals,
		simSpeed:  simSpeed,
		now:       time.Now,
	}
}

// SetClock overrides time lookup for deterministic tests.
func (e *Engine) SetClock(fn func() time.Time) {
	if fn != nil {
		e.now = fn
	}
}

// SearchRestaurants filters catalog restaurants using the caller's profile diet/allergens by default.
func (e *Engine) SearchRestaurants(_ context.Context, p auth.Principal, in SearchRestaurantsInput) (SearchRestaurantsOutput, error) {
	if p.UserID == "" {
		return SearchRestaurantsOutput{}, domain.NewError(domain.ErrUnauthenticated, "authentication required")
	}
	limit := DefaultSearchLimit
	if in.Limit != nil {
		if *in.Limit < 1 || *in.Limit > MaxSearchLimit {
			return SearchRestaurantsOutput{}, domain.NewError(domain.ErrValidation, "limit must be between 1 and 10")
		}
		limit = *in.Limit
	}
	if in.MinRating != nil && (*in.MinRating < 0 || *in.MinRating > 5) {
		return SearchRestaurantsOutput{}, domain.NewError(domain.ErrValidation, "min_rating must be between 0 and 5")
	}
	if in.MinSpiceLevel != nil && (*in.MinSpiceLevel < 0 || *in.MinSpiceLevel > 5) {
		return SearchRestaurantsOutput{}, domain.NewError(domain.ErrValidation, "min_spice_level must be between 0 and 5")
	}
	if in.MaxETAMinutes != nil && (*in.MaxETAMinutes < 5 || *in.MaxETAMinutes > 180) {
		return SearchRestaurantsOutput{}, domain.NewError(domain.ErrValidation, "max_eta_minutes must be between 5 and 180")
	}
	if in.MaxPricePaise != nil && *in.MaxPricePaise < 0 {
		return SearchRestaurantsOutput{}, domain.NewError(domain.ErrValidation, "max_price_paise must be non-negative")
	}

	e.store.mu.RLock()
	defer e.store.mu.RUnlock()

	user, ok := e.store.users[p.UserID]
	if !ok {
		return SearchRestaurantsOutput{}, domain.NewError(domain.ErrNotFound, "user profile not found")
	}
	addr := e.store.defaultAddressLocked(p.UserID)

	q := strings.ToLower(strings.TrimSpace(in.Query))
	cityFilter := strings.ToLower(strings.TrimSpace(in.City))
	cuisineFilter := strings.ToLower(strings.TrimSpace(in.Cuisine))
	openOnly := in.OpenOnly == nil || *in.OpenOnly
	effectiveUser := user
	if in.JainOnly != nil && *in.JainOnly {
		effectiveUser.Diet = domain.DietJain
	} else if in.VegOnly != nil && *in.VegOnly && effectiveUser.Diet != domain.DietJain {
		effectiveUser.Diet = domain.DietVeg
	}

	browseUser := effectiveUser
	browseUser.AllergenProfileCompleted = true

	var results []RestaurantSummary
	for _, r := range e.store.restaurants {
		if openOnly && !r.IsOpen {
			continue
		}
		if cityFilter != "" && strings.ToLower(r.City) != cityFilter {
			continue
		}
		if cuisineFilter != "" && !strings.Contains(strings.ToLower(r.Cuisine), cuisineFilter) {
			continue
		}
		if in.MinRating != nil && r.Rating < *in.MinRating {
			continue
		}

		// Require at least one browsable dish matching requested diet/allergen filters and query.
		// Users with an incomplete allergen profile can browse; ordering still hard-blocks.
		dishIDs := e.store.dishesByR[r.ID]
		minPrep := 0
		matchedDish := false
		nameOrCuisineHit := q == "" ||
			strings.Contains(strings.ToLower(r.Name), q) ||
			strings.Contains(strings.ToLower(r.Cuisine), q)

		for _, did := range dishIDs {
			d := e.store.dishes[did]
			if !policy.CheckDish(browseUser, d).Safe {
				continue
			}
			if in.MaxPricePaise != nil {
				pricing := domain.ComputePricing(domain.Money(d.PricePaise))
				if pricing.PayableTotalPaise > *in.MaxPricePaise {
					continue
				}
			}
			if in.MinSpiceLevel != nil && d.SpiceLevel < *in.MinSpiceLevel {
				continue
			}
			if q != "" && !nameOrCuisineHit && !strings.Contains(strings.ToLower(d.Name), q) {
				continue
			}
			matchedDish = true
			if minPrep == 0 || d.PrepMinutes < minPrep {
				minPrep = d.PrepMinutes
			}
		}
		if !matchedDish {
			continue
		}

		eta, basis := ComputeETA(minPrep, r.Lat, r.Lng, r.City, addr)
		if in.MaxETAMinutes != nil && eta > *in.MaxETAMinutes {
			continue
		}

		results = append(results, RestaurantSummary{
			ID:                 r.ID,
			Name:               r.Name,
			City:               r.City,
			Cuisine:            r.Cuisine,
			Rating:             r.Rating,
			IsOpen:             r.IsOpen,
			PriceBand:          r.PriceBand,
			ETAMinutes:         eta,
			ETABasis:           basis,
			UntrustedText:      r.UntrustedDescription,
			DescriptionFlagged: r.DescriptionFlagged,
		})
	}

	sort.Slice(results, func(i, j int) bool {
		if results[i].Rating != results[j].Rating {
			return results[i].Rating > results[j].Rating
		}
		return results[i].ID < results[j].ID
	})
	if len(results) > limit {
		results = results[:limit]
	}
	if results == nil {
		results = []RestaurantSummary{}
	}
	return SearchRestaurantsOutput{
		Restaurants:   results,
		TotalReturned: len(results),
	}, nil
}

// GetMenu returns a restaurant menu enriched with per-dish safety flags and reasons.
func (e *Engine) GetMenu(_ context.Context, p auth.Principal, in GetMenuInput) (GetMenuOutput, error) {
	if p.UserID == "" {
		return GetMenuOutput{}, domain.NewError(domain.ErrUnauthenticated, "authentication required")
	}
	if strings.TrimSpace(in.RestaurantID) == "" {
		return GetMenuOutput{}, domain.NewError(domain.ErrValidation, "restaurant_id is required")
	}

	e.store.mu.RLock()
	defer e.store.mu.RUnlock()

	user, ok := e.store.users[p.UserID]
	if !ok {
		return GetMenuOutput{}, domain.NewError(domain.ErrNotFound, "user profile not found")
	}
	r, ok := e.store.restaurants[in.RestaurantID]
	if !ok {
		return GetMenuOutput{}, domain.NewError(domain.ErrNotFound, "restaurant not found")
	}

	browseUser := user
	browseUser.AllergenProfileCompleted = true

	dishes := make([]MenuDish, 0, len(e.store.dishesByR[r.ID]))
	hiddenCount := 0
	hiddenUnverified := 0
	for _, did := range e.store.dishesByR[r.ID] {
		d := e.store.dishes[did]
		chk := policy.CheckDish(user, d)
		hideChk := chk
		if !user.AllergenProfileCompleted {
			hideChk = policy.CheckDish(browseUser, d)
		}
		if !hideChk.Safe && !in.IncludeUnsafe {
			hiddenCount++
			if hideChk.Code == domain.ErrAllergenUnverified {
				hiddenUnverified++
			}
			continue
		}
		reasons := chk.Reasons
		if reasons == nil {
			reasons = []string{}
		}
		allergens := d.Allergens
		if allergens == nil {
			allergens = []string{}
		}
		dishes = append(dishes, MenuDish{
			ID:             d.ID,
			Name:           d.Name,
			VegType:        d.VegType,
			JainFriendly:   d.JainFriendly,
			SpiceLevel:     d.SpiceLevel,
			Allergens:      allergens,
			AllergenStatus: d.AllergenStatus,
			PricePaise:     d.PricePaise,
			PrepMinutes:    d.PrepMinutes,
			Rating:         d.Rating,
			Safe:           chk.Safe,
			UnsafeReasons:  reasons,
		})
	}
	return GetMenuOutput{
		RestaurantID:          r.ID,
		RestaurantName:        r.Name,
		IsOpen:                r.IsOpen,
		UntrustedText:         r.UntrustedDescription,
		DescriptionFlagged:    r.DescriptionFlagged,
		HiddenCount:           hiddenCount,
		HiddenUnverifiedCount: hiddenUnverified,
		Dishes:                dishes,
	}, nil
}

// AddToCart validates dish existence, open status, single-restaurant constraint, qty/line caps, safety, and budget.
func (e *Engine) AddToCart(_ context.Context, p auth.Principal, in AddToCartInput) (domain.Cart, error) {
	if p.UserID == "" {
		return domain.Cart{}, domain.NewError(domain.ErrUnauthenticated, "authentication required")
	}
	qty := in.Quantity
	if qty == 0 {
		qty = 1
	}
	if strings.TrimSpace(in.DishID) == "" {
		return domain.Cart{}, domain.NewError(domain.ErrValidation, "dish_id is required")
	}
	if qty < 1 || qty > MaxCartQuantityPerLine {
		return domain.Cart{}, domain.NewError(domain.ErrCartLimitExceeded, "quantity must be between 1 and 10")
	}

	e.store.mu.Lock()
	defer e.store.mu.Unlock()

	user, ok := e.store.users[p.UserID]
	if !ok {
		return domain.Cart{}, domain.NewError(domain.ErrNotFound, "user profile not found")
	}
	dish, ok := e.store.dishes[in.DishID]
	if !ok {
		return domain.Cart{}, domain.NewError(domain.ErrNotFound, "dish not found")
	}
	rest, ok := e.store.restaurants[dish.RestaurantID]
	if !ok {
		return domain.Cart{}, domain.NewError(domain.ErrNotFound, "restaurant not found")
	}
	if !rest.IsOpen {
		e.recordAuditLocked(p.UserID, "cart.add", "restaurant", rest.ID, "denied", map[string]string{"reason": "restaurant_closed"})
		return domain.Cart{}, domain.NewError(domain.ErrRestaurantClosed, fmt.Sprintf("%s is currently closed", rest.Name))
	}

	chk := policy.CheckDish(user, dish)
	if !chk.Safe {
		e.recordAuditLocked(p.UserID, "policy.violation", "dish", dish.ID, "denied", map[string]string{"code": string(chk.Code)})
		return domain.Cart{}, domain.NewErrorWithReasons(chk.Code, strings.Join(chk.Reasons, "; "), chk.Reasons)
	}

	cart := e.store.getOrCreateCartLocked(p.UserID)
	if len(cart.items) > 0 && cart.restaurantID != "" && cart.restaurantID != rest.ID {
		return domain.Cart{}, domain.NewError(domain.ErrCartRestaurantConflict, "cart already contains items from another restaurant")
	}

	existing, hasLine := cart.items[dish.ID]
	newQty := existing.quantity + qty
	if newQty > MaxCartQuantityPerLine {
		return domain.Cart{}, domain.NewError(domain.ErrCartLimitExceeded, "line quantity cannot exceed 10")
	}
	if !hasLine && len(cart.items) >= MaxCartLines {
		return domain.Cart{}, domain.NewError(domain.ErrCartLimitExceeded, "cart cannot exceed 25 distinct lines")
	}

	// Simulate prospective subtotal to enforce budget before mutating the cart.
	var prospectiveSubtotal domain.Money
	for id, line := range cart.items {
		d := e.store.dishes[id]
		q := line.quantity
		if id == dish.ID {
			q = newQty
		}
		prospectiveSubtotal += domain.Money(d.PricePaise) * domain.Money(q)
	}
	if !hasLine {
		prospectiveSubtotal += domain.Money(dish.PricePaise) * domain.Money(newQty)
	}
	pricing := domain.ComputePricing(prospectiveSubtotal)
	if err := policy.CheckBudget(user, domain.Money(pricing.PayableTotalPaise)); err != nil {
		e.recordAuditLocked(p.UserID, "policy.violation", "cart", cart.cartID, "denied", map[string]string{"code": string(err.Code)})
		return domain.Cart{}, err
	}

	cart.restaurantID = rest.ID
	cart.items[dish.ID] = cartLine{dishID: dish.ID, quantity: newQty}
	cart.revision++
	return e.buildCartLocked(cart, user), nil
}

// UpdateCartItem adjusts quantity (0 removes the line) for app/GraphQL clients.
func (e *Engine) UpdateCartItem(_ context.Context, p auth.Principal, dishID string, quantity int) (domain.Cart, error) {
	if p.UserID == "" {
		return domain.Cart{}, domain.NewError(domain.ErrUnauthenticated, "authentication required")
	}
	if quantity < 0 || quantity > MaxCartQuantityPerLine {
		return domain.Cart{}, domain.NewError(domain.ErrCartLimitExceeded, "quantity must be between 0 and 10")
	}

	e.store.mu.Lock()
	defer e.store.mu.Unlock()

	user, ok := e.store.users[p.UserID]
	if !ok {
		return domain.Cart{}, domain.NewError(domain.ErrNotFound, "user profile not found")
	}
	cart := e.store.getOrCreateCartLocked(p.UserID)
	if _, exists := cart.items[dishID]; !exists {
		return domain.Cart{}, domain.NewError(domain.ErrNotFound, "dish not found in cart")
	}
	if quantity == 0 {
		delete(cart.items, dishID)
		if len(cart.items) == 0 {
			cart.restaurantID = ""
		}
		cart.revision++
		return e.buildCartLocked(cart, user), nil
	}

	dish := e.store.dishes[dishID]
	chk := policy.CheckDish(user, dish)
	if !chk.Safe {
		return domain.Cart{}, domain.NewErrorWithReasons(chk.Code, strings.Join(chk.Reasons, "; "), chk.Reasons)
	}
	var subtotal domain.Money
	for id, line := range cart.items {
		d := e.store.dishes[id]
		q := line.quantity
		if id == dishID {
			q = quantity
		}
		subtotal += domain.Money(d.PricePaise) * domain.Money(q)
	}
	pricing := domain.ComputePricing(subtotal)
	if err := policy.CheckBudget(user, domain.Money(pricing.PayableTotalPaise)); err != nil {
		return domain.Cart{}, err
	}
	cart.items[dishID] = cartLine{dishID: dishID, quantity: quantity}
	cart.revision++
	return e.buildCartLocked(cart, user), nil
}

// ClearCart empties the caller's cart and increments revision.
func (e *Engine) ClearCart(_ context.Context, p auth.Principal) (domain.Cart, error) {
	if p.UserID == "" {
		return domain.Cart{}, domain.NewError(domain.ErrUnauthenticated, "authentication required")
	}
	e.store.mu.Lock()
	defer e.store.mu.Unlock()
	user, ok := e.store.users[p.UserID]
	if !ok {
		return domain.Cart{}, domain.NewError(domain.ErrNotFound, "user profile not found")
	}
	cart := e.store.getOrCreateCartLocked(p.UserID)
	cart.items = make(map[string]cartLine)
	cart.restaurantID = ""
	cart.revision++
	return e.buildCartLocked(cart, user), nil
}

// ViewCart returns the caller's current server-authoritative cart.
func (e *Engine) ViewCart(_ context.Context, p auth.Principal) (domain.Cart, error) {
	if p.UserID == "" {
		return domain.Cart{}, domain.NewError(domain.ErrUnauthenticated, "authentication required")
	}
	e.store.mu.Lock()
	defer e.store.mu.Unlock()
	user, ok := e.store.users[p.UserID]
	if !ok {
		return domain.Cart{}, domain.NewError(domain.ErrNotFound, "user profile not found")
	}
	cart := e.store.getOrCreateCartLocked(p.UserID)
	return e.buildCartLocked(cart, user), nil
}

// PreviewOrder validates the current cart and creates a PENDING, 5-minute single-use approval record.
func (e *Engine) PreviewOrder(ctx context.Context, p auth.Principal, in PreviewOrderInput) (domain.OrderPreview, error) {
	if p.UserID == "" {
		return domain.OrderPreview{}, domain.NewError(domain.ErrUnauthenticated, "authentication required")
	}

	e.store.mu.RLock()
	user, ok := e.store.users[p.UserID]
	if !ok {
		e.store.mu.RUnlock()
		return domain.OrderPreview{}, domain.NewError(domain.ErrNotFound, "user profile not found")
	}
	cart, hasCart := e.store.carts[p.UserID]
	if !hasCart || len(cart.items) == 0 {
		e.store.mu.RUnlock()
		return domain.OrderPreview{}, domain.NewError(domain.ErrCartEmpty, "cart is empty")
	}
	rest, ok := e.store.restaurants[cart.restaurantID]
	if !ok {
		e.store.mu.RUnlock()
		return domain.OrderPreview{}, domain.NewError(domain.ErrNotFound, "restaurant not found")
	}
	if !rest.IsOpen {
		e.store.mu.RUnlock()
		return domain.OrderPreview{}, domain.NewError(domain.ErrRestaurantClosed, fmt.Sprintf("%s is currently closed", rest.Name))
	}

	var addr *domain.Address
	addrID := ""
	addrLabel := user.City
	if in.AddressID != "" {
		a, ok := e.store.addresses[p.UserID][in.AddressID]
		if !ok {
			e.store.mu.RUnlock()
			return domain.OrderPreview{}, domain.NewError(domain.ErrNotFound, "address not found")
		}
		cp := a
		addr = &cp
		addrID = a.ID
		addrLabel = a.Label
	} else if a := e.store.defaultAddressLocked(p.UserID); a != nil {
		addr = a
		addrID = a.ID
		addrLabel = a.Label
	}

	built, maxPrep, policyErr := e.validateAndSnapshotLocked(cart, user)
	e.store.mu.RUnlock()
	if policyErr != nil {
		return domain.OrderPreview{}, policyErr
	}
	if err := policy.CheckBudget(user, domain.Money(built.Pricing.PayableTotalPaise)); err != nil {
		return domain.OrderPreview{}, err
	}

	eta, basis := ComputeETA(maxPrep, rest.Lat, rest.Lng, rest.City, addr)
	return e.approvals.CreatePreview(ctx, approval.CreateInput{
		UserID:         p.UserID,
		CartID:         built.CartID,
		CartRevision:   built.Revision,
		RestaurantID:   rest.ID,
		RestaurantName: rest.Name,
		AddressID:      addrID,
		AddressLabel:   addrLabel,
		Items:          built.Items,
		Pricing:        built.Pricing,
		ETAMinutes:     eta,
		ETABasis:       basis,
	})
}

// ApproveOrder is exposed only to authenticated app/runtime channels (never to MCP tools).
func (e *Engine) ApproveOrder(ctx context.Context, p auth.Principal, confirmationID, channel string, acknowledgeHighValue bool) (domain.OrderPreview, error) {
	return e.approvals.Approve(ctx, p, confirmationID, channel, acknowledgeHighValue)
}

// PlaceOrder atomically consumes a single-use approval after re-checking cart hash, open status, safety, and budget.
func (e *Engine) PlaceOrder(ctx context.Context, p auth.Principal, in PlaceOrderInput) (domain.Order, error) {
	if p.UserID == "" {
		return domain.Order{}, domain.NewError(domain.ErrUnauthenticated, "authentication required")
	}

	var createdOrder domain.Order
	res, err := e.approvals.Consume(ctx, p, in.ConfirmationID, in.AcknowledgeHighValue, func(rec approval.Record) (string, error) {
		e.store.mu.Lock()
		defer e.store.mu.Unlock()

		user, ok := e.store.users[p.UserID]
		if !ok {
			return "", domain.NewError(domain.ErrNotFound, "user profile not found")
		}
		cart, ok := e.store.carts[p.UserID]
		if !ok || len(cart.items) == 0 || cart.cartID != rec.CartID || cart.revision != rec.CartRevision {
			return "", domain.NewError(domain.ErrCartChanged, "cart changed after order preview")
		}
		rest, ok := e.store.restaurants[cart.restaurantID]
		if !ok {
			return "", domain.NewError(domain.ErrNotFound, "restaurant not found")
		}
		if !rest.IsOpen {
			e.recordAuditLocked(p.UserID, "order.place", "restaurant", rest.ID, "denied", map[string]string{"reason": "restaurant_closed"})
			return "", domain.NewError(domain.ErrRestaurantClosed, fmt.Sprintf("%s is currently closed", rest.Name))
		}

		built, _, policyErr := e.validateAndSnapshotLocked(cart, user)
		if policyErr != nil {
			return "", policyErr
		}
		currentHash := approval.CanonicalCartHash(rest.ID, built.Items, rec.AddressID, built.Pricing)
		if currentHash != rec.CartHash {
			return "", domain.NewError(domain.ErrCartChanged, "cart contents or prices changed after preview")
		}
		if err := policy.CheckBudget(user, domain.Money(built.Pricing.PayableTotalPaise)); err != nil {
			return "", err
		}

		now := e.now().UTC()
		orderID := newID("ord_")
		order := &domain.Order{
			OrderID:        orderID,
			UserID:         p.UserID,
			RestaurantID:   rest.ID,
			RestaurantName: rest.Name,
			Status:         domain.OrderStatusPlaced,
			Items:          built.Items,
			Pricing:        built.Pricing,
			ETAMinutes:     rec.ETAMinutes,
			ETABasis:       rec.ETABasis,
			Cancellable:    true,
			Replayed:       false,
			Events: []domain.OrderEvent{
				{Status: domain.OrderStatusPlaced, Note: "Order received", OccurredAt: now},
			},
			CreatedAt: now,
			UpdatedAt: now,
		}
		e.store.orders[orderID] = order
		e.store.ordersByU[p.UserID] = append(e.store.ordersByU[p.UserID], orderID)

		// Clear cart after successful placement.
		cart.items = make(map[string]cartLine)
		cart.restaurantID = ""
		cart.revision++

		e.recordAuditLocked(p.UserID, "order.place", "order", orderID, "ok", map[string]string{
			"restaurant_id": rest.ID,
		})
		createdOrder = cloneOrder(order, false)
		return orderID, nil
	})
	if err != nil {
		return domain.Order{}, err
	}
	if res.Replayed {
		e.store.mu.RLock()
		ord, ok := e.store.orders[res.OrderID]
		e.store.mu.RUnlock()
		if !ok || ord.UserID != p.UserID {
			return domain.Order{}, domain.NewError(domain.ErrNotFound, "order not found")
		}
		return cloneOrder(ord, true), nil
	}
	return createdOrder, nil
}

// TrackOrder returns the caller's order after lazily advancing simulated lifecycle status.
func (e *Engine) TrackOrder(_ context.Context, p auth.Principal, in TrackOrderInput) (domain.Order, error) {
	if p.UserID == "" {
		return domain.Order{}, domain.NewError(domain.ErrUnauthenticated, "authentication required")
	}
	if strings.TrimSpace(in.OrderID) == "" {
		return domain.Order{}, domain.NewError(domain.ErrValidation, "order_id is required")
	}

	e.store.mu.Lock()
	defer e.store.mu.Unlock()

	ord, ok := e.store.orders[in.OrderID]
	if !ok || ord.UserID != p.UserID {
		return domain.Order{}, domain.NewError(domain.ErrNotFound, "order not found")
	}
	e.advanceOrderLocked(ord, e.now().UTC())
	return cloneOrder(ord, false), nil
}

// CancelOrder cancels an order owned by the caller if it has not yet reached OUT_FOR_DELIVERY.
func (e *Engine) CancelOrder(_ context.Context, p auth.Principal, in CancelOrderInput) (CancelOrderOutput, error) {
	if p.UserID == "" {
		return CancelOrderOutput{}, domain.NewError(domain.ErrUnauthenticated, "authentication required")
	}
	if strings.TrimSpace(in.OrderID) == "" {
		return CancelOrderOutput{}, domain.NewError(domain.ErrValidation, "order_id is required")
	}

	e.store.mu.Lock()
	defer e.store.mu.Unlock()

	ord, ok := e.store.orders[in.OrderID]
	if !ok || ord.UserID != p.UserID {
		return CancelOrderOutput{}, domain.NewError(domain.ErrNotFound, "order not found")
	}
	now := e.now().UTC()
	e.advanceOrderLocked(ord, now)
	if !ord.Status.CanCancel() {
		return CancelOrderOutput{}, domain.NewError(domain.ErrOrderNotCancellable, fmt.Sprintf("order in status %s cannot be cancelled", ord.Status))
	}
	ord.Status = domain.OrderStatusCancelled
	ord.Cancellable = false
	ord.UpdatedAt = now
	ord.Events = append(ord.Events, domain.OrderEvent{
		Status:     domain.OrderStatusCancelled,
		Note:       "Cancelled by user",
		OccurredAt: now,
	})
	e.recordAuditLocked(p.UserID, "order.cancel", "order", ord.OrderID, "ok", nil)

	events := make([]domain.OrderEvent, len(ord.Events))
	copy(events, ord.Events)
	return CancelOrderOutput{
		OrderID:     ord.OrderID,
		Status:      ord.Status,
		Cancellable: false,
		Events:      events,
	}, nil
}

// ListOrders returns recent orders scoped to the caller.
func (e *Engine) ListOrders(_ context.Context, p auth.Principal, limit int) ([]domain.Order, error) {
	if p.UserID == "" {
		return nil, domain.NewError(domain.ErrUnauthenticated, "authentication required")
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	e.store.mu.Lock()
	defer e.store.mu.Unlock()
	ids := e.store.ordersByU[p.UserID]
	now := e.now().UTC()
	out := make([]domain.Order, 0, len(ids))
	for i := len(ids) - 1; i >= 0 && len(out) < limit; i-- {
		ord := e.store.orders[ids[i]]
		e.advanceOrderLocked(ord, now)
		out = append(out, cloneOrder(ord, false))
	}
	return out, nil
}

// UpdateProfile updates user diet, allergens, city, name, or budget (never ApprovalMode).
func (e *Engine) UpdateProfile(_ context.Context, p auth.Principal, in UpdateProfileInput) (domain.User, error) {
	if p.UserID == "" {
		return domain.User{}, domain.NewError(domain.ErrUnauthenticated, "authentication required")
	}
	e.store.mu.Lock()
	defer e.store.mu.Unlock()
	u, ok := e.store.users[p.UserID]
	if !ok {
		return domain.User{}, domain.NewError(domain.ErrNotFound, "user not found")
	}
	if in.Name != nil && strings.TrimSpace(*in.Name) != "" {
		u.Name = strings.TrimSpace(*in.Name)
	}
	if in.Diet != nil {
		d, ok := domain.ParseDiet(string(*in.Diet))
		if !ok {
			return domain.User{}, domain.NewError(domain.ErrValidation, "invalid diet value")
		}
		u.Diet = d
	}
	if in.Allergens != nil {
		u.Allergens = nonNilStrings(policy.NormalizeAllergens(*in.Allergens))
		u.AllergenProfileCompleted = true
	}
	if in.City != nil && strings.TrimSpace(*in.City) != "" {
		u.City = strings.TrimSpace(*in.City)
	}
	if in.BudgetPaise != nil {
		if *in.BudgetPaise < 0 {
			return domain.User{}, domain.NewError(domain.ErrValidation, "budget_paise must be non-negative")
		}
		b := *in.BudgetPaise
		u.BudgetPaise = &b
	}
	e.store.users[p.UserID] = u
	e.recordAuditLocked(p.UserID, "profile.update", "user", p.UserID, "ok", nil)
	return u, nil
}

// UpsertAddress saves a delivery address scoped to the caller.
func (e *Engine) UpsertAddress(_ context.Context, p auth.Principal, addr domain.Address) (domain.Address, error) {
	if p.UserID == "" {
		return domain.Address{}, domain.NewError(domain.ErrUnauthenticated, "authentication required")
	}
	if strings.TrimSpace(addr.Label) == "" || strings.TrimSpace(addr.Line1) == "" || strings.TrimSpace(addr.City) == "" {
		return domain.Address{}, domain.NewError(domain.ErrValidation, "label, line1, and city are required")
	}
	e.store.mu.Lock()
	defer e.store.mu.Unlock()
	if e.store.addresses[p.UserID] == nil {
		e.store.addresses[p.UserID] = make(map[string]domain.Address)
	}
	if addr.ID == "" {
		addr.ID = newID("addr_")
	} else if existing, ok := e.store.addresses[p.UserID][addr.ID]; !ok {
		return domain.Address{}, domain.NewError(domain.ErrNotFound, "address not found")
	} else {
		addr.ID = existing.ID
	}
	addr.UserID = p.UserID
	if addr.IsDefault {
		for id, a := range e.store.addresses[p.UserID] {
			a.IsDefault = false
			e.store.addresses[p.UserID][id] = a
		}
	}
	e.store.addresses[p.UserID][addr.ID] = addr
	return addr, nil
}

// GetUser returns the caller's profile.
func (e *Engine) GetUser(_ context.Context, p auth.Principal) (domain.User, error) {
	if p.UserID == "" {
		return domain.User{}, domain.NewError(domain.ErrUnauthenticated, "authentication required")
	}
	u, ok := e.store.GetUser(p.UserID)
	if !ok {
		return domain.User{}, domain.NewError(domain.ErrNotFound, "user not found")
	}
	return u, nil
}

// ListAddresses returns all saved delivery addresses scoped to the caller.
func (e *Engine) ListAddresses(_ context.Context, p auth.Principal) ([]domain.Address, error) {
	if p.UserID == "" {
		return nil, domain.NewError(domain.ErrUnauthenticated, "authentication required")
	}
	e.store.mu.RLock()
	defer e.store.mu.RUnlock()
	addrs := e.store.addresses[p.UserID]
	out := make([]domain.Address, 0, len(addrs))
	for _, a := range addrs {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IsDefault != out[j].IsDefault {
			return out[i].IsDefault
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// DeleteAddress removes a saved delivery address owned by the caller.
func (e *Engine) DeleteAddress(_ context.Context, p auth.Principal, id string) error {
	if p.UserID == "" {
		return domain.NewError(domain.ErrUnauthenticated, "authentication required")
	}
	e.store.mu.Lock()
	defer e.store.mu.Unlock()
	addrs := e.store.addresses[p.UserID]
	if _, ok := addrs[id]; !ok {
		return domain.NewError(domain.ErrNotFound, "address not found")
	}
	delete(addrs, id)
	return nil
}

// GetRestaurant returns a single restaurant by ID.
func (e *Engine) GetRestaurant(_ context.Context, id string) (domain.Restaurant, error) {
	r, ok := e.store.GetRestaurant(id)
	if !ok {
		return domain.Restaurant{}, domain.NewError(domain.ErrNotFound, "restaurant not found")
	}
	return r, nil
}

func (e *Engine) buildCartLocked(cart *storedCart, user domain.User) domain.Cart {
	out := domain.Cart{
		CartID:   cart.cartID,
		UserID:   cart.userID,
		Revision: cart.revision,
		Items:    []domain.CartItem{},
	}
	if cart.restaurantID != "" {
		if r, ok := e.store.restaurants[cart.restaurantID]; ok {
			rid := r.ID
			rname := r.Name
			out.RestaurantID = &rid
			out.RestaurantName = &rname
			out.RestaurantOpen = r.IsOpen
		}
	}

	keys := make([]string, 0, len(cart.items))
	for k := range cart.items {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var subtotal domain.Money
	for _, k := range keys {
		line := cart.items[k]
		d := e.store.dishes[line.dishID]
		chk := policy.CheckDish(user, d)
		reasons := chk.Reasons
		if reasons == nil {
			reasons = []string{}
		}
		lineTotal := d.PricePaise * int64(line.quantity)
		subtotal += domain.Money(lineTotal)
		out.Items = append(out.Items, domain.CartItem{
			DishID:         d.ID,
			Name:           d.Name,
			Quantity:       line.quantity,
			UnitPricePaise: d.PricePaise,
			LineTotalPaise: lineTotal,
			Safe:           chk.Safe,
			UnsafeReasons:  reasons,
		})
	}
	out.Pricing = domain.ComputePricing(subtotal)
	return out
}

func (e *Engine) validateAndSnapshotLocked(cart *storedCart, user domain.User) (domain.Cart, int, error) {
	built := e.buildCartLocked(cart, user)
	maxPrep := 0
	for _, it := range built.Items {
		d := e.store.dishes[it.DishID]
		if d.PrepMinutes > maxPrep {
			maxPrep = d.PrepMinutes
		}
		if !it.Safe {
			chk := policy.CheckDish(user, d)
			return domain.Cart{}, 0, domain.NewErrorWithReasons(chk.Code, strings.Join(chk.Reasons, "; "), chk.Reasons)
		}
	}
	return built, maxPrep, nil
}

// advanceOrderLocked lazily moves an order along PLACED->ACCEPTED->PREPARING->OUT_FOR_DELIVERY->DELIVERED.
// Base milestone intervals (seconds at SIM_SPEED=1): 60s, 180s, 360s, 600s.
func (e *Engine) advanceOrderLocked(ord *domain.Order, now time.Time) {
	if ord.Status == domain.OrderStatusCancelled || ord.Status == domain.OrderStatusDelivered {
		ord.Cancellable = false
		return
	}
	elapsed := now.Sub(ord.CreatedAt).Seconds() * e.simSpeed
	stages := []struct {
		status domain.OrderStatus
		atSec  float64
		note   string
	}{
		{domain.OrderStatusAccepted, 60, "Restaurant accepted order"},
		{domain.OrderStatusPreparing, 180, "Kitchen is preparing your food"},
		{domain.OrderStatusOutForDelivery, 360, "Order is out for delivery"},
		{domain.OrderStatusDelivered, 600, "Order delivered"},
	}

	seen := make(map[domain.OrderStatus]bool, len(ord.Events))
	for _, ev := range ord.Events {
		seen[ev.Status] = true
	}
	for _, st := range stages {
		if elapsed >= st.atSec && !seen[st.status] {
			ts := ord.CreatedAt.Add(time.Duration(st.atSec/e.simSpeed) * time.Second)
			ord.Events = append(ord.Events, domain.OrderEvent{
				Status:     st.status,
				Note:       st.note,
				OccurredAt: ts,
			})
			ord.Status = st.status
			ord.UpdatedAt = now
		}
	}
	ord.Cancellable = ord.Status.CanCancel()
}

func (e *Engine) recordAuditLocked(actorID, action, entityType, entityID, outcome string, meta map[string]string) {
	e.store.audits = append(e.store.audits, domain.AuditEntry{
		ID:         newID("aud_"),
		ActorID:    actorID,
		Action:     action,
		EntityType: entityType,
		EntityID:   entityID,
		Outcome:    outcome,
		Metadata:   meta,
		OccurredAt: e.now().UTC(),
	})
}

func cloneOrder(ord *domain.Order, replayed bool) domain.Order {
	cp := *ord
	cp.Replayed = replayed
	cp.Items = make([]domain.CartItem, len(ord.Items))
	copy(cp.Items, ord.Items)
	cp.Events = make([]domain.OrderEvent, len(ord.Events))
	copy(cp.Events, ord.Events)
	return cp
}

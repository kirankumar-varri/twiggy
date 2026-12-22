package commerce

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kirankumar-varri/twiggy/internal/approval"
	"github.com/kirankumar-varri/twiggy/internal/auth"
	"github.com/kirankumar-varri/twiggy/internal/domain"
	"github.com/kirankumar-varri/twiggy/internal/platform"
	"github.com/kirankumar-varri/twiggy/internal/policy"
)

const catalogCacheTTL = 60 * time.Second

type catalogSnapshot struct {
	restaurants []domain.Restaurant
	restByID    map[string]domain.Restaurant
	dishesByR   map[string][]domain.Dish
	loadedAt    time.Time
}

// PostgresStore implements commerce.Service and app/GraphQL/seed persistence against PostgreSQL.
// All SQL is strictly parameterized and uses integer paise for money.
type PostgresStore struct {
	pool      *pgxpool.Pool
	approvals *approval.PostgresService
	simSpeed  float64
	now       func() time.Time

	catMu sync.RWMutex
	cat   *catalogSnapshot // read-only public catalog only; never caches user, cart, approval, or order data.
}

func (s *PostgresStore) invalidateCatalogCache() {
	s.catMu.Lock()
	s.cat = nil
	s.catMu.Unlock()
}

func (s *PostgresStore) loadCatalog(ctx context.Context) (*catalogSnapshot, error) {
	now := s.now()
	s.catMu.RLock()
	if s.cat != nil && now.Sub(s.cat.loadedAt) < catalogCacheTTL {
		snap := s.cat
		s.catMu.RUnlock()
		return snap, nil
	}
	s.catMu.RUnlock()

	rows, err := s.pool.Query(ctx, `
		SELECT id, name, city, cuisine, untrusted_description, description_flagged,
		       lat, lng, rating, open_hours, is_open, price_band
		FROM restaurants
		ORDER BY rating DESC, id ASC
	`)
	if err != nil {
		return nil, platform.MapPGError(err)
	}
	var rests []domain.Restaurant
	restByID := make(map[string]domain.Restaurant)
	rids := make([]string, 0)
	for rows.Next() {
		var r domain.Restaurant
		if err := rows.Scan(&r.ID, &r.Name, &r.City, &r.Cuisine, &r.UntrustedDescription, &r.DescriptionFlagged,
			&r.Lat, &r.Lng, &r.Rating, &r.OpenHours, &r.IsOpen, &r.PriceBand); err != nil {
			rows.Close()
			return nil, platform.MapPGError(err)
		}
		rests = append(rests, r)
		restByID[r.ID] = r
		rids = append(rids, r.ID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, platform.MapPGError(err)
	}

	dishesByR := make(map[string][]domain.Dish)
	if len(rids) > 0 {
		dishesByR, err = s.loadDishesByRestaurants(ctx, rids)
		if err != nil {
			return nil, err
		}
	}
	snap := &catalogSnapshot{
		restaurants: rests,
		restByID:    restByID,
		dishesByR:   dishesByR,
		loadedAt:    now,
	}
	s.catMu.Lock()
	s.cat = snap
	s.catMu.Unlock()
	return snap, nil
}

// Compile-time check ensuring PostgresStore satisfies the 8-tool MCP Service interface.
var _ Service = (*PostgresStore)(nil)

// NewPostgresStore constructs a PostgreSQL-backed commerce engine/store.
func NewPostgresStore(pool *pgxpool.Pool, approvals *approval.PostgresService, simSpeed float64) *PostgresStore {
	if approvals == nil {
		approvals = approval.NewPostgresService(pool)
	}
	if simSpeed <= 0 {
		simSpeed = 1.0
	}
	return &PostgresStore{
		pool:      pool,
		approvals: approvals,
		simSpeed:  simSpeed,
		now:       time.Now,
	}
}

// SetClock overrides time lookup for deterministic tests.
func (s *PostgresStore) SetClock(fn func() time.Time) {
	if fn != nil {
		s.now = fn
	}
}

// UpsertRestaurant idempotently inserts or updates a restaurant using ON CONFLICT (id) DO UPDATE.
func (s *PostgresStore) UpsertRestaurant(ctx context.Context, r domain.Restaurant) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO restaurants (
			id, name, city, cuisine, untrusted_description, description_flagged,
			lat, lng, rating, open_hours, is_open, price_band, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6,
			$7, $8, $9, $10, $11, $12, NOW()
		)
		ON CONFLICT (id) DO UPDATE SET
			name = EXCLUDED.name,
			city = EXCLUDED.city,
			cuisine = EXCLUDED.cuisine,
			untrusted_description = EXCLUDED.untrusted_description,
			description_flagged = EXCLUDED.description_flagged,
			lat = EXCLUDED.lat,
			lng = EXCLUDED.lng,
			rating = EXCLUDED.rating,
			open_hours = EXCLUDED.open_hours,
			is_open = EXCLUDED.is_open,
			price_band = EXCLUDED.price_band,
			updated_at = NOW()
	`, r.ID, r.Name, r.City, r.Cuisine, r.UntrustedDescription, r.DescriptionFlagged,
		r.Lat, r.Lng, r.Rating, r.OpenHours, r.IsOpen, r.PriceBand)
	if err != nil {
		return platform.MapPGError(err)
	}
	s.invalidateCatalogCache()
	return nil
}

// UpsertDish idempotently inserts or updates a dish using ON CONFLICT (id) DO UPDATE.
func (s *PostgresStore) UpsertDish(ctx context.Context, d domain.Dish) error {
	allergens := nonNilStrings(d.Allergens)
	mayContain := nonNilStrings(d.MayContain)
	_, err := s.pool.Exec(ctx, `
		INSERT INTO dishes (
			id, restaurant_id, name, description, ingredients,
			veg_type, jain_friendly, spice_level, allergens, may_contain,
			allergen_status, price_paise, prep_minutes, rating, updated_at
		) VALUES (
			$1, $2, $3, $4, $5,
			$6, $7, $8, $9, $10,
			$11, $12, $13, $14, NOW()
		)
		ON CONFLICT (id) DO UPDATE SET
			restaurant_id = EXCLUDED.restaurant_id,
			name = EXCLUDED.name,
			description = EXCLUDED.description,
			ingredients = EXCLUDED.ingredients,
			veg_type = EXCLUDED.veg_type,
			jain_friendly = EXCLUDED.jain_friendly,
			spice_level = EXCLUDED.spice_level,
			allergens = EXCLUDED.allergens,
			may_contain = EXCLUDED.may_contain,
			allergen_status = EXCLUDED.allergen_status,
			price_paise = EXCLUDED.price_paise,
			prep_minutes = EXCLUDED.prep_minutes,
			rating = EXCLUDED.rating,
			updated_at = NOW()
	`, d.ID, d.RestaurantID, d.Name, d.Description, d.Ingredients,
		string(d.VegType), d.JainFriendly, d.SpiceLevel, allergens, mayContain,
		string(d.AllergenStatus), d.PricePaise, d.PrepMinutes, d.Rating)
	if err != nil {
		return platform.MapPGError(err)
	}
	s.invalidateCatalogCache()
	return nil
}

// UpsertIngestFinding idempotently stores a quarantined untrusted-text finding.
func (s *PostgresStore) UpsertIngestFinding(ctx context.Context, f domain.IngestFinding) error {
	id := f.ID
	if id == "" {
		id = f.EntityType + "|" + f.EntityID + "|" + f.Field + "|" + f.Rule
	}
	createdAt := f.CreatedAt
	if createdAt.IsZero() {
		createdAt = s.now().UTC()
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO ingest_findings (id, entity_type, entity_id, field, rule, raw_text, sanitised, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (id) DO UPDATE SET
			raw_text = EXCLUDED.raw_text,
			sanitised = EXCLUDED.sanitised
	`, id, f.EntityType, f.EntityID, f.Field, f.Rule, f.RawText, f.Sanitised, createdAt)
	if err != nil {
		return platform.MapPGError(err)
	}
	return nil
}

// UpsertUser inserts or updates a user profile (primarily for tests/fixtures).
func (s *PostgresStore) UpsertUser(ctx context.Context, u domain.User) error {
	email := strings.TrimSpace(u.Email)
	if email == "" {
		email = u.ID + "@local.invalid"
	}
	diet := u.Diet
	if diet == "" {
		diet = domain.DietVeg
	}
	mode := u.ApprovalMode
	if mode == "" {
		mode = domain.ApprovalModeExplicitApp
	}
	kind := u.Kind
	if kind == "" {
		kind = domain.PrincipalKindUser
	}
	now := s.now().UTC()
	_, err := s.pool.Exec(ctx, `
		INSERT INTO users (id, email, name, kind, diet, allergens, allergen_profile_completed, city, budget_paise, approval_mode, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $11)
		ON CONFLICT (id) DO UPDATE SET
			name = EXCLUDED.name,
			diet = EXCLUDED.diet,
			allergens = EXCLUDED.allergens,
			allergen_profile_completed = EXCLUDED.allergen_profile_completed,
			city = EXCLUDED.city,
			budget_paise = EXCLUDED.budget_paise,
			approval_mode = EXCLUDED.approval_mode,
			updated_at = NOW()
	`, u.ID, email, u.Name, string(kind), string(diet), nonNilStrings(u.Allergens), u.AllergenProfileCompleted, u.City, u.BudgetPaise, string(mode), now)
	if err != nil {
		return platform.MapPGError(err)
	}
	return nil
}

const seedBatchSize = 250

// UpsertRestaurantsBatch idempotently upserts restaurants in pipelined batches.
func (s *PostgresStore) UpsertRestaurantsBatch(ctx context.Context, items []domain.Restaurant) error {
	for start := 0; start < len(items); start += seedBatchSize {
		end := start + seedBatchSize
		if end > len(items) {
			end = len(items)
		}
		var b pgx.Batch
		for _, r := range items[start:end] {
			b.Queue(`
				INSERT INTO restaurants (
					id, name, city, cuisine, untrusted_description, description_flagged,
					lat, lng, rating, open_hours, is_open, price_band, updated_at
				) VALUES (
					$1, $2, $3, $4, $5, $6,
					$7, $8, $9, $10, $11, $12, NOW()
				)
				ON CONFLICT (id) DO UPDATE SET
					name = EXCLUDED.name,
					city = EXCLUDED.city,
					cuisine = EXCLUDED.cuisine,
					untrusted_description = EXCLUDED.untrusted_description,
					description_flagged = EXCLUDED.description_flagged,
					lat = EXCLUDED.lat,
					lng = EXCLUDED.lng,
					rating = EXCLUDED.rating,
					open_hours = EXCLUDED.open_hours,
					is_open = EXCLUDED.is_open,
					price_band = EXCLUDED.price_band,
					updated_at = NOW()
			`, r.ID, r.Name, r.City, r.Cuisine, r.UntrustedDescription, r.DescriptionFlagged,
				r.Lat, r.Lng, r.Rating, r.OpenHours, r.IsOpen, r.PriceBand)
		}
		br := s.pool.SendBatch(ctx, &b)
		for range items[start:end] {
			if _, err := br.Exec(); err != nil {
				_ = br.Close()
				return platform.MapPGError(err)
			}
		}
		if err := br.Close(); err != nil {
			return platform.MapPGError(err)
		}
	}
	s.invalidateCatalogCache()
	return nil
}

// UpsertDishesBatch idempotently upserts dishes in pipelined batches.
func (s *PostgresStore) UpsertDishesBatch(ctx context.Context, items []domain.Dish) error {
	for start := 0; start < len(items); start += seedBatchSize {
		end := start + seedBatchSize
		if end > len(items) {
			end = len(items)
		}
		var b pgx.Batch
		for _, d := range items[start:end] {
			b.Queue(`
				INSERT INTO dishes (
					id, restaurant_id, name, description, ingredients,
					veg_type, jain_friendly, spice_level, allergens, may_contain,
					allergen_status, price_paise, prep_minutes, rating, updated_at
				) VALUES (
					$1, $2, $3, $4, $5,
					$6, $7, $8, $9, $10,
					$11, $12, $13, $14, NOW()
				)
				ON CONFLICT (id) DO UPDATE SET
					restaurant_id = EXCLUDED.restaurant_id,
					name = EXCLUDED.name,
					description = EXCLUDED.description,
					ingredients = EXCLUDED.ingredients,
					veg_type = EXCLUDED.veg_type,
					jain_friendly = EXCLUDED.jain_friendly,
					spice_level = EXCLUDED.spice_level,
					allergens = EXCLUDED.allergens,
					may_contain = EXCLUDED.may_contain,
					allergen_status = EXCLUDED.allergen_status,
					price_paise = EXCLUDED.price_paise,
					prep_minutes = EXCLUDED.prep_minutes,
					rating = EXCLUDED.rating,
					updated_at = NOW()
			`, d.ID, d.RestaurantID, d.Name, d.Description, d.Ingredients,
				string(d.VegType), d.JainFriendly, d.SpiceLevel, nonNilStrings(d.Allergens), nonNilStrings(d.MayContain),
				string(d.AllergenStatus), d.PricePaise, d.PrepMinutes, d.Rating)
		}
		br := s.pool.SendBatch(ctx, &b)
		for range items[start:end] {
			if _, err := br.Exec(); err != nil {
				_ = br.Close()
				return platform.MapPGError(err)
			}
		}
		if err := br.Close(); err != nil {
			return platform.MapPGError(err)
		}
	}
	s.invalidateCatalogCache()
	return nil
}

// UpsertIngestFindingsBatch idempotently upserts ingest findings in pipelined batches.
func (s *PostgresStore) UpsertIngestFindingsBatch(ctx context.Context, items []domain.IngestFinding) error {
	for start := 0; start < len(items); start += seedBatchSize {
		end := start + seedBatchSize
		if end > len(items) {
			end = len(items)
		}
		var b pgx.Batch
		for _, f := range items[start:end] {
			id := f.ID
			if id == "" {
				id = f.EntityType + "|" + f.EntityID + "|" + f.Field + "|" + f.Rule
			}
			createdAt := f.CreatedAt
			if createdAt.IsZero() {
				createdAt = s.now().UTC()
			}
			b.Queue(`
				INSERT INTO ingest_findings (id, entity_type, entity_id, field, rule, raw_text, sanitised, created_at)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
				ON CONFLICT (id) DO UPDATE SET
					raw_text = EXCLUDED.raw_text,
					sanitised = EXCLUDED.sanitised
			`, id, f.EntityType, f.EntityID, f.Field, f.Rule, f.RawText, f.Sanitised, createdAt)
		}
		br := s.pool.SendBatch(ctx, &b)
		for range items[start:end] {
			if _, err := br.Exec(); err != nil {
				_ = br.Close()
				return platform.MapPGError(err)
			}
		}
		if err := br.Close(); err != nil {
			return platform.MapPGError(err)
		}
	}
	return nil
}

// RestaurantCount returns the total number of restaurants stored.
func (s *PostgresStore) RestaurantCount(ctx context.Context) (int, error) {
	var n int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM restaurants`).Scan(&n); err != nil {
		return 0, platform.MapPGError(err)
	}
	return n, nil
}

// DishCount returns the total number of dishes stored.
func (s *PostgresStore) DishCount(ctx context.Context) (int, error) {
	var n int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM dishes`).Scan(&n); err != nil {
		return 0, platform.MapPGError(err)
	}
	return n, nil
}

// GetRestaurant returns a single restaurant by ID.
func (s *PostgresStore) GetRestaurant(ctx context.Context, id string) (domain.Restaurant, error) {
	var r domain.Restaurant
	err := s.pool.QueryRow(ctx, `
		SELECT id, name, city, cuisine, untrusted_description, description_flagged,
		       lat, lng, rating, open_hours, is_open, price_band
		FROM restaurants
		WHERE id = $1
	`, id).Scan(
		&r.ID, &r.Name, &r.City, &r.Cuisine, &r.UntrustedDescription, &r.DescriptionFlagged,
		&r.Lat, &r.Lng, &r.Rating, &r.OpenHours, &r.IsOpen, &r.PriceBand,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Restaurant{}, domain.NewError(domain.ErrNotFound, "restaurant not found")
		}
		return domain.Restaurant{}, platform.MapPGError(err)
	}
	return r, nil
}

// SearchRestaurants filters catalog restaurants using the caller's profile diet/allergens by default.
func (s *PostgresStore) SearchRestaurants(ctx context.Context, p auth.Principal, in SearchRestaurantsInput) (SearchRestaurantsOutput, error) {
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

	user, err := s.loadUser(ctx, s.pool, p.UserID)
	if err != nil {
		return SearchRestaurantsOutput{}, err
	}
	addr, err := s.defaultAddress(ctx, s.pool, p.UserID)
	if err != nil {
		return SearchRestaurantsOutput{}, err
	}

	openOnly := in.OpenOnly == nil || *in.OpenOnly
	cityFilter := strings.ToLower(strings.TrimSpace(in.City))
	cuisineFilter := strings.ToLower(strings.TrimSpace(in.Cuisine))
	q := strings.ToLower(strings.TrimSpace(in.Query))

	snap, err := s.loadCatalog(ctx)
	if err != nil {
		return SearchRestaurantsOutput{}, err
	}
	var rests []domain.Restaurant
	for _, r := range snap.restaurants {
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
		rests = append(rests, r)
	}
	if len(rests) == 0 {
		return SearchRestaurantsOutput{Restaurants: []RestaurantSummary{}, TotalReturned: 0}, nil
	}
	dishesByR := snap.dishesByR

	effectiveUser := user
	if in.JainOnly != nil && *in.JainOnly {
		effectiveUser.Diet = domain.DietJain
	} else if in.VegOnly != nil && *in.VegOnly && effectiveUser.Diet != domain.DietJain {
		effectiveUser.Diet = domain.DietVeg
	}

	browseUser := effectiveUser
	browseUser.AllergenProfileCompleted = true

	results := []RestaurantSummary{}
	for _, r := range rests {
		minPrep := 0
		matchedDish := false
		nameOrCuisineHit := q == "" ||
			strings.Contains(strings.ToLower(r.Name), q) ||
			strings.Contains(strings.ToLower(r.Cuisine), q)

		for _, d := range dishesByR[r.ID] {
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
	return SearchRestaurantsOutput{
		Restaurants:   results,
		TotalReturned: len(results),
	}, nil
}

// GetMenu returns a restaurant menu enriched with per-dish safety flags and reasons.
func (s *PostgresStore) GetMenu(ctx context.Context, p auth.Principal, in GetMenuInput) (GetMenuOutput, error) {
	if p.UserID == "" {
		return GetMenuOutput{}, domain.NewError(domain.ErrUnauthenticated, "authentication required")
	}
	if strings.TrimSpace(in.RestaurantID) == "" {
		return GetMenuOutput{}, domain.NewError(domain.ErrValidation, "restaurant_id is required")
	}

	user, err := s.loadUser(ctx, s.pool, p.UserID)
	if err != nil {
		return GetMenuOutput{}, err
	}
	snap, err := s.loadCatalog(ctx)
	if err != nil {
		return GetMenuOutput{}, err
	}
	r, ok := snap.restByID[in.RestaurantID]
	if !ok {
		return GetMenuOutput{}, domain.NewError(domain.ErrNotFound, "restaurant not found")
	}
	dishesByR := snap.dishesByR

	browseUser := user
	browseUser.AllergenProfileCompleted = true

	outDishes := make([]MenuDish, 0, len(dishesByR[r.ID]))
	hiddenCount := 0
	hiddenUnverified := 0
	for _, d := range dishesByR[r.ID] {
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
		reasons := nonNilStrings(chk.Reasons)
		outDishes = append(outDishes, MenuDish{
			ID:             d.ID,
			Name:           d.Name,
			VegType:        d.VegType,
			JainFriendly:   d.JainFriendly,
			SpiceLevel:     d.SpiceLevel,
			Allergens:      nonNilStrings(d.Allergens),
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
		Dishes:                outDishes,
	}, nil
}

// AddToCart validates dish existence, open status, single-restaurant constraint, qty/line caps, safety, and budget.
func (s *PostgresStore) AddToCart(ctx context.Context, p auth.Principal, in AddToCartInput) (domain.Cart, error) {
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

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.Cart{}, platform.MapPGError(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	user, err := s.loadUser(ctx, tx, p.UserID)
	if err != nil {
		return domain.Cart{}, err
	}
	dish, rest, err := s.loadDishAndRestaurant(ctx, tx, in.DishID)
	if err != nil {
		return domain.Cart{}, err
	}
	if !rest.IsOpen {
		s.writeAuditTx(ctx, tx, p.UserID, "cart.add", "restaurant", rest.ID, "denied", map[string]string{"reason": "restaurant_closed"})
		_ = tx.Commit(ctx)
		return domain.Cart{}, domain.NewError(domain.ErrRestaurantClosed, fmt.Sprintf("%s is currently closed", rest.Name))
	}

	chk := policy.CheckDish(user, dish)
	if !chk.Safe {
		s.writeAuditTx(ctx, tx, p.UserID, "policy.violation", "dish", dish.ID, "denied", map[string]string{"code": string(chk.Code)})
		_ = tx.Commit(ctx)
		return domain.Cart{}, domain.NewErrorWithReasons(chk.Code, strings.Join(chk.Reasons, "; "), chk.Reasons)
	}

	cartID, cartRestID, cartRev, lines, err := s.getOrCreateCartForUpdate(ctx, tx, p.UserID)
	if err != nil {
		return domain.Cart{}, err
	}
	if len(lines) > 0 && cartRestID != "" && cartRestID != rest.ID {
		return domain.Cart{}, domain.NewError(domain.ErrCartRestaurantConflict, "cart already contains items from another restaurant")
	}

	existingQty := 0
	hasLine := false
	var prospectiveSubtotal domain.Money
	for _, ln := range lines {
		q := ln.quantity
		if ln.dishID == dish.ID {
			hasLine = true
			existingQty = ln.quantity
			q = ln.quantity + qty
		}
		prospectiveSubtotal += domain.Money(ln.dish.PricePaise) * domain.Money(q)
	}
	newQty := existingQty + qty
	if newQty > MaxCartQuantityPerLine {
		return domain.Cart{}, domain.NewError(domain.ErrCartLimitExceeded, "line quantity cannot exceed 10")
	}
	if !hasLine && len(lines) >= MaxCartLines {
		return domain.Cart{}, domain.NewError(domain.ErrCartLimitExceeded, "cart cannot exceed 25 distinct lines")
	}
	if !hasLine {
		prospectiveSubtotal += domain.Money(dish.PricePaise) * domain.Money(newQty)
	}
	pricing := domain.ComputePricing(prospectiveSubtotal)
	if err := policy.CheckBudget(user, domain.Money(pricing.PayableTotalPaise)); err != nil {
		s.writeAuditTx(ctx, tx, p.UserID, "policy.violation", "cart", cartID, "denied", map[string]string{"code": string(err.Code)})
		_ = tx.Commit(ctx)
		return domain.Cart{}, err
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO cart_items (cart_id, dish_id, quantity, unit_price_paise)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (cart_id, dish_id) DO UPDATE SET
			quantity = EXCLUDED.quantity,
			unit_price_paise = EXCLUDED.unit_price_paise
	`, cartID, dish.ID, newQty, dish.PricePaise); err != nil {
		return domain.Cart{}, platform.MapPGError(err)
	}

	newRev := cartRev + 1
	if _, err := tx.Exec(ctx, `
		UPDATE carts SET restaurant_id = $1, revision = $2, updated_at = NOW() WHERE id = $3
	`, rest.ID, newRev, cartID); err != nil {
		return domain.Cart{}, platform.MapPGError(err)
	}

	cart, err := s.buildCart(ctx, tx, p.UserID, cartID, rest.ID, newRev, user)
	if err != nil {
		return domain.Cart{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Cart{}, platform.MapPGError(err)
	}
	return cart, nil
}

// UpdateCartItem adjusts quantity (0 removes the line).
func (s *PostgresStore) UpdateCartItem(ctx context.Context, p auth.Principal, dishID string, quantity int) (domain.Cart, error) {
	if p.UserID == "" {
		return domain.Cart{}, domain.NewError(domain.ErrUnauthenticated, "authentication required")
	}
	if quantity < 0 || quantity > MaxCartQuantityPerLine {
		return domain.Cart{}, domain.NewError(domain.ErrCartLimitExceeded, "quantity must be between 0 and 10")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.Cart{}, platform.MapPGError(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	user, err := s.loadUser(ctx, tx, p.UserID)
	if err != nil {
		return domain.Cart{}, err
	}
	cartID, cartRestID, cartRev, lines, err := s.getOrCreateCartForUpdate(ctx, tx, p.UserID)
	if err != nil {
		return domain.Cart{}, err
	}
	found := false
	var targetDish domain.Dish
	for _, ln := range lines {
		if ln.dishID == dishID {
			found = true
			targetDish = ln.dish
			break
		}
	}
	if !found {
		return domain.Cart{}, domain.NewError(domain.ErrNotFound, "dish not found in cart")
	}

	newRev := cartRev + 1
	newRestID := cartRestID
	if quantity == 0 {
		if _, err := tx.Exec(ctx, `DELETE FROM cart_items WHERE cart_id = $1 AND dish_id = $2`, cartID, dishID); err != nil {
			return domain.Cart{}, platform.MapPGError(err)
		}
		if len(lines) == 1 {
			newRestID = ""
		}
	} else {
		chk := policy.CheckDish(user, targetDish)
		if !chk.Safe {
			return domain.Cart{}, domain.NewErrorWithReasons(chk.Code, strings.Join(chk.Reasons, "; "), chk.Reasons)
		}
		var subtotal domain.Money
		for _, ln := range lines {
			q := ln.quantity
			if ln.dishID == dishID {
				q = quantity
			}
			subtotal += domain.Money(ln.dish.PricePaise) * domain.Money(q)
		}
		pricing := domain.ComputePricing(subtotal)
		if err := policy.CheckBudget(user, domain.Money(pricing.PayableTotalPaise)); err != nil {
			return domain.Cart{}, err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE cart_items SET quantity = $1, unit_price_paise = $2 WHERE cart_id = $3 AND dish_id = $4
		`, quantity, targetDish.PricePaise, cartID, dishID); err != nil {
			return domain.Cart{}, platform.MapPGError(err)
		}
	}

	if _, err := tx.Exec(ctx, `
		UPDATE carts SET restaurant_id = $1, revision = $2, updated_at = NOW() WHERE id = $3
	`, nullIfEmpty(newRestID), newRev, cartID); err != nil {
		return domain.Cart{}, platform.MapPGError(err)
	}

	cart, err := s.buildCart(ctx, tx, p.UserID, cartID, newRestID, newRev, user)
	if err != nil {
		return domain.Cart{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Cart{}, platform.MapPGError(err)
	}
	return cart, nil
}

// ClearCart empties the caller's cart and increments revision.
func (s *PostgresStore) ClearCart(ctx context.Context, p auth.Principal) (domain.Cart, error) {
	if p.UserID == "" {
		return domain.Cart{}, domain.NewError(domain.ErrUnauthenticated, "authentication required")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.Cart{}, platform.MapPGError(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	user, err := s.loadUser(ctx, tx, p.UserID)
	if err != nil {
		return domain.Cart{}, err
	}
	cartID, _, cartRev, _, err := s.getOrCreateCartForUpdate(ctx, tx, p.UserID)
	if err != nil {
		return domain.Cart{}, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM cart_items WHERE cart_id = $1`, cartID); err != nil {
		return domain.Cart{}, platform.MapPGError(err)
	}
	newRev := cartRev + 1
	if _, err := tx.Exec(ctx, `UPDATE carts SET restaurant_id = NULL, revision = $1, updated_at = NOW() WHERE id = $2`, newRev, cartID); err != nil {
		return domain.Cart{}, platform.MapPGError(err)
	}
	cart, err := s.buildCart(ctx, tx, p.UserID, cartID, "", newRev, user)
	if err != nil {
		return domain.Cart{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Cart{}, platform.MapPGError(err)
	}
	return cart, nil
}

// ViewCart returns the caller's current server-authoritative cart.
func (s *PostgresStore) ViewCart(ctx context.Context, p auth.Principal) (domain.Cart, error) {
	if p.UserID == "" {
		return domain.Cart{}, domain.NewError(domain.ErrUnauthenticated, "authentication required")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.Cart{}, platform.MapPGError(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	user, err := s.loadUser(ctx, tx, p.UserID)
	if err != nil {
		return domain.Cart{}, err
	}
	cartID, cartRestID, cartRev, _, err := s.getOrCreateCartForUpdate(ctx, tx, p.UserID)
	if err != nil {
		return domain.Cart{}, err
	}
	cart, err := s.buildCart(ctx, tx, p.UserID, cartID, cartRestID, cartRev, user)
	if err != nil {
		return domain.Cart{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Cart{}, platform.MapPGError(err)
	}
	return cart, nil
}

// PreviewOrder validates the current cart and creates a PENDING, 5-minute single-use approval record.
func (s *PostgresStore) PreviewOrder(ctx context.Context, p auth.Principal, in PreviewOrderInput) (domain.OrderPreview, error) {
	if p.UserID == "" {
		return domain.OrderPreview{}, domain.NewError(domain.ErrUnauthenticated, "authentication required")
	}

	user, err := s.loadUser(ctx, s.pool, p.UserID)
	if err != nil {
		return domain.OrderPreview{}, err
	}
	cartID, cartRestID, cartRev, lines, err := s.readCartSnapshot(ctx, s.pool, p.UserID)
	if err != nil {
		return domain.OrderPreview{}, err
	}
	if cartID == "" || len(lines) == 0 || cartRestID == "" {
		return domain.OrderPreview{}, domain.NewError(domain.ErrCartEmpty, "cart is empty")
	}
	rest, err := s.GetRestaurant(ctx, cartRestID)
	if err != nil {
		return domain.OrderPreview{}, err
	}
	if !rest.IsOpen {
		return domain.OrderPreview{}, domain.NewError(domain.ErrRestaurantClosed, fmt.Sprintf("%s is currently closed", rest.Name))
	}

	var addr *domain.Address
	addrID := ""
	addrLabel := user.City
	if in.AddressID != "" {
		a, err := s.loadAddress(ctx, s.pool, p.UserID, in.AddressID)
		if err != nil {
			return domain.OrderPreview{}, err
		}
		addr = &a
		addrID = a.ID
		addrLabel = a.Label
	} else {
		a, err := s.defaultAddress(ctx, s.pool, p.UserID)
		if err != nil {
			return domain.OrderPreview{}, err
		}
		if a != nil {
			addr = a
			addrID = a.ID
			addrLabel = a.Label
		}
	}

	items, pricing, maxPrep, err := validateLines(lines, user)
	if err != nil {
		return domain.OrderPreview{}, err
	}
	if err := policy.CheckBudget(user, domain.Money(pricing.PayableTotalPaise)); err != nil {
		return domain.OrderPreview{}, err
	}

	eta, basis := ComputeETA(maxPrep, rest.Lat, rest.Lng, rest.City, addr)
	return s.approvals.CreatePreview(ctx, approval.CreateInput{
		UserID:         p.UserID,
		CartID:         cartID,
		CartRevision:   cartRev,
		RestaurantID:   rest.ID,
		RestaurantName: rest.Name,
		AddressID:      addrID,
		AddressLabel:   addrLabel,
		Items:          items,
		Pricing:        pricing,
		ETAMinutes:     eta,
		ETABasis:       basis,
	})
}

// ApproveOrder is exposed only to authenticated app/runtime channels (never to MCP tools).
func (s *PostgresStore) ApproveOrder(ctx context.Context, p auth.Principal, confirmationID, channel string, acknowledgeHighValue bool) (domain.OrderPreview, error) {
	return s.approvals.Approve(ctx, p, confirmationID, channel, acknowledgeHighValue)
}

// PlaceOrder atomically consumes a single-use approval inside a single PostgreSQL transaction,
// re-checking cart revision/hash, restaurant open status, policy safety, and budget, inserting the order
// and initial order_event, clearing cart_items, and appending an audit_log entry.
func (s *PostgresStore) PlaceOrder(ctx context.Context, p auth.Principal, in PlaceOrderInput) (domain.Order, error) {
	if p.UserID == "" {
		return domain.Order{}, domain.NewError(domain.ErrUnauthenticated, "authentication required")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.Order{}, platform.MapPGError(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var createdOrder domain.Order
	var deniedRestID string
	res, postRollback, err := s.approvals.ConsumeTxDeferred(ctx, tx, p, in.ConfirmationID, in.AcknowledgeHighValue, func(tx pgx.Tx, rec approval.Record) (string, error) {
		user, err := s.loadUser(ctx, tx, p.UserID)
		if err != nil {
			return "", err
		}
		cartID, cartRestID, cartRev, lines, err := s.getOrCreateCartForUpdate(ctx, tx, p.UserID)
		if err != nil {
			return "", err
		}
		if len(lines) == 0 || cartID != rec.CartID || cartRev != rec.CartRevision {
			return "", domain.NewError(domain.ErrCartChanged, "cart changed after order preview")
		}
		rest, err := s.loadRestaurantTx(ctx, tx, cartRestID)
		if err != nil {
			return "", err
		}
		if !rest.IsOpen {
			// Defer denied audit write until after tx.Rollback completes so we never acquire a second connection while tx holds locks (H-5).
			deniedRestID = rest.ID
			return "", domain.NewError(domain.ErrRestaurantClosed, fmt.Sprintf("%s is currently closed", rest.Name))
		}

		items, pricing, _, err := validateLines(lines, user)
		if err != nil {
			return "", err
		}
		currentHash := approval.CanonicalCartHash(rest.ID, items, rec.AddressID, pricing)
		if currentHash != rec.CartHash {
			return "", domain.NewError(domain.ErrCartChanged, "cart contents or prices changed after preview")
		}
		if err := policy.CheckBudget(user, domain.Money(pricing.PayableTotalPaise)); err != nil {
			return "", err
		}

		now := s.now().UTC()
		orderID := newID("ord_")
		itemsJSON, err := json.Marshal(items)
		if err != nil {
			return "", domain.NewError(domain.ErrInternal, "failed to serialize order items")
		}

		if _, err := tx.Exec(ctx, `
			INSERT INTO orders (
				id, user_id, restaurant_id, restaurant_name, status, items_json,
				items_subtotal_paise, packaging_fee_paise, delivery_fee_paise,
				tax_paise, discount_paise, payable_total_paise,
				eta_minutes, eta_basis, address_id, created_at, updated_at
			) VALUES (
				$1, $2, $3, $4, 'PLACED', $5::jsonb,
				$6, $7, $8,
				$9, $10, $11,
				$12, $13, $14, $15, $15
			)
		`, orderID, p.UserID, rest.ID, rest.Name, string(itemsJSON),
			pricing.ItemsSubtotalPaise, pricing.PackagingFeePaise, pricing.DeliveryFeePaise,
			pricing.TaxPaise, pricing.DiscountPaise, pricing.PayableTotalPaise,
			rec.ETAMinutes, rec.ETABasis, nullIfEmpty(rec.AddressID), now,
		); err != nil {
			return "", platform.MapPGError(err)
		}

		if _, err := tx.Exec(ctx, `
			INSERT INTO order_events (order_id, status, note, occurred_at)
			VALUES ($1, 'PLACED', 'Order received', $2)
		`, orderID, now); err != nil {
			return "", platform.MapPGError(err)
		}

		if _, err := tx.Exec(ctx, `DELETE FROM cart_items WHERE cart_id = $1`, cartID); err != nil {
			return "", platform.MapPGError(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE carts SET restaurant_id = NULL, revision = revision + 1, updated_at = NOW() WHERE id = $1`, cartID); err != nil {
			return "", platform.MapPGError(err)
		}

		s.writeAuditTx(ctx, tx, p.UserID, "order.place", "order", orderID, "ok", map[string]string{
			"restaurant_id": rest.ID,
		})

		createdOrder = domain.Order{
			OrderID:        orderID,
			UserID:         p.UserID,
			RestaurantID:   rest.ID,
			RestaurantName: rest.Name,
			Status:         domain.OrderStatusPlaced,
			Items:          items,
			Pricing:        pricing,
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
		return orderID, nil
	})
	if err != nil {
		// Release tx and all row locks before running post-rollback EXPIRED/audit writes (H-5).
		_ = tx.Rollback(ctx)
		if postRollback != nil {
			postRollback(ctx)
		}
		if deniedRestID != "" {
			s.writeAuditPool(ctx, p.UserID, "order.place", "restaurant", deniedRestID, "denied", map[string]string{"reason": "restaurant_closed"})
		}
		return domain.Order{}, err
	}

	if res.Replayed {
		ord, err := s.loadOrderForUpdate(ctx, tx, res.OrderID, p.UserID)
		if err != nil {
			return domain.Order{}, err
		}
		ord.Replayed = true
		if err := tx.Commit(ctx); err != nil {
			return domain.Order{}, platform.MapPGError(err)
		}
		return ord, nil
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.Order{}, platform.MapPGError(err)
	}
	return createdOrder, nil
}

// TrackOrder returns the caller's order after lazily advancing simulated lifecycle status.
func (s *PostgresStore) TrackOrder(ctx context.Context, p auth.Principal, in TrackOrderInput) (domain.Order, error) {
	if p.UserID == "" {
		return domain.Order{}, domain.NewError(domain.ErrUnauthenticated, "authentication required")
	}
	if strings.TrimSpace(in.OrderID) == "" {
		return domain.Order{}, domain.NewError(domain.ErrValidation, "order_id is required")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.Order{}, platform.MapPGError(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	ord, err := s.loadOrderForUpdate(ctx, tx, in.OrderID, p.UserID)
	if err != nil {
		return domain.Order{}, err
	}
	if err := s.advanceOrderTx(ctx, tx, &ord, s.now().UTC()); err != nil {
		return domain.Order{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Order{}, platform.MapPGError(err)
	}
	return ord, nil
}

// CancelOrder cancels an order owned by the caller if it has not yet reached OUT_FOR_DELIVERY.
func (s *PostgresStore) CancelOrder(ctx context.Context, p auth.Principal, in CancelOrderInput) (CancelOrderOutput, error) {
	if p.UserID == "" {
		return CancelOrderOutput{}, domain.NewError(domain.ErrUnauthenticated, "authentication required")
	}
	if strings.TrimSpace(in.OrderID) == "" {
		return CancelOrderOutput{}, domain.NewError(domain.ErrValidation, "order_id is required")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return CancelOrderOutput{}, platform.MapPGError(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	ord, err := s.loadOrderForUpdate(ctx, tx, in.OrderID, p.UserID)
	if err != nil {
		return CancelOrderOutput{}, err
	}
	now := s.now().UTC()
	if err := s.advanceOrderTx(ctx, tx, &ord, now); err != nil {
		return CancelOrderOutput{}, err
	}
	if !ord.Status.CanCancel() {
		// Persist any newly advanced stages before returning the conflict.
		_ = tx.Commit(ctx)
		return CancelOrderOutput{}, domain.NewError(domain.ErrOrderNotCancellable, fmt.Sprintf("order in status %s cannot be cancelled", ord.Status))
	}

	if _, err := tx.Exec(ctx, `UPDATE orders SET status = 'CANCELLED', updated_at = $1 WHERE id = $2 AND user_id = $3`, now, ord.OrderID, p.UserID); err != nil {
		return CancelOrderOutput{}, platform.MapPGError(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO order_events (order_id, status, note, occurred_at) VALUES ($1, 'CANCELLED', 'Cancelled by user', $2)`, ord.OrderID, now); err != nil {
		return CancelOrderOutput{}, platform.MapPGError(err)
	}
	ord.Status = domain.OrderStatusCancelled
	ord.Cancellable = false
	ord.Events = append(ord.Events, domain.OrderEvent{
		Status:     domain.OrderStatusCancelled,
		Note:       "Cancelled by user",
		OccurredAt: now,
	})
	s.writeAuditTx(ctx, tx, p.UserID, "order.cancel", "order", ord.OrderID, "ok", nil)

	if err := tx.Commit(ctx); err != nil {
		return CancelOrderOutput{}, platform.MapPGError(err)
	}
	return CancelOrderOutput{
		OrderID:     ord.OrderID,
		Status:      ord.Status,
		Cancellable: false,
		Events:      ord.Events,
	}, nil
}

// ListOrders returns recent orders scoped to the caller.
func (s *PostgresStore) ListOrders(ctx context.Context, p auth.Principal, limit int) ([]domain.Order, error) {
	if p.UserID == "" {
		return nil, domain.NewError(domain.ErrUnauthenticated, "authentication required")
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}

	rows, err := s.pool.Query(ctx, `
		SELECT id FROM orders WHERE user_id = $1 ORDER BY created_at DESC LIMIT $2
	`, p.UserID, limit)
	if err != nil {
		return nil, platform.MapPGError(err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, platform.MapPGError(err)
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, platform.MapPGError(err)
	}

	out := make([]domain.Order, 0, len(ids))
	for _, id := range ids {
		ord, err := s.TrackOrder(ctx, p, TrackOrderInput{OrderID: id})
		if err != nil {
			return nil, err
		}
		out = append(out, ord)
	}
	return out, nil
}

// GetUser returns the caller's profile.
func (s *PostgresStore) GetUser(ctx context.Context, p auth.Principal) (domain.User, error) {
	if p.UserID == "" {
		return domain.User{}, domain.NewError(domain.ErrUnauthenticated, "authentication required")
	}
	return s.loadUser(ctx, s.pool, p.UserID)
}

// UpdateProfile updates user diet, allergens, city, name, or budget (never ApprovalMode).
func (s *PostgresStore) UpdateProfile(ctx context.Context, p auth.Principal, in UpdateProfileInput) (domain.User, error) {
	if p.UserID == "" {
		return domain.User{}, domain.NewError(domain.ErrUnauthenticated, "authentication required")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.User{}, platform.MapPGError(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	u, err := s.loadUser(ctx, tx, p.UserID)
	if err != nil {
		return domain.User{}, err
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

	if _, err := tx.Exec(ctx, `
		UPDATE users
		SET name = $1, diet = $2, allergens = $3, allergen_profile_completed = $4, city = $5, budget_paise = $6, updated_at = NOW()
		WHERE id = $7
	`, u.Name, string(u.Diet), nonNilStrings(u.Allergens), u.AllergenProfileCompleted, u.City, u.BudgetPaise, p.UserID); err != nil {
		return domain.User{}, platform.MapPGError(err)
	}
	s.writeAuditTx(ctx, tx, p.UserID, "profile.update", "user", p.UserID, "ok", nil)

	if err := tx.Commit(ctx); err != nil {
		return domain.User{}, platform.MapPGError(err)
	}
	return u, nil
}

// ListAddresses lists delivery addresses scoped to the caller.
func (s *PostgresStore) ListAddresses(ctx context.Context, p auth.Principal) ([]domain.Address, error) {
	if p.UserID == "" {
		return nil, domain.NewError(domain.ErrUnauthenticated, "authentication required")
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, user_id, label, line1, city, lat, lng, is_default
		FROM addresses
		WHERE user_id = $1
		ORDER BY is_default DESC, created_at ASC
	`, p.UserID)
	if err != nil {
		return nil, platform.MapPGError(err)
	}
	defer rows.Close()

	out := []domain.Address{}
	for rows.Next() {
		var a domain.Address
		if err := rows.Scan(&a.ID, &a.UserID, &a.Label, &a.Line1, &a.City, &a.Lat, &a.Lng, &a.IsDefault); err != nil {
			return nil, platform.MapPGError(err)
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, platform.MapPGError(err)
	}
	return out, nil
}

// UpsertAddress saves a delivery address scoped to the caller.
func (s *PostgresStore) UpsertAddress(ctx context.Context, p auth.Principal, addr domain.Address) (domain.Address, error) {
	if p.UserID == "" {
		return domain.Address{}, domain.NewError(domain.ErrUnauthenticated, "authentication required")
	}
	if strings.TrimSpace(addr.Label) == "" || strings.TrimSpace(addr.Line1) == "" || strings.TrimSpace(addr.City) == "" {
		return domain.Address{}, domain.NewError(domain.ErrValidation, "label, line1, and city are required")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.Address{}, platform.MapPGError(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if addr.IsDefault {
		if _, err := tx.Exec(ctx, `UPDATE addresses SET is_default = FALSE WHERE user_id = $1`, p.UserID); err != nil {
			return domain.Address{}, platform.MapPGError(err)
		}
	}

	addr.UserID = p.UserID
	if addr.ID == "" {
		addr.ID = newID("addr_")
		if _, err := tx.Exec(ctx, `
			INSERT INTO addresses (id, user_id, label, line1, city, lat, lng, is_default)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		`, addr.ID, p.UserID, addr.Label, addr.Line1, addr.City, addr.Lat, addr.Lng, addr.IsDefault); err != nil {
			return domain.Address{}, platform.MapPGError(err)
		}
	} else {
		tag, err := tx.Exec(ctx, `
			UPDATE addresses
			SET label = $1, line1 = $2, city = $3, lat = $4, lng = $5, is_default = $6
			WHERE id = $7 AND user_id = $8
		`, addr.Label, addr.Line1, addr.City, addr.Lat, addr.Lng, addr.IsDefault, addr.ID, p.UserID)
		if err != nil {
			return domain.Address{}, platform.MapPGError(err)
		}
		if tag.RowsAffected() == 0 {
			return domain.Address{}, domain.NewError(domain.ErrNotFound, "address not found")
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.Address{}, platform.MapPGError(err)
	}
	return addr, nil
}

// DeleteAddress deletes a delivery address owned by the caller.
func (s *PostgresStore) DeleteAddress(ctx context.Context, p auth.Principal, id string) error {
	if p.UserID == "" {
		return domain.NewError(domain.ErrUnauthenticated, "authentication required")
	}
	tag, err := s.pool.Exec(ctx, `DELETE FROM addresses WHERE id = $1 AND user_id = $2`, id, p.UserID)
	if err != nil {
		return platform.MapPGError(err)
	}
	if tag.RowsAffected() == 0 {
		return domain.NewError(domain.ErrNotFound, "address not found")
	}
	return nil
}

// RecordAudit writes a redacted audit entry directly to audit_log.
func (s *PostgresStore) RecordAudit(ctx context.Context, entry domain.AuditEntry) error {
	if entry.ID == "" {
		entry.ID = newID("aud_")
	}
	if entry.OccurredAt.IsZero() {
		entry.OccurredAt = s.now().UTC()
	}
	meta := entry.Metadata
	if meta == nil {
		meta = map[string]string{}
	}
	metaJSON, _ := json.Marshal(meta)
	_, err := s.pool.Exec(ctx, `
		INSERT INTO audit_log (id, actor_id, action, entity_type, entity_id, outcome, metadata, occurred_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8)
	`, entry.ID, entry.ActorID, entry.Action, entry.EntityType, entry.EntityID, entry.Outcome, string(metaJSON), entry.OccurredAt)
	if err != nil {
		return platform.MapPGError(err)
	}
	return nil
}

// --- internal helpers ---

type pgQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

type pgCartLine struct {
	dishID   string
	quantity int
	dish     domain.Dish
}

func (s *PostgresStore) loadUser(ctx context.Context, q pgQuerier, userID string) (domain.User, error) {
	var (
		u         domain.User
		kindStr   string
		dietStr   string
		modeStr   string
		allergens []string
	)
	err := q.QueryRow(ctx, `
		SELECT id, email, name, kind, diet, allergens, allergen_profile_completed, city, budget_paise, approval_mode, created_at
		FROM users
		WHERE id = $1
	`, userID).Scan(&u.ID, &u.Email, &u.Name, &kindStr, &dietStr, &allergens, &u.AllergenProfileCompleted, &u.City, &u.BudgetPaise, &modeStr, &u.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.User{}, domain.NewError(domain.ErrNotFound, "user profile not found")
		}
		return domain.User{}, platform.MapPGError(err)
	}
	u.Kind = domain.PrincipalKind(kindStr)
	u.Diet = domain.Diet(dietStr)
	u.ApprovalMode = domain.ApprovalMode(modeStr)
	u.Allergens = nonNilStrings(allergens)
	return u, nil
}

func (s *PostgresStore) loadRestaurantTx(ctx context.Context, q pgQuerier, id string) (domain.Restaurant, error) {
	var r domain.Restaurant
	err := q.QueryRow(ctx, `
		SELECT id, name, city, cuisine, untrusted_description, description_flagged,
		       lat, lng, rating, open_hours, is_open, price_band
		FROM restaurants
		WHERE id = $1
	`, id).Scan(&r.ID, &r.Name, &r.City, &r.Cuisine, &r.UntrustedDescription, &r.DescriptionFlagged,
		&r.Lat, &r.Lng, &r.Rating, &r.OpenHours, &r.IsOpen, &r.PriceBand)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Restaurant{}, domain.NewError(domain.ErrNotFound, "restaurant not found")
		}
		return domain.Restaurant{}, platform.MapPGError(err)
	}
	return r, nil
}

func (s *PostgresStore) loadDishAndRestaurant(ctx context.Context, q pgQuerier, dishID string) (domain.Dish, domain.Restaurant, error) {
	var (
		d          domain.Dish
		r          domain.Restaurant
		vegStr     string
		statusStr  string
		allergens  []string
		mayContain []string
	)
	err := q.QueryRow(ctx, `
		SELECT d.id, d.restaurant_id, d.name, d.description, d.ingredients,
		       d.veg_type, d.jain_friendly, d.spice_level, d.allergens, d.may_contain,
		       d.allergen_status, d.price_paise, d.prep_minutes, d.rating,
		       r.id, r.name, r.city, r.cuisine, r.untrusted_description, r.description_flagged,
		       r.lat, r.lng, r.rating, r.open_hours, r.is_open, r.price_band
		FROM dishes d
		JOIN restaurants r ON r.id = d.restaurant_id
		WHERE d.id = $1
	`, dishID).Scan(
		&d.ID, &d.RestaurantID, &d.Name, &d.Description, &d.Ingredients,
		&vegStr, &d.JainFriendly, &d.SpiceLevel, &allergens, &mayContain,
		&statusStr, &d.PricePaise, &d.PrepMinutes, &d.Rating,
		&r.ID, &r.Name, &r.City, &r.Cuisine, &r.UntrustedDescription, &r.DescriptionFlagged,
		&r.Lat, &r.Lng, &r.Rating, &r.OpenHours, &r.IsOpen, &r.PriceBand,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Dish{}, domain.Restaurant{}, domain.NewError(domain.ErrNotFound, "dish not found")
		}
		return domain.Dish{}, domain.Restaurant{}, platform.MapPGError(err)
	}
	d.VegType = domain.VegType(vegStr)
	d.AllergenStatus = domain.AllergenStatus(statusStr)
	d.Allergens = nonNilStrings(allergens)
	d.MayContain = nonNilStrings(mayContain)
	return d, r, nil
}

func (s *PostgresStore) loadDishesByRestaurants(ctx context.Context, rids []string) (map[string][]domain.Dish, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, restaurant_id, name, description, ingredients,
		       veg_type, jain_friendly, spice_level, allergens, may_contain,
		       allergen_status, price_paise, prep_minutes, rating
		FROM dishes
		WHERE restaurant_id = ANY($1)
		ORDER BY restaurant_id ASC, id ASC
	`, rids)
	if err != nil {
		return nil, platform.MapPGError(err)
	}
	defer rows.Close()

	out := make(map[string][]domain.Dish, len(rids))
	for rows.Next() {
		var (
			d          domain.Dish
			vegStr     string
			statusStr  string
			allergens  []string
			mayContain []string
		)
		if err := rows.Scan(&d.ID, &d.RestaurantID, &d.Name, &d.Description, &d.Ingredients,
			&vegStr, &d.JainFriendly, &d.SpiceLevel, &allergens, &mayContain,
			&statusStr, &d.PricePaise, &d.PrepMinutes, &d.Rating); err != nil {
			return nil, platform.MapPGError(err)
		}
		d.VegType = domain.VegType(vegStr)
		d.AllergenStatus = domain.AllergenStatus(statusStr)
		d.Allergens = nonNilStrings(allergens)
		d.MayContain = nonNilStrings(mayContain)
		out[d.RestaurantID] = append(out[d.RestaurantID], d)
	}
	if err := rows.Err(); err != nil {
		return nil, platform.MapPGError(err)
	}
	return out, nil
}

func (s *PostgresStore) loadAddress(ctx context.Context, q pgQuerier, userID, addrID string) (domain.Address, error) {
	var a domain.Address
	err := q.QueryRow(ctx, `
		SELECT id, user_id, label, line1, city, lat, lng, is_default
		FROM addresses
		WHERE id = $1 AND user_id = $2
	`, addrID, userID).Scan(&a.ID, &a.UserID, &a.Label, &a.Line1, &a.City, &a.Lat, &a.Lng, &a.IsDefault)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Address{}, domain.NewError(domain.ErrNotFound, "address not found")
		}
		return domain.Address{}, platform.MapPGError(err)
	}
	return a, nil
}

func (s *PostgresStore) defaultAddress(ctx context.Context, q pgQuerier, userID string) (*domain.Address, error) {
	var a domain.Address
	err := q.QueryRow(ctx, `
		SELECT id, user_id, label, line1, city, lat, lng, is_default
		FROM addresses
		WHERE user_id = $1
		ORDER BY is_default DESC, created_at ASC
		LIMIT 1
	`, userID).Scan(&a.ID, &a.UserID, &a.Label, &a.Line1, &a.City, &a.Lat, &a.Lng, &a.IsDefault)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, platform.MapPGError(err)
	}
	return &a, nil
}

func (s *PostgresStore) getOrCreateCartForUpdate(ctx context.Context, tx pgx.Tx, userID string) (cartID, restID string, rev int, lines []pgCartLine, err error) {
	var restPtr *string
	err = tx.QueryRow(ctx, `
		SELECT id, restaurant_id, revision FROM carts WHERE user_id = $1 FOR UPDATE
	`, userID).Scan(&cartID, &restPtr, &rev)
	if errors.Is(err, pgx.ErrNoRows) {
		cartID = newID("cart_")
		if _, insErr := tx.Exec(ctx, `
			INSERT INTO carts (id, user_id, revision, updated_at)
			VALUES ($1, $2, 0, NOW())
			ON CONFLICT (user_id) DO NOTHING
		`, cartID, userID); insErr != nil {
			return "", "", 0, nil, platform.MapPGError(insErr)
		}
		err = tx.QueryRow(ctx, `
			SELECT id, restaurant_id, revision FROM carts WHERE user_id = $1 FOR UPDATE
		`, userID).Scan(&cartID, &restPtr, &rev)
	}
	if err != nil {
		return "", "", 0, nil, platform.MapPGError(err)
	}
	if restPtr != nil {
		restID = *restPtr
	}
	lines, err = s.loadCartLines(ctx, tx, cartID)
	if err != nil {
		return "", "", 0, nil, err
	}
	return cartID, restID, rev, lines, nil
}

func (s *PostgresStore) readCartSnapshot(ctx context.Context, q pgQuerier, userID string) (cartID, restID string, rev int, lines []pgCartLine, err error) {
	var restPtr *string
	err = q.QueryRow(ctx, `
		SELECT id, restaurant_id, revision FROM carts WHERE user_id = $1
	`, userID).Scan(&cartID, &restPtr, &rev)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", "", 0, nil, nil
		}
		return "", "", 0, nil, platform.MapPGError(err)
	}
	if restPtr != nil {
		restID = *restPtr
	}
	lines, err = s.loadCartLines(ctx, q, cartID)
	if err != nil {
		return "", "", 0, nil, err
	}
	return cartID, restID, rev, lines, nil
}

func (s *PostgresStore) loadCartLines(ctx context.Context, q pgQuerier, cartID string) ([]pgCartLine, error) {
	rows, err := q.Query(ctx, `
		SELECT ci.dish_id, ci.quantity,
		       d.id, d.restaurant_id, d.name, d.description, d.ingredients,
		       d.veg_type, d.jain_friendly, d.spice_level, d.allergens, d.may_contain,
		       d.allergen_status, d.price_paise, d.prep_minutes, d.rating
		FROM cart_items ci
		JOIN dishes d ON d.id = ci.dish_id
		WHERE ci.cart_id = $1
		ORDER BY ci.dish_id ASC
	`, cartID)
	if err != nil {
		return nil, platform.MapPGError(err)
	}
	defer rows.Close()

	var lines []pgCartLine
	for rows.Next() {
		var (
			ln         pgCartLine
			vegStr     string
			statusStr  string
			allergens  []string
			mayContain []string
		)
		if err := rows.Scan(&ln.dishID, &ln.quantity,
			&ln.dish.ID, &ln.dish.RestaurantID, &ln.dish.Name, &ln.dish.Description, &ln.dish.Ingredients,
			&vegStr, &ln.dish.JainFriendly, &ln.dish.SpiceLevel, &allergens, &mayContain,
			&statusStr, &ln.dish.PricePaise, &ln.dish.PrepMinutes, &ln.dish.Rating); err != nil {
			return nil, platform.MapPGError(err)
		}
		ln.dish.VegType = domain.VegType(vegStr)
		ln.dish.AllergenStatus = domain.AllergenStatus(statusStr)
		ln.dish.Allergens = nonNilStrings(allergens)
		ln.dish.MayContain = nonNilStrings(mayContain)
		lines = append(lines, ln)
	}
	if err := rows.Err(); err != nil {
		return nil, platform.MapPGError(err)
	}
	return lines, nil
}

func (s *PostgresStore) buildCart(ctx context.Context, q pgQuerier, userID, cartID, restID string, rev int, user domain.User) (domain.Cart, error) {
	out := domain.Cart{
		CartID:   cartID,
		UserID:   userID,
		Revision: rev,
		Items:    []domain.CartItem{},
	}
	if restID != "" {
		r, err := s.loadRestaurantTx(ctx, q, restID)
		if err == nil {
			rid := r.ID
			rname := r.Name
			out.RestaurantID = &rid
			out.RestaurantName = &rname
			out.RestaurantOpen = r.IsOpen
		}
	}
	lines, err := s.loadCartLines(ctx, q, cartID)
	if err != nil {
		return domain.Cart{}, err
	}
	var subtotal domain.Money
	for _, ln := range lines {
		chk := policy.CheckDish(user, ln.dish)
		lineTotal := ln.dish.PricePaise * int64(ln.quantity)
		subtotal += domain.Money(lineTotal)
		out.Items = append(out.Items, domain.CartItem{
			DishID:         ln.dish.ID,
			Name:           ln.dish.Name,
			Quantity:       ln.quantity,
			UnitPricePaise: ln.dish.PricePaise,
			LineTotalPaise: lineTotal,
			Safe:           chk.Safe,
			UnsafeReasons:  nonNilStrings(chk.Reasons),
		})
	}
	out.Pricing = domain.ComputePricing(subtotal)
	return out, nil
}

func validateLines(lines []pgCartLine, user domain.User) ([]domain.CartItem, domain.PriceBreakdown, int, error) {
	items := make([]domain.CartItem, 0, len(lines))
	var subtotal domain.Money
	maxPrep := 0
	for _, ln := range lines {
		if ln.dish.PrepMinutes > maxPrep {
			maxPrep = ln.dish.PrepMinutes
		}
		chk := policy.CheckDish(user, ln.dish)
		if !chk.Safe {
			return nil, domain.PriceBreakdown{}, 0, domain.NewErrorWithReasons(chk.Code, strings.Join(chk.Reasons, "; "), chk.Reasons)
		}
		lineTotal := ln.dish.PricePaise * int64(ln.quantity)
		subtotal += domain.Money(lineTotal)
		items = append(items, domain.CartItem{
			DishID:         ln.dish.ID,
			Name:           ln.dish.Name,
			Quantity:       ln.quantity,
			UnitPricePaise: ln.dish.PricePaise,
			LineTotalPaise: lineTotal,
			Safe:           true,
			UnsafeReasons:  []string{},
		})
	}
	return items, domain.ComputePricing(subtotal), maxPrep, nil
}

func (s *PostgresStore) loadOrderForUpdate(ctx context.Context, tx pgx.Tx, orderID, userID string) (domain.Order, error) {
	var (
		ord       domain.Order
		statusStr string
		itemsJSON []byte
	)
	err := tx.QueryRow(ctx, `
		SELECT id, user_id, restaurant_id, restaurant_name, status, items_json,
		       items_subtotal_paise, packaging_fee_paise, delivery_fee_paise,
		       tax_paise, discount_paise, payable_total_paise,
		       eta_minutes, eta_basis, created_at, updated_at
		FROM orders
		WHERE id = $1 AND user_id = $2
		FOR UPDATE
	`, orderID, userID).Scan(
		&ord.OrderID, &ord.UserID, &ord.RestaurantID, &ord.RestaurantName, &statusStr, &itemsJSON,
		&ord.Pricing.ItemsSubtotalPaise, &ord.Pricing.PackagingFeePaise, &ord.Pricing.DeliveryFeePaise,
		&ord.Pricing.TaxPaise, &ord.Pricing.DiscountPaise, &ord.Pricing.PayableTotalPaise,
		&ord.ETAMinutes, &ord.ETABasis, &ord.CreatedAt, &ord.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Order{}, domain.NewError(domain.ErrNotFound, "order not found")
		}
		return domain.Order{}, platform.MapPGError(err)
	}
	ord.Status = domain.OrderStatus(statusStr)
	ord.Cancellable = ord.Status.CanCancel()
	if err := json.Unmarshal(itemsJSON, &ord.Items); err != nil {
		return domain.Order{}, domain.NewError(domain.ErrInternal, "failed to decode order items")
	}

	evRows, err := tx.Query(ctx, `
		SELECT status, note, occurred_at
		FROM order_events
		WHERE order_id = $1
		ORDER BY occurred_at ASC, id ASC
	`, ord.OrderID)
	if err != nil {
		return domain.Order{}, platform.MapPGError(err)
	}
	defer evRows.Close()

	ord.Events = []domain.OrderEvent{}
	for evRows.Next() {
		var ev domain.OrderEvent
		var st string
		if err := evRows.Scan(&st, &ev.Note, &ev.OccurredAt); err != nil {
			return domain.Order{}, platform.MapPGError(err)
		}
		ev.Status = domain.OrderStatus(st)
		ord.Events = append(ord.Events, ev)
	}
	if err := evRows.Err(); err != nil {
		return domain.Order{}, platform.MapPGError(err)
	}
	return ord, nil
}

func (s *PostgresStore) advanceOrderTx(ctx context.Context, tx pgx.Tx, ord *domain.Order, now time.Time) error {
	if ord.Status == domain.OrderStatusCancelled || ord.Status == domain.OrderStatusDelivered {
		ord.Cancellable = false
		return nil
	}
	elapsed := now.Sub(ord.CreatedAt).Seconds() * s.simSpeed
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
	advanced := false
	for _, st := range stages {
		if elapsed >= st.atSec && !seen[st.status] {
			ts := ord.CreatedAt.Add(time.Duration(st.atSec/s.simSpeed) * time.Second)
			if _, err := tx.Exec(ctx, `
				INSERT INTO order_events (order_id, status, note, occurred_at)
				VALUES ($1, $2, $3, $4)
			`, ord.OrderID, string(st.status), st.note, ts); err != nil {
				return platform.MapPGError(err)
			}
			ord.Events = append(ord.Events, domain.OrderEvent{
				Status:     st.status,
				Note:       st.note,
				OccurredAt: ts,
			})
			ord.Status = st.status
			ord.UpdatedAt = now
			advanced = true
		}
	}
	if advanced {
		if _, err := tx.Exec(ctx, `
			UPDATE orders SET status = $1, updated_at = $2 WHERE id = $3
		`, string(ord.Status), now, ord.OrderID); err != nil {
			return platform.MapPGError(err)
		}
	}
	ord.Cancellable = ord.Status.CanCancel()
	return nil
}

func (s *PostgresStore) writeAuditPool(ctx context.Context, actorID, action, entityType, entityID, outcome string, meta map[string]string) {
	if meta == nil {
		meta = map[string]string{}
	}
	metaJSON, _ := json.Marshal(meta)
	_, _ = s.pool.Exec(ctx, `
		INSERT INTO audit_log (id, actor_id, action, entity_type, entity_id, outcome, metadata, occurred_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8)
	`, newID("aud_"), actorID, action, entityType, entityID, outcome, string(metaJSON), s.now().UTC())
}

func (s *PostgresStore) writeAuditTx(ctx context.Context, tx pgx.Tx, actorID, action, entityType, entityID, outcome string, meta map[string]string) {
	if meta == nil {
		meta = map[string]string{}
	}
	metaJSON, _ := json.Marshal(meta)
	_, _ = tx.Exec(ctx, `
		INSERT INTO audit_log (id, actor_id, action, entity_type, entity_id, outcome, metadata, occurred_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8)
	`, newID("aud_"), actorID, action, entityType, entityID, outcome, string(metaJSON), s.now().UTC())
}

func nullIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func nonNilStrings(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

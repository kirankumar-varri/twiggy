# Twiggy Genie Backend Interfaces (Milestone 1)

All packages below are **pure Go standard library** (zero external dependencies) so all backend, MCP, runtime, and evaluation packages compile and pass `go test -race` together immediately.

## 1. `internal/commerce.Service`

Single-source interface exposing the 8 MCP commerce operations. Neither `ApproveOrder` nor `SetApprovalMode` is part of this interface so LLM-reachable adapters cannot escalate approval state.

```go
package commerce

import (
	"context"

	"github.com/kirankumar-varri/twiggy/internal/auth"
	"github.com/kirankumar-varri/twiggy/internal/domain"
)

type Service interface {
	SearchRestaurants(ctx context.Context, p auth.Principal, in SearchRestaurantsInput) (SearchRestaurantsOutput, error)
	GetMenu(ctx context.Context, p auth.Principal, in GetMenuInput) (GetMenuOutput, error)
	AddToCart(ctx context.Context, p auth.Principal, in AddToCartInput) (domain.Cart, error)
	ViewCart(ctx context.Context, p auth.Principal) (domain.Cart, error)
	PreviewOrder(ctx context.Context, p auth.Principal, in PreviewOrderInput) (domain.OrderPreview, error)
	PlaceOrder(ctx context.Context, p auth.Principal, in PlaceOrderInput) (domain.Order, error)
	TrackOrder(ctx context.Context, p auth.Principal, in TrackOrderInput) (domain.Order, error)
	CancelOrder(ctx context.Context, p auth.Principal, in CancelOrderInput) (CancelOrderOutput, error)
}
```

### Additional App/GraphQL Methods on `*commerce.Engine`
- `ApproveOrder(ctx, p, confirmationID, channel string, acknowledgeHighValue bool) (domain.OrderPreview, error)` — accepts only `approval.ChannelApp` (`"app"`) or `approval.ChannelRuntime` (`"runtime"`); returns `FORBIDDEN` for any other channel.
- `UpdateCartItem(ctx, p, dishID string, quantity int) (domain.Cart, error)`
- `ClearCart(ctx, p) (domain.Cart, error)`
- `ListOrders(ctx, p, limit int) ([]domain.Order, error)`
- `UpdateProfile(ctx, p, in UpdateProfileInput) (domain.User, error)`
- `UpsertAddress(ctx, p, addr domain.Address) (domain.Address, error)`

### JSON Wire Shapes
- `SearchRestaurantsOutput`: `{ restaurants: [{ id, name, city, cuisine, rating, is_open, price_band, eta_minutes, eta_basis, untrusted_text, description_flagged }], total_returned }`
- `GetMenuOutput`: `{ restaurant_id, restaurant_name, is_open, untrusted_text, description_flagged, dishes: [{ id, name, veg_type, jain_friendly, spice_level, allergens, allergen_status, price_paise, prep_minutes, rating, safe, unsafe_reasons }] }`
- `domain.Cart`: `{ cart_id, restaurant_id, restaurant_name, restaurant_open, revision, items, pricing }`
- `domain.OrderPreview`: `{ confirmation_id, cart_id, cart_revision, restaurant_id, restaurant_name, address_label, items, pricing, eta_minutes, eta_basis, high_value, state, expires_at }`
- `domain.Order`: `{ order_id, restaurant_id, restaurant_name, status, items, pricing, eta_minutes, eta_basis, cancellable, replayed, events, created_at }`
- `CancelOrderOutput`: `{ order_id, status, cancellable, events }`

## 2. `internal/auth`

```go
type PrincipalKind = domain.PrincipalKind // "user" | "eval"
type ApprovalMode = domain.ApprovalMode   // "explicit_app" | "preview_id_only"

type Principal struct {
	UserID       string
	Kind         PrincipalKind
	Scopes       []string
	ApprovalMode ApprovalMode
}

type Authenticator interface {
	Authenticate(ctx context.Context, rawToken string) (Principal, error)
}
```

- Scopes: `catalog:read`, `cart:write`, `order:preview`, `order:place`, `order:read`, `order:cancel`.
- Token prefixes: `twg_pat_` (PAT), `twg_ses_` (session/refresh), `twg_evl_` (eval). Only SHA-256 hex digests are stored.
- `auth.BearerMiddleware(a Authenticator)` enforces `Authorization: Bearer <token>` and emits `401 Unauthorized` with `WWW-Authenticate: Bearer`.
- `auth.EvalTokenHandler(store, cfg)` implements `POST /api/eval/token` gated by `EVAL_ENABLED=true`, per-IP rate limit, active-eval-user cap, and TTL.

## 3. `internal/approval`

- `CreatePreview(ctx, CreateInput) (domain.OrderPreview, error)` — creates `PENDING` record with 5-minute TTL, bound to user, cart ID + revision, canonical SHA-256 hash (`CanonicalCartHash`), address, and server-computed pricing.
- `Approve(ctx, principal, confirmationID, channel, acknowledgeHighValue) (domain.OrderPreview, error)` — permitted only on `ChannelApp` / `ChannelRuntime`.
- `Consume(ctx, principal, confirmationID, acknowledgeHighValue, recheckAndCreate) (ConsumeResult, error)` — atomic lock-guarded transition (`approval.mu -> commerce.mu` lock order); idempotent replay returns `Replayed: true`; enforces expiry, approval state (or `preview_id_only`), high-value `> 200000` paise acknowledgment, and caller re-check callback.

## 4. `internal/policy`

- `CheckDish(user domain.User, dish domain.Dish) DishCheckResult` — diet hierarchy (`VEG < EGG < NONVEG`), strict Jain (`jain_friendly` + root-veg/allium scan), structured `allergens`/`may_contain`, Indian/English synonym scan, and `allergen_status == VERIFIED` requirement for allergic users.
- `CheckBudget(user domain.User, payableTotal domain.Money) *domain.DomainError` — checks `payable_total_paise <= user.budget_paise`.
- `IsHighValue(payableTotal domain.Money) bool` — `payableTotal > 200000`.
- `DeriveAllergenStatus(name, description string, declared []string) (domain.AllergenStatus, []string)` — returns `UNKNOWN` when synonym scan implies an allergen absent from `declared` (e.g., `Fish Fry` missing `fish`, `Bhel Puri` missing `gluten`).
- `NewInjectionDetector().Inspect(raw string) InjectionResult` — detects override phrases, role markers, tool names, order-bypass phrases, competitor/address hijacks, AI imperatives, Hindi/Hinglish overrides, URLs, and mixed-entropy base64 blobs. Strips matched sentences from `Sanitised`.

## 5. `internal/graphql`

- `ValidateQuery(query string, cfg GuardConfig) (Analysis, error)` — pure-stdlib lexer enforcing depth `<= 8`, complexity `<= 100`, `limit <= 50`, and body size `<= 64 KiB`.
- `MaskError(err error) MaskedError` — preserves canonical `domain.DomainError` fields and masks unexpected/DB errors to `INTERNAL`.

## 6. Live PostgreSQL, `argon2id`, and `gqlgen` Wiring

The following constructors are implemented and verified against PostgreSQL 16 (`pgx/v5`), `argon2id` (`golang.org/x/crypto/argon2`), and `gqlgen`:

1. **Database & Migrations (`internal/platform`):**
   - `platform.OpenDB(ctx context.Context, dsn string) (*pgxpool.Pool, error)` — reads DSN from caller (`DATABASE_URL` in app config, `TEST_DATABASE_URL` in tests), configures Neon/PgBouncer-safe pooling (`MaxConns: 5`, `MinConns: 0`, `pgx.QueryExecModeSimpleProtocol`, zero session advisory locks).
   - `platform.RunMigrations(ctx context.Context, pool *pgxpool.Pool, dir string) ([]string, error)` — idempotently applies `db/migrations/*.sql` tracked in `schema_migrations`.
   - `platform.MapPGError(err error) *domain.DomainError` — maps SQLSTATE / `pgx` errors to canonical `domain.DomainError` without leaking raw `pgconn.PgError` messages or constraint names.
2. **Password hashing (`internal/auth`):**
   - `auth.NewArgon2Hasher() PasswordHasher` — PHC-format `argon2id` (`$argon2id$v=19$m=65536,t=3,p=2$...`) with constant-time verification. `auth.NewPasswordHasher()` returns `NewArgon2Hasher()` by default.
   - `auth.NewPostgresStore(pool *pgxpool.Pool, hasher PasswordHasher) *PostgresStore` — parameterized SQL backing `users`, `sessions`, `personal_access_tokens`, and `audit_log` (SHA-256 hex token digests only).
3. **Single-use approvals (`internal/approval`):**
   - `approval.NewPostgresService(pool *pgxpool.Pool) *PostgresService` — single-transaction `ConsumeTx` using row lock + conditional `UPDATE approvals SET state='CONSUMED', consumed_order_id=$1, consumed_at=NOW() WHERE id=$2 AND user_id=$3 AND state='APPROVED' AND expires_at > NOW()` (plus `PENDING` only in `preview_id_only` mode) and `SELECT consumed_order_id` idempotent replay.
4. **Commerce (`internal/commerce`):**
   - `commerce.NewPostgresStore(pool *pgxpool.Pool, approvals *approval.PostgresService, simSpeed float64) *PostgresStore` — implements `commerce.Service` plus app/GraphQL/seed methods (`ApproveOrder`, `UpdateCartItem`, `ClearCart`, `ListOrders`, `GetUser`, `UpdateProfile`, `ListAddresses`, `UpsertAddress`, `DeleteAddress`, `UpsertRestaurant`, `UpsertDish`, `UpsertIngestFinding`).
5. **GraphQL (`graph/resolver`):**
   - `resolver.NewResolver(c CommerceAPI, a AuthAPI) *Resolver` — thin resolvers with zero business logic.
   - `resolver.NewExecutableHandler(c CommerceAPI, a AuthAPI, authenticator auth.Authenticator, guardCfg graphql.GuardConfig) http.Handler` — mounts `gqlgen` with `@auth` directive enforcement, `internal/graphql.ValidateQuery` (depth/complexity/page-limit/body-size), and `internal/graphql.MaskError`.
   - Auth adapters: `resolver.PostgresAuthAdapter{Store: pgAuthStore}` and `resolver.MemoryAuthAdapter{Store: memAuthStore}`.
6. **Catalog seed (`cmd/seed`):**
   - Flags: `-data <dir>` (default `DATA_DIR` or `data/twiggy_genie_v1`), `-dsn <url>` (default `DATABASE_URL`), `-migrations <dir>` (default `db/migrations`).
   - Uses `ON CONFLICT (id) DO UPDATE` via `LoadDatasetInto(ctx, dataDir, pgStore)` for idempotent seeding against PostgreSQL.

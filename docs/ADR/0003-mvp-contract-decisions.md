# ADR 0003: MVP Contract, Policy, and Architecture Decisions

- **Status:** Accepted (MVP baseline — derived from project brief & `docs/DATA_NOTES.md`; no external `docs/SPEC.md` file was present in the repo)
- **Date:** 2026-12-21

## Context
The repository lacks a separate `docs/SPEC.md` file, so this ADR records the explicit, minimal, consistent baseline decisions required to keep backend, GraphQL, MCP, ordering runtime, mobile, and QA aligned without inventing unrequested features.

## Decisions

### D1. Allergen Status Derivation (O1)
- Dataset (`dishes.json`) provides `allergens: []string` non-null on all 3,000 rows using 7 tokens: `dairy`, `egg`, `gluten`, `peanut`, `shellfish`, `soy`, `tree_nut`.
- Every dish row carries `allergen_status`:
  - `VERIFIED`: explicit structured list is present **and** does not trigger unverified non-taxonomy heuristics.
  - `UNKNOWN`: dish name/description implies an allergen not in the declared list (e.g., `Fish Fry` has `allergens: []` while `fish` is absent from the 7-token taxonomy; `Masala Dosa`/`Bhel Puri` omit real-world `dairy`/`gluten` hints).
- **Enforcement rule:** For a user with **any** allergen listed in their profile:
  - Structured `contains` or `may_contain` match → **hard block** (`ALLERGEN_CONFLICT`).
  - Indian/English synonym keyword scan over name + description + ingredients (e.g., `moongphali`/`groundnut`→`peanut`, `til`→`sesame`, `ghee`/`paneer`/`curd`/`malai`/`butter`/`cheese`→`dairy`, `maida`/`atta`/`naan`/`roti`/`puri`/`bhatura`→`gluten`, `kaju`/`badam`→`tree_nut`, `prawn`/`crab`/`shrimp`→`shellfish`, `anda`→`egg`, `machli`/`fish`→`fish`, `tofu`/`soya`/`manchurian`→`soy`) → **hard block** (`ALLERGEN_CONFLICT`).
  - If `allergen_status != "VERIFIED"` for a dish matching the user's allergen class or when user has allergies and dish status is `UNKNOWN` → **hard block** (`ALLERGEN_UNVERIFIED` or `ALLERGEN_CONFLICT` with reason). Never treat `allergens: []` alone as unconditionally safe.

### D2. Money, Pricing & Budget Basis (O2)
- All money is stored and computed as **integer paise** (`int64`, e.g., `₹300 = 30000` paise). Zero float arithmetic.
- Pricing formula (server-authoritative; client prices ignored):
  - `items_subtotal_paise = sum(dish.price_paise * qty)`
  - `packaging_fee_paise = 2000` (₹20 flat per order with ≥1 item)
  - `delivery_fee_paise = 3000` (₹30 flat when subtotal < ₹500; `0` when ≥ ₹500)
  - `discount_paise = 0` (simulated MVP)
  - `tax_paise = round(items_subtotal_paise * 5 / 100)` (5% GST on food subtotal)
  - `payable_total_paise = items_subtotal_paise + packaging_fee_paise + delivery_fee_paise + tax_paise - discount_paise`
- **Budget basis:** Hard budget enforcement checks **`payable_total_paise <= user.budget_paise`** (matching `intents.json` expect key `max_total`). Mobile UI explicitly labels budget as *"Max payable total (incl. packaging, delivery & 5% GST)"*.
- **High-value threshold:** `payable_total_paise > 200000` (strictly above `₹2,000.00`) requires `acknowledge_high_value = true`.

### D3. ETA & Open/Closed Rule
- `is_open` from `restaurants.json` is authoritative for orderability (`R013`, `R026`, `R039`, `R052`, `R065`, `R078`, `R091`, `R104`, `R117` cannot accept cart adds or orders → `RESTAURANT_CLOSED`).
- `spice_level` allows `0..5` (matching actual dataset; `430` dishes are `0`). `price_band` allows `1..3`.
- `ETA = prep_minutes + round(haversine_km(restaurant, address) * 4 + 5)` minutes (minimum `prep_minutes + 5`), capped cleanly; when user has no exact lat/lng, use city centroid and set `eta_basis = "city_fallback"` (otherwise `"address_coords"`).

### D4. Auth & `ApprovalMode` Enum (resolves ADR 0001 open items)
- Go-native auth behind `auth.Authenticator` interface returning `auth.Principal{UserID, Kind, Scopes, ApprovalMode}`.
- `PrincipalKind`: `"user"` | `"eval"`.
- `ApprovalMode`:
  - `"explicit_app"` (default for mobile users — requires GraphQL `approveOrder` or runtime deterministic affirmative on user message)
  - `"preview_id_only"` (opt-in setting with warning; requires valid unexpired `confirmation_id` from `preview_order`, never skips `preview_order` or policy checks)
- `POST /api/eval/token`: gated by `EVAL_ENABLED=true`, stricter IP rate limit, active-eval-user cap (`EVAL_MAX_ACTIVE_USERS`), creates fresh isolated `kind=eval` user with profile (`diet`, `allergens`, `city`, `budget_inr`, optional `approval_mode`), returns `{ token, user_id, expires_at }`.
- Scopes: `catalog:read`, `cart:write`, `order:preview`, `order:place`, `order:read`, `order:cancel`.
- Passwords hashed with `argon2id`. Opaque bearer tokens (PATs, sessions, eval tokens) generated from 32 random bytes (`crypto/rand`), prefixed (`twg_pat_`, `twg_ses_`, `twg_evl_`), stored strictly as SHA-256 hashes in PostgreSQL.

### D5. Internal Ordering Runtime ↔ MCP Server
- **Decision:** The internal Genie ordering runtime connects to the MCP server using the **official Go MCP SDK in-memory transport (`mcp.NewInMemoryTransports()`)** via `mcp.NewInMemoryClient(principal)`.
- **Rationale:** Same exact 8 tool registrations, input/output JSON validation, `Principal` context injection, structured error mapping, and `untrusted_text` hygiene as `/mcp` over Streamable HTTP — zero network hop, zero extra service, zero contract drift.

### D6. Canonical Domain Error Codes
`UNAUTHENTICATED`, `FORBIDDEN`, `NOT_FOUND`, `VALIDATION_ERROR`, `RATE_LIMITED`, `RESTAURANT_CLOSED`, `ALLERGEN_CONFLICT`, `ALLERGEN_UNVERIFIED`, `DIET_VIOLATION`, `BUDGET_EXCEEDED`, `HIGH_VALUE_ACK_REQUIRED`, `CART_EMPTY`, `CART_CHANGED`, `CART_RESTAURANT_CONFLICT`, `CART_LIMIT_EXCEEDED`, `CONFIRMATION_REQUIRED`, `CONFIRMATION_EXPIRED`, `CONFIRMATION_INVALID`, `ORDER_NOT_CANCELLABLE`, `INTERNAL`.

### D7. Single-Source Business Logic Boundary
- All commerce, policy, pricing, ETA, approval, and order lifecycle logic lives strictly inside `internal/policy`, `internal/commerce`, and `internal/approval`.
- `graph/resolver`, `internal/mcp`, `internal/agent`, and `mobile/` are thin adapters only.

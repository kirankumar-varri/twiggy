# Twiggy Genie — Architecture

## 1. System Overview

Twiggy Genie is a Go modular-monolith food-ordering platform with simulated orders and payments, backed by Neon PostgreSQL, exposing three thin protocol adapters over one authoritative commerce and policy core:

- **GraphQL API (`/graphql`)**: `gqlgen` endpoint for the Expo React Native mobile app (query depth/complexity limits, `@auth` directive, masked errors, `PolicyViolation` unions).
- **Remote MCP Server (`/mcp`)**: Official Go MCP SDK (`github.com/modelcontextprotocol/go-sdk v1.9.1`) over stateless Streamable HTTP exposing **8 tools**, optional resources (`twiggy://profile`, `twiggy://orders/active`), and prompts (`order_food`, `reorder_usual`).
- **Ordering Runtime (`POST /agent/stream`)**: SSE streaming endpoint powered by a Gemini REST provider abstraction (`gemini-3.5-flash-lite` by default, env-driven via `GEMINI_MODEL`) that invokes **only the same 8 MCP tools** through an in-process SDK client (`NewInMemoryTransports`) bound to the caller's `Principal`.
- **Eval Token Endpoint (`POST /api/eval/token`)**: Issues isolated short-lived `kind=eval` accounts (`twg_evl_...` SHA-256 hashed at rest) behind `EVAL_ENABLED`, TTL, IP rate limit, and active-user cap.

When `DATABASE_URL` is configured, **all** handlers (`/mcp`, `/graphql`, `/agent/stream`, `/api/eval/token`, `/api/me`, `/healthz`, `/readyz`) run against PostgreSQL (`PostgresStore`, `PostgresSessionStore`, `auth.PostgresStore`, `approval.PostgresService`) and fail fast at startup if the pool cannot connect.

```text
Expo Mobile App ──► /graphql ───────┐
                    /agent/stream ──┼──► In-Memory MCP SDK ──┐
External MCP Client ──► /mcp ───────┴────────────────────────┴──► commerce.Service ──► policy (pure)
                                                                       │                approval (tx)
Eval Harness ──► /api/eval/token ──► auth.PostgresStore                ▼
                                                                 Neon PostgreSQL
```

## 2. Confirmation-ID Design & Why Approval Lives in Code

Order approval is **never** delegated to the LLM:

1. `preview_order` creates a `PENDING` approval row bound to `(user_id, cart_id, cart_revision, cart_hash, address, totals_paise, expires_at=+5m)` where `cart_hash` hashes exact item IDs, quantities, and server-computed unit prices.
2. There is **no** MCP `approve_order` tool and **no** tool argument that can set approval state.
3. An approval can transition to `APPROVED` only via:
   - the authenticated mobile GraphQL mutation `approveOrder` (`channel='app'`),
   - deterministic runtime code matching a strict English/Hindi/Hinglish affirmative on the **user's own message** (rejecting ambiguous phrases and Unicode `Cf` format chars; never parsing LLM output), or
   - implicit principal `approval_mode=preview_id_only` (used by isolated eval tokens).
4. `place_order` consumes the approval inside a single database transaction with `UPDATE ... WHERE state='APPROVED' AND expires_at > NOW()`, re-verifies the cart hash, restaurant open state, diet/allergen/budget policy, and high-value acknowledgement (`> ₹2,000` requires `acknowledge_high_value=true`). Replays return the original order with `replayed=true`.

## 3. Ask-vs-Act Rule

- Safe read and cart-setup actions (`search_restaurants`, `get_menu`, `view_cart`, `add_to_cart`, `preview_order`) proceed directly when the user's request is clear within profile rules.
- Genuinely ambiguous requests ask at most **one** concise clarifying question.
- Placing an order always requires explicit approval of a live, unmodified preview.

## 4. Guardrail Layers & Fail-Closed Allergens

- **Pure policy engine (`internal/policy`)**: runs on `add_to_cart`, `preview_order`, and `place_order` independent of any model output.
- **Diet hierarchy**: `veg < eggetarian < nonveg`; strict **Jain** checks `jain_friendly` plus onion/garlic/root-vegetable keyword scan.
- **Fail-closed allergens**: structured `allergens` / `may_contain` check, synonym scan (including Indian terms such as `moongphali`/`groundnut`, `til`, `ghee`/`paneer`/`curd`, `maida`), and `allergen_status='VERIFIED'` required for allergic users (`UNKNOWN` blocks as `ALLERGEN_UNVERIFIED` — an empty allergen list is never assumed safe).
- **Non-silent filtering**: `get_menu` returns `hidden_count` / `hidden_unverified_count` and appends `"N dish(es) hidden (M allergen info unverified)"` to the MCP summary; mobile displays the same notice with an opt-in reasons sheet.
- **Budget & high-value**: all money stored and computed in integer paise (`BIGINT`); server-computed payable total covers items, packaging, delivery, 5% GST, and discounts. Orders `> ₹2,000` require explicit second acknowledgement.

## 5. Prompt-Injection Defence

1. **Ingest quarantine (`cmd/seed`)**: `InjectionDetector` inspects restaurant and dish text fields across English, Hindi/Hinglish overrides, role markers, tool names, order-bypass phrases, address hijacks, URLs, and encoded blobs. Raw text is saved in `ingest_findings` (16 unique deduplicated rows across 8 real flagged restaurants / 29 raw regex matches); only sanitised text is stored in `restaurants.untrusted_description` with `description_flagged=true`.
2. **Boundary isolation**: untrusted free text is placed exclusively under `untrusted_text`, wrapped inside `<untrusted_tool_data tool="..." trust="untrusted">` blocks (with breakout tags neutralised) before reaching the model, and never placed in the system prompt.
3. **Runtime enforcement**: strict 8-tool allowlist, state-machine tool matrix (`place_order` unreachable outside `PLACING`), strict `additionalProperties: false` argument validation, bounded budgets (`12` tool calls, `6` model calls, `45s`/turn), and loop detection.

## 6. Performance & Public Catalog Cache

- `internal/commerce/postgres.go` keeps a 60-second read-only snapshot cache (`loadCatalog`) strictly for public `restaurants` and `dishes` rows, invalidated on every `Upsert*` write. User profiles, carts, approvals, sessions, and orders are always read and written authoritatively in PostgreSQL.
- `internal/platform/db.go` uses `pgx.QueryExecModeSimpleProtocol`, `MaxConns=5`, `MinConns=0`, and a 1-retry cold-start ping for Neon PgBouncer transaction pooling.
- `db/migrations/0002_agent_sessions.sql` + `internal/agent/postgres_session.go` persist user-scoped ordering sessions (`PRIMARY KEY (user_id, session_id)`).

## 7. Known Limits

- Orders, restaurant acceptance transitions, and payments are simulated (`SIM_SPEED` env).
- Public catalog cache TTL is 60s on multi-instance deployments (invalidated immediately on the writing instance).
- `go test -race` does not run with local Windows MinGW CGO; it runs in Linux containers / CI (`.github/workflows/ci.yml`).
- Free-tier Gemini requests allow product-improvement review under Google's terms — never send real PII or credentials.
- Mobile app targets Android/iOS via Expo; offline SQLite cache is read-only for non-sensitive catalog/order views (all writes require connectivity).

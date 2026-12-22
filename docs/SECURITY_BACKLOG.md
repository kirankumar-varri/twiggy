# Twiggy Genie — Security Hardening Backlog (Deferred Items)

Items below were identified during the 2026-12-22 backend security audit and **intentionally deferred** from the `fix/security-audit-hardening` pass (which fixed `C-1`, `H-1`, `H-2`, `H-3`, `H-4`, `H-5`, and `H-10`).

---

## Deferred High Findings (`H-6`–`H-9`)

| ID | Area | Issue | Why Deferred |
| --- | --- | --- | --- |
| **H-6** | `internal/graphql/guard.go` | Hand-rolled token scanner ignores non-cyclic fragment expansion (`...F`) and runtime `$limit` variables; block-string escaping edge case. | Replace with `gqlparser/v2/ast` walker / `gqlgen` `FixedComplexityLimit` in a dedicated PR so existing mobile queries are re-measured against AST complexity. |
| **H-7** | `cmd/twiggyd/main.go`, `internal/httpx/middleware.go` | `/healthz` and `/readyz` share the global IP rate-limiter bucket with proxy traffic; spikes could cause `429` probe failures. | Move health endpoints outside `ipLimiter.Middleware` (low risk, bundled with HTTP routing hardening). |
| **H-8** | `cmd/twiggyd/main.go` | `/graphql`, `/api/auth/google`, and `/api/eval/token` do not apply `OriginHostGuard`. | Adding strict `OriginHostGuard` could break native mobile, eval, or proxy clients sending varied `Origin`/`Host` headers; needs live client header matrix first. |
| **H-9** | `cmd/twiggyd/main.go` | `http.Server.WriteTimeout` is `0` globally so `/agent/stream` SSE connections do not time out. | Setting a global `WriteTimeout` could break or cut off SSE streaming through Render/Cloudflare proxies unless `ResponseController.SetWriteDeadline` is verified live. |

*(Additional defense-in-depth note from `H-1`: consider adding `UNIQUE (provider, user_id)` on `external_identities` in a future migration alongside an interactive password-reauth flow for linking external accounts.)*

---

## Deferred Medium Findings (`M-1`–`M-19`)

- **M-1:** Unbounded maps in rate limiters (`internal/httpx/middleware.go`, `internal/mcp/ratelimit.go`, `internal/agent/guards.go`) and expired-entry cleanup / `refreshHash` removal in `internal/auth/store.go`.
- **M-2:** Argon2id `SignIn` timing oracle on missing email / null `password_hash`, and missing max password length cap (`internal/auth/postgres.go`, `internal/auth/argon2.go`).
- **M-3:** `MemoryStore.SignIn` holds write lock across Argon2id verify and skips `acc.expiresAt` check (`internal/auth/store.go`).
- **M-4:** *Resolved in `e85e6cc` (`allergen_profile_completed` fail-closed gate + migration `0004`).*
- **M-5:** Allergen/Jain false positives on compound plant-based phrases (`coconut milk`, `almond milk`, `peanut butter`) — intentionally deferred so policy changes only tighten detection (`H-3`/`H-4`).
- **M-6:** `DietEgg` omits non-veg text scan; expand Indian meat/fish/Jain term lists (`internal/policy/check.go`, `internal/policy/allergens.go`).
- **M-7:** Wrap `PreviewOrder` reads in one transaction; compute `hidden_unverified_count` directly from `allergen_status != 'VERIFIED'` (`internal/commerce/postgres.go`, `service.go`).
- **M-8:** Upper-bound validation on `dishes.price_paise`, checked `int64` arithmetic, and GraphQL 32-bit `Int` overflow ceiling (`internal/domain/money.go`, `graph/resolver/mappers.go`).
- **M-9:** `ListOrders` N+1 sequential `TrackOrder` transactions on `MaxConns = 5` pool (`internal/commerce/postgres.go`).
- **M-10:** Agent session `Save` uses canceled `turnCtx` on timeout/disconnect; add `context.WithoutCancel` + per-session lock (`internal/agent/runtime.go`, `postgres_session.go`).
- **M-11:** `GeminiProvider` should coalesce consecutive parallel `RoleTool` messages into one `user` turn and wrap SSE body with `io.LimitReader` (`internal/agent/provider.go`).
- **M-12:** UTF-8 rune-boundary truncation instead of byte slicing (`internal/agent/session.go`, `internal/agent/tools.go`).
- **M-13:** Call `budget.RecordNoProgress()` on output validation failures; emit `event: error` if `RunTurn` returns a non-nil error (`internal/agent/runtime.go`, `stream.go`).
- **M-14:** Rune caps / charset checks on `req.SessionID` and `req.Message`; delimit `sess.Summary` as untrusted prior context (`internal/agent/stream.go`, `runtime.go`).
- **M-15:** Add `MCP-Protocol-Version` to global `httpx.CORS` allowed headers (or exempt `/mcp`); reject empty `Host` in `OriginHostGuard` (`internal/httpx/middleware.go`).
- **M-16:** Case-insensitive `Bearer ` scheme helper across `internal/auth/eval.go`, `internal/httpx/middleware.go`, `cmd/twiggyd/adapters.go` (already updated in `graph/resolver/resolver.go`).
- **M-17:** Wire `http.Server.BaseContext` and align shutdown grace period with active SSE turns before closing DB pool (`cmd/twiggyd/main.go`).
- **M-18:** Map `DomainError` via `mapDomainErr(err)` in `ReadActiveOrders` (`cmd/twiggyd/adapters.go`).
- **M-19:** Singleflight around `loadCatalog` and return consistent restaurant metadata inside `Menu` (`internal/commerce/postgres.go`, `graph/resolver/schema.resolvers.go`).

---

## Deferred Low Findings (`L-1`–`L-9`)

- **L-1:** Sync `hidden_count` / `hidden_unverified_count` and `untrusted_text.maxLength` in `contracts/mcp/get_menu.json` and `internal/mcp/tools.go`.
- **L-2:** Strip Unicode bidi/zero-width format chars in `sanitizeDisplayText` (`internal/mcp/types.go`).
- **L-3:** Return proper JSON-RPC/domain errors in `internal/mcp/resources.go` and delimit caller-provided prompt args.
- **L-4:** Avoid forwarding raw `ce.Error()` in `internal/mcp/errors.go`.
- **L-5:** Align `CreatePreview`/`Approve` clock with Postgres `NOW()` (`internal/approval/postgres.go`).
- **L-6:** Allow resetting `budget_paise` to `nil`; validate `lat`/`lng` bounds and `Name`/`City` lengths; check `rest.IsOpen` on `UpdateCartItem` increase (`internal/commerce/`).
- **L-7:** Tighten substring checks in `dishViolatesProfile` and avoid blanking valid restaurant names in `toOrderTrackingEvent` (`internal/agent/`).
- **L-8:** Add `id_token`, `dsn`, `database_url`, `email`, `gemini_api_key` to `sensitiveKeys` (`internal/platform/logger.go`).
- **L-9:** Run `InjectionDetector` on `City`/`Cuisine` and validate fields in `cmd/twiggyd/seed_loader.go`; strip format chars in `CheckPromptLeakAttempt`; use `>=` expiry check in `runtime.go`; cap `req.City`/`req.Allergens` in `eval.go`; expose `ExpiresAt` on `auth.TokenMeta`.

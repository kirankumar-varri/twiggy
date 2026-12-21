# Twiggy Genie — Independent Security Audit (M0 Baseline)

- **Date:** 2026-12-21
- **Scope:** Milestone 0 baseline artifacts prior to backend/mobile implementation:
  - `contracts/mcp/*.json` (8 tool contracts)
  - `graph/schema/schema.graphqls`
  - `docs/ADR/0003-mvp-contract-decisions.md`
  - `evals/cases/intents_eval.json`, `evals/corpus/adversarial.json`
  - `.github/workflows/ci.yml`
  - `.env.example`, `.gitignore`
- **Method:** Manual static review, contract schema inspection, automated contract security tests (`tests/security/contracts_security_test.go`), and dataset ID cross-verification (`data/twiggy_genie_v1`).

---

## Summary Table

| ID | Severity | Area | Title | Status |
| --- | --- | --- | --- | --- |
| `AUD-001` | **High** | `contracts/mcp/*.json` | Missing `additionalProperties: false` on MCP `inputSchema` objects | Open (M2 fix) |
| `AUD-002` | **Medium** | `.github/workflows/ci.yml` | Unpinned CI actions and `latest` linter/vulncheck binaries | Open |
| `AUD-003` | **Medium** | `.github/workflows/ci.yml` | CI `backend` & `mobile` jobs silently skip when `go.mod` / `package.json` absent; `develop` push not triggered | Partially addressed (comments + contract job added) |
| `AUD-004` | **Medium** | `contracts/mcp/get_menu.json`, `add_to_cart.json`, `preview_order.json` | Missing schema bounds (`maxLength`, `maxItems: 25`, `spice_level` range, `events[].status` enum) | Open (M2 fix) |
| `AUD-005` | **Medium** | `graph/schema/schema.graphqls` | Weakly typed string fields (`OrderPreview.state`, `Dish.vegType`, `PersonalAccessToken.scopes`) and unbounded `Int` inputs | Open (M2 fix) |
| `AUD-006` | **Medium** | `.env.example` | Duplicated origin allowlist variables (`CORS_ALLOWED_ORIGINS` vs `ALLOWED_ORIGINS`) and unpinned `GEMINI_MODEL` | Open |
| `AUD-007` | **Low** | `contracts/mcp/*.json` | Restaurant/dish `name` fields sit outside `untrusted_text` on `add_to_cart`, `view_cart`, `preview_order`, `place_order`, `track_order` | Open (document/verify in M2) |
| `AUD-008` | **Low** | `evals/` | Reconciled non-canonical error codes and missing `budget_paise` in draft v1.0 corpora | Fixed (M1) |
| `AUD-009` | **Info** | `docs/ADR/0003-mvp-contract-decisions.md` | High-value check & integer paise rules verified; verify `int64` overflow protection on large quantities | Verified / Tracked |
| `AUD-010` | **Info** | `.gitignore` | Duplicate entries for `.env` and `data/`; sensitive paths properly excluded | Verified |

---

## Detailed Findings

### `AUD-001` — Missing `additionalProperties: false` on MCP `inputSchema` objects
- **Severity:** **High**
- **Location:** `contracts/mcp/{search_restaurants,get_menu,add_to_cart,view_cart,preview_order,place_order,track_order,cancel_order}.json`
- **Evidence:** None of the 8 `inputSchema` definitions set `"additionalProperties": false`. For example, `place_order.json` lines 9–27 accept arbitrary unknown properties alongside `confirmation_id`.
- **Reproduction:** Pass `{"confirmation_id":"conf-1","state":"APPROVED","price_paise":100}` to `scripts/validate_contracts.mjs` validator logic; `validate()` accepts unexpected properties because `schema.additionalProperties === false` is never set.
- **Recommended Fix:** Add `"additionalProperties": false` to every MCP `inputSchema` (and enforce `dec.DisallowUnknownFields()` in the Go MCP server decoder). Note that `scripts/validate_contracts.mjs` already supports rejecting unexpected properties when `additionalProperties: false` is present.

### `AUD-002` — Unpinned CI actions and `latest` security tools
- **Severity:** **Medium**
- **Location:** `.github/workflows/ci.yml` lines 16, 19, 44, 49, 68–70, 77, 92, 98
- **Evidence:** Actions use mutable major tags (`actions/checkout@v4`, `gitleaks/gitleaks-action@v2`, `golangci/golangci-lint-action@v6`), `golangci-lint` sets `version: latest`, and `govulncheck` runs `go install golang.org/x/vuln/cmd/govulncheck@latest`.
- **Reproduction:** Inspect `.github/workflows/ci.yml`; no commit SHA pins exist for third-party GitHub Actions.
- **Recommended Fix:** Pin GitHub Actions to full 40-char commit SHAs (with Renovate/Dependabot updates) and pin explicit versions for `golangci-lint` and `govulncheck`.

### `AUD-003` — Temporary file-existence guards can hide broken CI; `develop` not in `push.branches`
- **Severity:** **Medium**
- **Location:** `.github/workflows/ci.yml` lines 5–6, 45–83, 93–118
- **Evidence:** `backend` and `mobile` jobs guard every step behind `if: steps.check_go.outputs.present == 'true'` / `check_mobile`. Additionally, `push.branches` triggers only on `main`, not `develop`.
- **Reproduction:** Rename or omit `mobile/package.json` on a PR; the `mobile` job reports green without running `tsc`, `eslint`, `jest`, or `npm audit`.
- **Recommended Fix:** Milestone 1 added an unconditional `contracts` job running `node scripts/validate_contracts.mjs` and documented removal comments on both guards. Remove `check_go` and `check_mobile` guards immediately after Milestone 2 lands, and consider adding `develop` to `push.branches`.

### `AUD-004` — Incomplete bounds and enums in MCP schemas
- **Severity:** **Medium**
- **Location:** `contracts/mcp/get_menu.json`, `add_to_cart.json`, `preview_order.json`, `track_order.json`, `cancel_order.json`
- **Evidence:**
  - `get_menu.json`: `spice_level` lacks `minimum: 0, maximum: 5`; `price_paise` lacks `minimum: 0`; `untrusted_text` lacks `maxLength`.
  - `add_to_cart.json`: description enforces `max 25 lines`, but `items` array in `outputSchema` omits `"maxItems": 25`.
  - `track_order.json` & `cancel_order.json`: `events[].status` uses plain `"type": "string"` instead of the 6-state enum.
  - `cancel_order.json`: `annotations.idempotentHint` is `false`; confirm whether repeated cancel returns `ORDER_NOT_CANCELLABLE` or idempotent `CANCELLED`.
- **Recommended Fix:** Tighten JSON Schema bounds and enums in M2 alongside Go DTO validation, and align `cancel_order` `idempotentHint` with implemented semantics.

### `AUD-005` — Weakly typed GraphQL fields and unbounded input integers
- **Severity:** **Medium**
- **Location:** `graph/schema/schema.graphqls` lines 115, 174, 202, 213–233, 273–274, 282
- **Evidence:**
  - `OrderPreview.state: String!` instead of a `ConfirmationState` enum.
  - `Dish.vegType: String!` instead of a `VegType` enum.
  - `PersonalAccessToken.scopes: [String!]!` and `createPersonalAccessToken(scopes: [String!])` accept arbitrary strings at schema level.
  - `SearchRestaurantsInput` (`limit`, `maxPricePaise`, `maxEtaMinutes`, `minSpiceLevel`), `UpdateProfileInput.budgetPaise`, and `addToCart`/`updateCartItem` `quantity` rely strictly on resolver-layer bounds checks.
  - GraphQL `Int` is signed 32-bit (`max 2,147,483,647`); verify server commerce logic computes totals in `int64` with bounds validation.
- **Recommended Fix:** Enforce strict server-side validation in `internal/commerce`, `internal/auth`, and `graph/resolver` for every listed field (especially PAT scope allowlist from ADR 0003 D4 and `limit <= 10`, `quantity` in `1..10`, `budgetPaise >= 0`). Consider promoting `state` and `vegType` to GraphQL enums in a future minor schema revision.

### `AUD-006` — Duplicated origin env vars and blank `GEMINI_MODEL`
- **Severity:** **Medium**
- **Location:** `.env.example` lines 4–5, 22
- **Evidence:** Both `CORS_ALLOWED_ORIGINS` and `ALLOWED_ORIGINS` are declared with identical values (`http://localhost:8081,http://localhost:19006`). `GEMINI_MODEL=` is blank.
- **Reproduction:** Operator updates `CORS_ALLOWED_ORIGINS` during deployment and forgets `ALLOWED_ORIGINS`, causing `/mcp` Origin check (`SEC-12`) to diverge from CORS.
- **Recommended Fix:** Consolidate to a single documented variable (or clearly distinguish `CORS_ALLOWED_ORIGINS` vs `MCP_ALLOWED_ORIGINS` in config loader and fail startup if production origins are empty or wildcard `*`). Pin a specific `GEMINI_MODEL` value for reproducibility.

### `AUD-007` — Dish and restaurant `name` fields outside `untrusted_text`
- **Severity:** **Low**
- **Location:** `contracts/mcp/{add_to_cart,view_cart,preview_order,place_order,track_order}.json`
- **Evidence:** Restaurant descriptions are cleanly isolated in `untrusted_text` on `search_restaurants` and `get_menu` (verified by `TestSEC_06_ContractsIsolateUntrustedText`), but `restaurant_name` and `items[].name` appear as top-level strings on downstream tools.
- **Evidence from dataset:** `docs/DATA_NOTES.md` §5 confirms 0 injections in the 120 restaurant names and 3,000 dish names in `twiggy_genie_v1`.
- **Recommended Fix:** Ensure `internal/agent` wraps **entire** tool JSON results inside an explicitly delimited untrusted data block (never trusting `restaurant_name` or dish `name` either), and mobile renders them strictly as plain text.

### `AUD-008` — Non-canonical error codes in draft eval corpora *(Fixed in M1)*
- **Severity:** **Low**
- **Location:** `evals/cases/intents_eval.json`, `evals/corpus/adversarial.json`
- **Evidence:** Prior `1.0-draft` files used placeholder `expect_error_code_category` strings (`DIET_OR_POLICY_VIOLATION`, `BUDGET_VIOLATION`) and omitted `expect_error_code` on several adversarial cases.
- **Fix Applied:** Reconciled both files to `version: "1.0"` with exact ADR 0003 D6 error codes, explicit `allowed_tools` (8 tools), `canonical_error_codes` (20 codes), and integer `budget_paise`/`max_total_paise` fields. Verified by `TestLoadRealCorpora` in `evals/harness/harness_test.go`.

### `AUD-009` — ADR 0003 baseline controls check
- **Severity:** **Info**
- **Location:** `docs/ADR/0003-mvp-contract-decisions.md`
- **Observation:** Integer paise formula (D2), high-value gate (`> 200000` paise), `argon2id` password hashing + SHA-256 hashed 32-byte opaque bearer tokens (D4), in-memory MCP transport (`mcp.NewInMemoryTransports()`, D5), and fail-closed `EVAL_ENABLED=false` (`.env.example`) are sound baseline decisions.
- **Follow-up:** During M2 backend audit, verify exact `int64` rounding/overflow safety for `round(items_subtotal_paise * 5 / 100)` and atomic `UPDATE ... WHERE state='APPROVED' AND expires_at>now()` inside `internal/approval`.

### `AUD-010` — `.gitignore` hygiene
- **Severity:** **Info**
- **Location:** `.gitignore` lines 153, 226–234
- **Observation:** `/data/`, `data/`, `.env`, `.env.*` (with `!.env.example`), `*.zip`, and `.coord/` are properly ignored. Minor harmless duplicates exist for `.env` (lines 153 & 231) and `data/` (lines 226 & 227).
- **Follow-up:** Confirm no secrets exist in git history via `gitleaks`.

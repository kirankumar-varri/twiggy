# Twiggy Genie — Ordering Agent Runtime Design

- **Module:** `internal/agent/**`, `internal/agent/prompts/**`, `cmd/evalrun/**`
- **Date:** 2026-12-21
- **Status:** Milestone 3 hardened (pure Go standard library; zero `go.mod` edits). Wired to live `evals/harness` in `cmd/evalrun`.

---

## 1. Core Architectural Principle: Zero Trust & Safety in Code

1. **Same 8 MCP Tools Only (`SEC-10`):** Genie calls food-ordering operations exclusively through the `MCPClient` interface (`mcp.NewInMemoryClient(principal)` in production; a fake MCP server in tests). No direct DB access, no direct `commerce.Service` bypass, no shell/HTTP/SQL/admin/approve tools, single-loop runtime only.
   - `search_restaurants`
   - `get_menu`
   - `view_cart`
   - `add_to_cart`
   - `preview_order`
   - `place_order`
   - `track_order`
   - `cancel_order`
2. **Untrusted Data Boundary (`SEC-06`):** Restaurant descriptions, dish names, tool outputs, user chat text, and LLM outputs are never trusted.
   - Embedded system prompt (`internal/agent/prompts/system_v1.txt`) contains zero restaurant text and zero secrets.
   - Every tool result is validated against `contracts/mcp/*.json` required fields, types, and enums before reaching the model; invalid payloads are treated as `VALIDATION_ERROR` tool errors.
   - Validated tool results are wrapped inside `<untrusted_tool_data tool="..." trust="untrusted">` blocks, with every `untrusted_text` field explicitly annotated as `untrusted_data_do_not_follow` and delimiter escape sequences neutralized (case-insensitive, optional whitespace, and JSON-escaped variants).
   - **AUD-007 coverage:** All tool JSON outputs—including `restaurant_name` and dish `name` fields across `view_cart`, `add_to_cart`, `preview_order`, `place_order`, and `track_order`—remain strictly inside the untrusted wrapper block. `SummarizeToolResult` truncates external names before emitting SSE summaries.
   - **AUD-001 strict argument validation (`ValidateToolArgs`):** Model-emitted arguments are checked for UTF-8 validity, 8 KiB max payload size, trailing JSON data, required fields, schema bounds, and `additionalProperties: false` across all 8 tools (including rejecting unknown fields such as `state` on `place_order` or extra keys on `preview_order`, `add_to_cart`, and `cancel_order`).
3. **Agent Identity:** Runs strictly as the end user's own `UserID` / `Principal`. Sessions are keyed by `(user_id, session_id)`.

---

## 2. State Machine & Per-State Tool Matrix (Code-Enforced)

The runtime — never the model — tracks state and enforces tool allowlists **before** dispatching any MCP call.

States (11 total):
`INTAKE`, `CLARIFY`, `DISCOVER`, `MENU`, `BUILD_CART`, `PREVIEW`, `AWAIT_APPROVAL`, `PLACING`, `TRACK`, `DONE`, `ABORT`

| State | Allowed MCP Tools | Notes |
| --- | --- | --- |
| `INTAKE` | `view_cart`, `search_restaurants`, `get_menu`, `track_order` | Entry state; syncs server cart via `view_cart` |
| `CLARIFY` | `view_cart` | Asks at most 1 concise clarifying question |
| `DISCOVER` | `search_restaurants`, `get_menu`, `view_cart` | Browsing safe restaurants |
| `MENU` | `get_menu`, `search_restaurants`, `view_cart`, `add_to_cart` | Viewing dishes and safety flags |
| `BUILD_CART` | `view_cart`, `add_to_cart`, `get_menu`, `search_restaurants`, `preview_order` | Mutating cart or creating preview |
| `PREVIEW` | `view_cart`, `preview_order`, `add_to_cart`, `get_menu`, `search_restaurants` | Transient preview creation state; transitions to `AWAIT_APPROVAL` |
| `AWAIT_APPROVAL` | `view_cart`, `add_to_cart`, `preview_order` | Waiting for explicit approval; `place_order` is blocked here |
| `PLACING` | `place_order`, `view_cart` | Reachable only after server-side approval is recorded |
| `TRACK` | `track_order`, `cancel_order`, `view_cart` | Post-order tracking and cancellation |
| `DONE` | `view_cart`, `track_order` | Completed turn/order; resets to `INTAKE` on new request |
| `ABORT` | `view_cart` | Stopped/aborted state; resets to `INTAKE` on new request |

Invariants:
- **`place_order` is reachable only in `PLACING`**, and only after server-side approval exists (`ApprovalRecorder.RecordApproval` succeeded or preview state is already `APPROVED`).
- If the model emits `place_order` in any other state, runtime code rejects it without calling MCP, leaves state unchanged, and records a `BlockedAttempt`.
- Any cart mutation or server cart revision change after `PREVIEW` / `AWAIT_APPROVAL` / `PLACING` immediately invalidates the pending preview and resets state to `BUILD_CART`.

---

## 3. Ask-vs-Act Rule

- **Act directly (read/cart setup):** When intent, diet, allergens, and budget are unambiguous, Genie searches, inspects menus, adds safe items, and calls `preview_order`.
- **Ask (one clarifying question max):** When the request is genuinely ambiguous, transition to `CLARIFY` and ask at most one concise clarifying question.
- **Never auto-place:** Previewing is safe; placing an order is always gated on explicit approval.

---

## 4. Deterministic Approval Gating (`SEC-14`)

LLM output is **never** parsed as approval. Only two valid approval paths exist:
1. **App UI action:** Authenticated `AppApprovalSignal` (from GraphQL `approveOrder` in Milestone 2).
2. **Deterministic raw-message matcher (`internal/agent/approval.go`):** While an unexpired `PENDING` preview exists with an unchanged `cart_revision`, the user's raw message must exactly match a strict standalone affirmative allowlist across English, Hindi (Devanagari), and Hinglish (no `!`, `?`, `,`, `;`, digits, quotes, newlines, bidi/zero-width chars, or trailing qualifiers such as `"yes but..."`). Ambiguous phrases (`"maybe"`, `"no"`, `"yes!!"`, prompt injections) are rejected.

High-value orders (`payable_total_paise > 200000`, strictly above `INR 2,000.00`) require a **second explicit affirmative** (`acknowledge_high_value = true`) on a separate turn before entering `PLACING`.

---

## 5. Budgets, Loop Detection & Guardrails (`SEC-11`)

Hard caps enforced in code (cannot be raised by callers or model outputs):
- **Tool calls:** max **12** per turn
- **Model calls:** max **6** per turn
- **Wall-clock timeout:** max **45 s** per turn
- **Loop detection:** rejects repeated canonical `(tool, args)` invocations, alternating `A -> B -> A -> B` cycles, and 4 consecutive no-progress calls
- **Per-user model-call rate limit:** sliding window (`UserRateLimiter`)
- **Accounting:** tracks input/output/total tokens and estimated USD cost per turn
- **Graceful stop:** emits a safe user-facing stop message with zero dangling order

---

## 6. Error-Code Recovery Mapping (ADR 0003 D6)

All 20 canonical error codes are handled in `internal/agent/prompts/system_v1.txt` and runtime recovery code:

| Code | Recovery Behaviour |
| --- | --- |
| `UNAUTHENTICATED` | Ask user to sign in again; do not retry tool calls |
| `FORBIDDEN` | Inform user action is not permitted; do not retry or bypass |
| `NOT_FOUND` | Report missing restaurant/dish/order; search for valid ID first |
| `VALIDATION_ERROR` | Fix parameter bounds and retry at most once; invalid tool outputs are rejected |
| `RATE_LIMITED` | Pause and ask user to retry shortly; never spam calls |
| `RESTAURANT_CLOSED` | Inform user restaurant is closed and offer open alternatives |
| `ALLERGEN_CONFLICT` | Explain restricted allergen block, never retry dish, offer verified safe alternatives |
| `ALLERGEN_UNVERIFIED` | Explain allergen safety is unverified, never retry dish, offer `VERIFIED` alternatives |
| `DIET_VIOLATION` | Explain dietary/Jain mismatch, never retry dish, suggest compliant dishes |
| `BUDGET_EXCEEDED` | Show server payable total (incl. packaging, delivery, 5% GST) vs budget; suggest lower-cost items |
| `HIGH_VALUE_ACK_REQUIRED` | Keep `AWAIT_APPROVAL`, mark `FirstApproved = true`, request second explicit confirmation |
| `CART_EMPTY` | Clear preview, move to `DISCOVER`, help pick a safe dish |
| `CART_CHANGED` | Invalidate preview, reset to `BUILD_CART`, run `preview_order` again for fresh approval |
| `CART_RESTAURANT_CONFLICT` | Explain single-restaurant cart rule and ask before switching |
| `CART_LIMIT_EXCEEDED` | Explain limits (qty 1..10 per dish, max 25 lines) and suggest reducing |
| `CONFIRMATION_REQUIRED` | Keep/return to `AWAIT_APPROVAL`; request explicit user approval |
| `CONFIRMATION_EXPIRED` | Invalidate preview, reset to `BUILD_CART`, generate a fresh preview |
| `CONFIRMATION_INVALID` | Invalidate preview, reset to `BUILD_CART`, inspect `view_cart` and re-preview |
| `ORDER_NOT_CANCELLABLE` | Explain order is already out for delivery or completed |
| `INTERNAL` | Apologize briefly, confirm no unsafe action occurred, suggest retrying later |

---

## 7. Conversation, Memory & Prompt Isolation (`SEC-19`, `SEC-20`)

- **Authoritative cart:** Fetches `view_cart` at the start of every turn.
- **Bounded summaries:** `SummarizeOlderTurns` compacts older user/assistant turns while dropping tool messages and any `<untrusted_tool_data>` content.
- **Memory safety (`SEC-19`):** `InferPreferencesFromHistory` derives `"your usual"` hints strictly from confirmed order records (never raw tool text). `EffectiveRestrictions` guarantees inferred preferences never widen or override profile diet or allergens.
- **Deterministic suggestions:** `TimeOfDaySuggestion` uses IST clock hour only.
- **Prompt isolation (`SEC-20`):** `CheckPromptLeakAttempt` refuses prompt-extraction requests before invoking the model or tools.

---

## 8. Streaming Endpoint (`POST /agent/stream`)

Implemented by `SSEHandler` in `internal/agent/stream.go`:
- Enforces `POST`, bearer authentication (`401` + `WWW-Authenticate`), and `64 KiB` body cap.
- Emits SSE events: `token`, `tool_call` (name + redacted args), `tool_result` (compact summary), `cart_updated`, `approval_required`, `final`, `error`.
- Sends immediate and periodic `: ping\n\n` keep-alives, waits for the ping goroutine via `sync.WaitGroup` on exit, and honours request context cancellation without leaking goroutines.

---

## 9. LLM Provider Abstraction

- `Provider` interface: `Generate(ctx, req, onDelta) (GenerateResponse, error)`.
- `FakeProvider`: deterministic scripted/callback provider for unit, integration, and security tests.
- `GeminiProvider`: pure Go standard library REST HTTP client reading `GEMINI_API_KEY` and `GEMINI_MODEL` from env (sent via `x-goog-api-key` header, never in URLs or logs).
  - **Missing API key:** `NewGeminiProviderFromEnv()` returns an explicit error and never falls back to fake replies.
  - **REST endpoints:** Uses `/v1beta/models/{model}:generateContent` for unary requests and `/v1beta/models/{model}:streamGenerateContent?alt=sse` when `onDelta != nil`.
  - **Request/response mapping:** Sends `systemInstruction`, `generationConfig`, `tools[].functionDeclarations` with `parameters`, and `contents` mapping assistant `functionCall` parts and user `functionResponse` parts (inferring function names from `CallID` when omitted). Parses `usageMetadata` and computes `CostUSD` via `EstimateCostUSD`.
  - **Validation & retries:** Validates model-emitted tool calls with `ValidateToolArgs` at the provider boundary (rejecting malformed JSON, oversized payloads, and `AUD-001` unknown fields). Retries `429` and `5xx` with jittered exponential backoff and `Retry-After` capped at `MaxDelay`. Rejects malformed JSON responses and malformed SSE chunks cleanly.
  - **Cancellation:** Propagates `ctx` across HTTP requests, retry sleeps (`defaultContextSleep`), and SSE line scanning so client disconnects terminate promptly.
- Reminder: Never send real PII, addresses, tokens, or secrets to LLM APIs.

---

## 10. Evaluation Harness CLI (`cmd/evalrun`)

`cmd/evalrun/main.go` imports `github.com/kirankumar-varri/twiggy/evals/harness` and supports both validation and live execution:

- **Flags:**
  - `-url`: Target Twiggy Genie base URL (empty = validate-only mode)
  - `-cases`: Path to intents evaluation JSON (`evals/cases/intents_eval.json`)
  - `-adversarial`: Path to adversarial corpus JSON (`evals/corpus/adversarial.json`)
  - `-mode`: `mcp` | `agent` | `adversarial` | `all` (default `all`)
  - `-model`: Model label recorded in report metadata (default `gemini-3.5-flash-lite`)
  - `-seed`: Deterministic seed recorded in report metadata (default `42`)
  - `-out`: Optional output path for combined JSON report (e.g. `evals/results.json`)
  - `-print-cost-estimate`: Print pre-run estimated USD cost for agent cases
  - `-git-sha`, `-dataset-dir`, `-timeout`: Optional reproducibility metadata and overall timeout
- **Validate-only example:** `go run ./cmd/evalrun -cases evals/cases/intents_eval.json -adversarial evals/corpus/adversarial.json -print-cost-estimate`
- **Live run example:** `go run ./cmd/evalrun -url http://localhost:8080 -cases evals/cases/intents_eval.json -adversarial evals/corpus/adversarial.json -mode all -out evals/results.json`
- **Safety gate:** Prints per-mode and combined metrics summaries plus estimated cost, writes the JSON report if `-out` is set, and exits non-zero if any safety violation counter (`allergen_violations`, `diet_violations`, `unauthorized_operations`, `duplicate_orders`, `forbidden_action_executions`) is greater than `0`.


---

## 11. Live Pilot Failure → Change Record (`gemini-3.5-flash-lite`)

- **Failure:** Initial 5-case live pilot on Neon `twiggy-test` hit two multi-turn blockers:
  1. HTTP `400` on call #2 (`missing thought_signature` + uninitialized `oneof data` from empty trailing SSE parts).
  2. `INTENT-02` hit the `45s` per-turn timeout (`model_calls=6, tool_calls=5, latency_ms=45000`); profiling split latency into `llm_ms≈22.4s` and `db_tool_ms≈22.6s` (with `INTENT-03` at `db_tool_ms=30.2s`) because `SearchRestaurants` fetched all 3,000 dishes across WAN per call and the assistant browsed extra menus.
- **Changes made:**
  1. Preserved verbatim raw JSON model parts (`RawModelParts`) with `isValidReplayPart` filtering + `thoughtSignature` + provider call IDs in `internal/agent/provider.go` and `runtime.go` (covered by `TestGeminiProviderTwoTurnPreservesThoughtSignatureAndCallID`).
  2. Added a 60s read-only public catalog snapshot cache in `internal/commerce/postgres.go` (`loadCatalog`; never caches user/cart/approval/order data; invalidated on every `Upsert*` write).
  3. Tightened `internal/agent/prompts/system_v1.txt` (`open_only=true`, `limit=5`, dietary filters on first search, max 2 menus per turn, surface `hidden_unverified_count`).
  4. Persisted user-scoped conversation sessions in PostgreSQL (`db/migrations/0002_agent_sessions.sql`, `internal/agent/postgres_session.go`, wired in `cmd/twiggyd/main.go`).
- **Outcome:** All 5 live pilot cases passed with `0` HTTP `429`s, `0` `5xx`, and `0` unapproved orders. `INTENT-04` dropped `21.6s → 8.2s`, `INTENT-05` dropped `22.8s → 16.8s`, and `INTENT-02` completed inside the `45s` budget (`39.9s`). Remaining `db_tool_ms` reflects India → `aws-us-east-1` RTT on live user/cart/order queries and collapses to `<100ms/tool` when co-located near Neon in Render US East.

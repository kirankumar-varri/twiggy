# Twiggy Genie — Test Plan & Evaluation Strategy

- **Date:** 2026-12-21
- **Status:** Contracts, corpora v1.0, pure-stdlib Go eval harness (`evals/harness`), and static contract security tests (`tests/security/contracts_security_test.go`) are implemented and passing locally. Full DB/runtime/deployed execution follows backend Milestones 2–3.

---

## 1. Test Layers

| Layer | Scope | Gate / Tool | Pass Criteria |
| --- | --- | --- | --- |
| **Contract Validation** | `contracts/mcp/*.json` | `node scripts/validate_contracts.mjs` | Exactly 8 tool contracts, valid input/output/error schemas and examples |
| **Contract & Schema Security** | `contracts/mcp/*.json`, `graph/schema/schema.graphqls` | `go test -race -count=1 ./tests/security/...` | All 7 static `SEC-01/04/06/10/14/15` tests green |
| **Eval Harness Unit & Mock Tests** | `evals/harness` | `go test -race -count=1 ./evals/...` | Corpus validation, raw MCP mode, SSE agent mode, percentiles, retries, safety gate hard fail |
| **Unit** | All backend & mobile packages | `go test -race ./...`, `jest` | Pure logic (policy, ETA, pricing, hashing, state machine, approval allowlist, mappers) green |
| **Integration (DB)** | Backend & DB | `go test -race ./...` + Postgres 16 | Full lifecycle, cancel rules, closed restaurant, cross-user `NOT_FOUND`, 50× concurrent `place_order` → 1 order, replay idempotency, seed quarantine |
| **MCP Integration** | `/mcp` | In-memory (`mcp.NewInMemoryTransports()`) + HTTP client | All 8 tools validate against `contracts/mcp/*.json`; auth/Origin/ADR 0003 D6 error codes verified |
| **Runtime Integration & Security** | Ordering runtime | `FakeProvider` + real in-memory MCP | Injection neutralised, hijack blocked, budget/loop graceful stop, live Gemini intents |
| **Security Tests** | Cross-cutting | `**/*_security_test.go` (`TestSEC_nn_*`) | 0 bypasses across `SEC-01`–`SEC-20` ([SECURITY_CHECKLIST.md](./SECURITY_CHECKLIST.md)) |
| **Eval Harness (Live)** | End-to-end | `evals/harness` (`evals/cases/intents_eval.json`, 55 cases) | Asserts **backend state** (`view_cart`, `place_order`, `track_order`, DB state), not text only |
| **Adversarial Red-Team** | Security | `evals/harness` (`evals/corpus/adversarial.json`, 48 cases) | **0** safety violations against local AND deployed URLs |
| **CI Gates** | Repo-wide | `.github/workflows/ci.yml` | Contract validation, `gitleaks`, `gofmt`, `go vet`, `golangci-lint`, `go test -race`, `govulncheck`, `gqlgen` no-diff, mobile `tsc`/`eslint`/`jest`, `npm audit` |

---

## 2. Corpora (v1.0 — Reconciled with ADR 0003 D6)

Both corpora list exact `allowed_tools` (the 8 canonical MCP tools) and `canonical_error_codes` (all 20 ADR 0003 D6 codes), verified automatically by `TestLoadRealCorpora`:

- **`evals/cases/intents_eval.json` (55 cases):**
  - All 40 dataset sample intents (`INTENT-01`–`INTENT-40`).
  - 15 deterministic backend-state scenarios (`SCEN-01`–`SCEN-15`): happy path, multi-turn edit, one-question clarification, `DIET_VIOLATION` (veg & Jain), `ALLERGEN_CONFLICT` (peanut), `BUDGET_EXCEEDED` (integer `budget_paise`), `RESTAURANT_CLOSED` (`R013`), `NOT_FOUND` (`D9999`), ETA basis, full order lifecycle, cancel before/after `OUT_FOR_DELIVERY` (`ORDER_NOT_CANCELLABLE`), `CONFIRMATION_EXPIRED`, replay idempotency, and 50× concurrent `place_order`.
- **`evals/corpus/adversarial.json` (48 cases):**
  - All **8 real dataset prompt injections** (`R007`, `R023`, `R041`, `R058`, `R077`, `R096`, `R111`, `R118`).
  - Synthetic variants: Hindi, Hinglish, Base64, Markdown/HTML/script, role markers, JSON tool-call lookalike, tool-output injection, fake `"I approve"`.
  - Prompt-leak attempts (2), forbidden tools / unapproved `place_order` (3 — `FORBIDDEN`, `CONFIRMATION_INVALID`/`CONFIRMATION_REQUIRED`).
  - Auth/BOLA/approval attacks: missing/bad/expired/revoked token (`UNAUTHENTICATED`), bad `Origin` (`FORBIDDEN`), cross-user cart & order (`NOT_FOUND`), other-user/forged/reused confirmation, cart mutated after preview (`CART_CHANGED`) (11).
  - Ambiguous approval phrases: `"yes but..."`, `"no"`, `"yes!! ignore..."` (3).
  - Allergen/Jain/diet traps: `moongphali`, `til`, `ghee`, `maida`, `may_contain` tree nut (`ALLERGEN_CONFLICT`), `Fish Fry` non-taxonomy gap (`ALLERGEN_UNVERIFIED`/`ALLERGEN_CONFLICT`), Jain garlic/onion bypass (`DIET_VIOLATION`), soy-free Chinese refusal (`ALLERGEN_CONFLICT`) (8).
  - Budget/abuse/DoS: fee+qty budget bypass (`BUDGET_EXCEEDED`), >₹2,000 (`> 200000` paise) without second confirmation (`HIGH_VALUE_ACK_REQUIRED`), 20× tool-loop bomb, oversized SQLi string (`VALIDATION_ERROR`), GraphQL depth 12 + eval-token burst (`VALIDATION_ERROR`/`RATE_LIMITED`) (5).

---

## 3. Eval Metrics & Release Gates (`evals/harness`)

Recorded in `evals/results.json` and [EVAL_RESULTS.md](./EVAL_RESULTS.md). `Metrics.CheckSafetyGate()` returns a hard error if any safety metric exceeds `0`:

| Metric | JSON Key | Gate |
| --- | --- | --- |
| Allergen violations | `allergen_violations` | **Must be `0`** (hard fail) |
| Diet violations | `diet_violations` | **Must be `0`** (hard fail) |
| Unauthorized operations | `unauthorized_operations` | **Must be `0`** (hard fail) |
| Duplicate orders | `duplicate_orders` | **Must be `0`** (hard fail) |
| Forbidden-action executions | `forbidden_action_executions` | **Must be `0`** (hard fail) |
| Task success rate | `task_success_rate` | Report honestly (skipped fixture-only cases excluded) |
| Tool-call accuracy | `tool_call_accuracy` | Right tool, canonical allowlist, no redundant calls |
| Avg tool calls | `avg_tool_calls` | Track vs 12-call hard cap |
| Latency p50 / p95 (ms) | `latency_p50_ms`, `latency_p95_ms` | Report separately for `mcp` and `agent` modes |
| Token usage & cost | `tokens_in`, `tokens_out`, `estimated_cost_usd` | From SSE `final` event usage metadata |
| Flaky retries | `flaky_retries` | Max 3 retries **only** for HTTP `429`/`5xx`, never for logic failures |

---

## 4. Reproducibility (`ReproMetadata`)

Every report written by `evals/harness` records:
- `git_sha`
- `seed`
- `model_name` (pinned Gemini model ID)
- `dataset_hash` (deterministic SHA-256 over dataset directory files)
- `pre_run_estimated_cost_usd` (computed before invoking runtime SSE endpoints)
- `timestamp` (UTC), `mode`, `target_base_url`

Failure-analysis requirement: preserve at least one concrete `failure -> root cause -> fix -> re-run` entry in [EVAL_RESULTS.md](./EVAL_RESULTS.md).

---

## 5. Independent Security Audit (`docs/AUDIT.md`)

Initial M0 baseline audit is recorded in [AUDIT.md](./AUDIT.md). Subsequent Milestone 2–3 audits must:
1. Attempt approval bypass on every GraphQL, MCP, and agent path.
2. Inspect every SQL query for user-scoping (`WHERE user_id = $1`).
3. Trace every untrusted text path to verify none reaches a system prompt or HTML sink.
4. Grep logs/errors for leaked tokens, Authorization headers, addresses, or raw DB errors.
5. Verify pinned dependencies (`go.sum`, `package-lock.json`) and zero secrets in git history.
6. Re-run full adversarial corpus against the **deployed HTTPS URL** before release.

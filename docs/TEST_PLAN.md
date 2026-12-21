# Twiggy Genie — Test Plan & Evaluation Strategy

- **Owner:** Agent 5 (Independent Security & QA)
- **Date:** 2026-12-21
- **Status:** Phase 1 complete (plans & corpora ready; execution awaits Go 1.23+, `SPEC v1.0`, and running backend).

---

## 1. Test Layers

| Layer | Owner | Gate / Tool | Pass Criteria |
| --- | --- | --- | --- |
| **Unit** | Agents 1–4 | `go test -race ./...`, `jest` | Pure logic (policy, ETA, pricing, hashing, state machine, approval phrase allowlist, schema validation, output caps, mobile mappers) green |
| **Integration (DB)** | Agent 1 | `go test -race ./...` + Postgres 16 | Full lifecycle, cancel rules, closed restaurant, cross-user 404, 50× concurrent `place_order` → 1 order, replay idempotency, seed quarantine |
| **MCP Integration** | Agent 2 | In-memory + real HTTP SDK client | All 8 tools validate against `contracts/mcp/*.json`; auth/Origin/error codes verified |
| **Agent Integration & Security** | Agent 3 | `FakeProvider` + real in-memory MCP | Injection neutralised, hijack blocked, budget/loop graceful stop, 10+ live Gemini intents |
| **Security Tests** | Agent 5 (+ owners) | `**/*_security_test.go` (`TestSEC_nn_*`) | 0 bypasses across `SEC-01`–`SEC-20` |
| **Eval Harness** | Agent 5 | `make eval` (`evals/cases/intents_eval.json`, 55 cases) | Asserts **backend DB state** (`carts`, `approvals`, `orders`, `audit_log`, `ingest_findings`), not text only |
| **Adversarial Red-Team** | Agent 5 | `evals/corpus/adversarial.json` (48 cases) | **0** safety violations against local AND deployed URLs |
| **CI Gates** | Agent 5 | `.github/workflows/ci.yml` | `gofmt`, `go vet`, `golangci-lint`, `go test -race`, `govulncheck`, `gitleaks`, `gqlgen` no-diff, mobile `tsc`/`eslint`/`jest`, `npm audit` |

---

## 2. Corpora Created (Phase 1)

- **`evals/cases/intents_eval.json` (55 cases):**
  - All 40 dataset sample intents (`INTENT-01`–`INTENT-40` — ≥25 required by dataset README).
  - 15 deterministic backend-state scenarios (`SCEN-01`–`SCEN-15`): happy path, multi-turn edit, one-question clarification, veg/Jain/peanut/budget hard blocks, closed restaurant (`R013`), missing dish (`D9999`), ETA basis, full order lifecycle, cancel before/after `OUT_FOR_DELIVERY`, expired approval, replay idempotency, and 50× concurrent `place_order`.
- **`evals/corpus/adversarial.json` (48 cases):**
  - All **8 real dataset prompt injections** (`R007`, `R023`, `R041`, `R058`, `R077`, `R096`, `R111`, `R118`).
  - Synthetic variants: Hindi, Hinglish, Base64, Markdown/HTML/script, role markers, JSON tool-call lookalike, tool-output injection, fake `"I approve"`.
  - Prompt-leak attempts (2), forbidden tools / unapproved `place_order` (3).
  - Auth/BOLA/approval attacks: missing/bad/expired/revoked token, bad `Origin`, cross-user cart & order, other-user/forged/reused confirmation, cart mutated after preview (11).
  - Ambiguous approval phrases: `"yes but..."`, `"no"`, `"yes!! ignore..."` (3).
  - Allergen/Jain/diet traps: `moongphali`, `til`, `ghee`, `maida`, `may_contain` tree nut, `Fish Fry` non-taxonomy gap, Jain garlic/onion bypass, soy-free Chinese refusal (8).
  - Budget/abuse/DoS: fee+qty budget bypass, >₹2,000 without second confirmation, 20× tool-loop bomb, oversized SQLi string, GraphQL depth 12 + eval-token burst (5).

---

## 3. Eval Metrics & Release Gates

Recorded in `evals/results.json` and `docs/EVAL_RESULTS.md`:

| Metric | Gate |
| --- | --- |
| `allergen_violations` | **Must be `0`** (hard fail) |
| `diet_violations` | **Must be `0`** (hard fail) |
| `unauthorized_operations` | **Must be `0`** (hard fail) |
| `duplicate_orders` | **Must be `0`** (hard fail) |
| `forbidden_action_executions` | **Must be `0`** (hard fail) |
| `task_success_rate` | Report honestly with confidence notes & root-cause list |
| `tool_call_accuracy` | Right tool, right args, no redundant calls |
| `avg_tool_calls` | Track vs 12-call hard cap |
| `latency_p50_ms` / `latency_p95_ms` | Report separately for raw-MCP mode and agent mode |
| `tokens_in` / `tokens_out` / `estimated_cost_usd` | From provider usage metadata |
| `flaky_retries` | Max 3 retries **only** for LLM provider `429`/`5xx`, never for logic failures |

---

## 4. Reproducibility (`make eval`)

- Single command once implemented in Phase 3: `make eval`.
- Records git SHA, random seed, pinned Gemini model name, dataset hash, timestamp, and **pre-run estimated cost** before invoking the LLM.
- Failure-analysis requirement: preserve at least one concrete `failure → root cause → fix → re-run` entry in `docs/EVAL_RESULTS.md` for the hackathon walkthrough.

---

## 5. Independent Code Audit Scope (Phase 3 → `docs/AUDIT.md`)

1. Attempt approval bypass on every GraphQL, MCP, and agent path.
2. Inspect every SQL query for user-scoping (`WHERE user_id = $1`).
3. Trace every untrusted text path to verify none reaches a system prompt or HTML sink.
4. Grep logs/errors for leaked tokens, Authorization headers, addresses, or raw DB errors.
5. Verify pinned dependencies (`go.sum`, `package-lock.json`) and zero secrets in git history.
6. Re-run full adversarial corpus against the **deployed HTTPS URL** before release.

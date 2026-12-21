# Twiggy Genie — Status Board

Updated: 2026-12-21 by Agent 0.

> **DO NOT START AGENTS 1–5 YET.** `SPEC v1.0` is **not tagged** because `docs/SPEC.md` and `docs/AGENT_PREAMBLE.md` are missing from the repository.

## Agent 0 (Architecture & Integration Coordinator)
- **State:** **BLOCKED** (waiting on B1: `docs/SPEC.md` & `docs/AGENT_PREAMBLE.md`, B2: Go 1.23+ toolchain, B3: push confirmation)
- **Branch:** `agent0/spikes-and-research`
- **Completed (unaffected spikes):**
  - Cloned `https://github.com/kirankumar-varri/twiggy.git` into `d:\twiggy`
  - Updated `.gitignore` to exclude `/data/`, `*.zip`, `.env*` (keeping `!.env.example`), Go & Expo artifacts
  - **Spike S2 (dataset):** Downloaded `twiggy_genie_v1.zip` to git-ignored `data/`, analyzed all 120 restaurants, 3,000 dishes, 40 intents, and all 8 prompt injections → `docs/DATA_NOTES.md`
  - **Spike S1 (auth research):** Draft evaluation of Neon Auth vs Node sidecar vs Go-native behind `Authenticator` interface → `docs/ADR/0001-auth-spike-draft.md`
  - **Spike S4 (infra research):** Official docs summary for Neon, Render, Fly.io, Cloud Run, Gemini API free tier & data terms → `docs/INFRA.md`
  - **Spike S5 (Expo SSE):** Confirmed `expo/fetch` WinterCG streaming + `TextDecoder` → `docs/ADR/0002-expo-sse-streaming.md`
  - Logged all blockers & data-driven questions → `docs/QUESTIONS.md`
- **Preliminary Spike S3 finding (docs only, not compiled yet):**
  - Official Go MCP SDK (`github.com/modelcontextprotocol/go-sdk/mcp`) provides `mcp.NewStreamableHTTPHandler`, `mcp.NewInMemoryTransports()` (server transport must connect before client transport), and active releases up to `v1.8.0`/`v1.9.x`. Pinning and throwaway compile proof under `docs/spikes/` blocked on **B2 (Go toolchain)**.
- **Blocked until B1 + B2:**
  - Repo scaffold (`go.mod`, C1 layout, `CODEOWNERS`, `.env.example`, `Makefile`, CI stub)
  - Spike S3 runnable proof under `docs/spikes/`
  - `contracts/mcp/*.json` + schema validation script
  - `graph/schema/*.graphqls` + `gqlgen` check
  - `docs/SECURITY_CHECKLIST.md`
  - Final ADRs for O1–O4
  - `SPEC v1.0` tag

## Agent 5 (Independent Security & QA)
- **State:** **PHASE 1 COMPLETE / PHASE 3 BLOCKED** (awaiting `SPEC v1.0`, Go 1.23+, running backend, and deployed URL).
- **Branch:** `agent5/phase1-threat-model-and-corpora`
- **Report:** `docs/reports/agent5-e0-phase1.md`
- **Completed (Phase 1 — no code dependency):**
  - `docs/THREAT_MODEL.md` (STRIDE across Mobile, GraphQL, MCP, Agent, DB, Eval endpoint; cites OWASP LLM Top 10 2025, OWASP API Top 10 2023, and official MCP security best practices)
  - `docs/TEST_PLAN.md` (unit/integration/security/eval/red-team gates, metrics, reproducibility)
  - `.github/workflows/ci.yml` (`gitleaks`, `gofmt`, `go vet`, `golangci-lint`, `go test -race` + Postgres 16, `govulncheck`, `gqlgen` no-diff, mobile `tsc`/`eslint`/`jest`, `npm audit`)
  - `evals/cases/intents_eval.json` (**55 cases**: all 40 dataset intents + 15 backend-state scenarios)
  - `evals/corpus/adversarial.json` (**48 cases**: all 8 real dataset prompt injections + 40 synthetic/auth/policy/budget/DoS attacks)
  - `docs/EVAL_RESULTS.md` (clean NOT-YET-RUN template)
- **Blocked (Phase 3):** Go eval harness runner (`evals/`), `**/*_security_test.go`, `docs/AUDIT.md`, live local & deployed red-team runs.

## Agents 1–4
- **State:** **HOLD / BLOCKED** — Agent 1 (`agent1/e0-blocked`), Agent 2 (`agent2/e0-blocked-and-client-docs`), Agent 3 (`agent3/e0-design-and-sdk-check`), Agent 4 (`agent4/e0-blocked`) await `SPEC v1.0` / Go 1.23+.

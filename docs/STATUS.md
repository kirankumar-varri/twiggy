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

## Agent 4 (Expo React Native Mobile App)
- **State:** **BLOCKED (PREREQUISITES NOT MET)** — stopped before writing `mobile/**` GraphQL operations or screens.
- **Branch:** `agent4/e0-blocked`
- **Report:** `docs/reports/agent4-e0-blocked.md`
- **Prerequisites check:**
  - `graph/schema/*.graphqls` (frozen SDL for `graphql-codegen`): **MISSING**
  - `docs/SPEC.md` (`SEC-18`, error codes, budget label, approval mode strings, subscription support): **MISSING**
  - Spike S5 (`docs/ADR/0002-expo-sse-streaming.md`): **EXISTS** (`expo/fetch` WinterCG streaming + `TextDecoder`)
  - Auth ADR (`docs/ADR/0001-auth-spike-draft.md`): **DRAFT ONLY** (not finalized against `SPEC.md`; Google PKCE confirmation pending)
  - ADR O2 (budget basis label — food subtotal vs payable total): **MISSING**
  - Toolchain: Node `v26.13.0`, npm `12.0.2` installed (ready once SDL lands).
- **Action:** No `mobile/` scaffold or hand-written GraphQL types created. Ready to scaffold Expo (TS strict) + codegen + mock server immediately once `graph/schema/*.graphqls` and finalized ADRs land.

## Agents 1–3, 5
- **State:** **HOLD / BLOCKED** — Agent 1 (`agent1/e0-blocked`), Agent 2 (`agent2/e0-blocked-and-client-docs`), Agent 3 (`agent3/e0-design-and-sdk-check`) are blocked on `SPEC v1.0` / Go 1.23+.

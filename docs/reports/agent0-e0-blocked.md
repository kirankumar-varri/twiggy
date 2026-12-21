# Agent 0 Report — E0 (Blocked on Prerequisites)

- **Date:** 2026-12-21
- **Branch:** `agent0/spikes-and-research`
- **Status:** **BLOCKED** — awaiting `docs/SPEC.md`, `docs/AGENT_PREAMBLE.md`, and Go 1.23+ toolchain.

## Done
- Cloned `https://github.com/kirankumar-varri/twiggy.git` into `d:\twiggy` (initial commit `30d310f`).
- Updated `.gitignore` to ignore `/data/`, `*.zip`, `.env*` (keeping `!.env.example`), Go, and Expo build artifacts (committed: `81eaefb`).
- **Spike S2 (dataset):** Downloaded `twiggy_genie_v1.zip` to git-ignored `data/` (not committed). Audited all 120 restaurants, 3,000 dishes, 40 intents, CSV/JSON parity, allergen/diet/jain coverage, price/prep distributions, README discrepancies (`spice_level` 0–5, `price_band` 1–3, missing `"Spice House 7"`), and all 8 prompt injections across 3 patterns → [`docs/DATA_NOTES.md`](../DATA_NOTES.md).
- **Spike S1 (auth research):** Draft evaluation of Neon Auth vs Node Better Auth sidecar vs Go-native auth behind `Authenticator` interface + `Principal{UserID,Kind,Scopes,ApprovalMode}` → [`docs/ADR/0001-auth-spike-draft.md`](../ADR/0001-auth-spike-draft.md).
- **Spike S4 (infra research):** Documented Neon Free Tier, Render, Fly.io, Google Cloud Run sleep/SSE behaviour, and Gemini API free-tier structure & data-use terms, marking unconfirmed live quotas as `unverified` → [`docs/INFRA.md`](../INFRA.md).
- **Spike S5 (Expo SSE):** Confirmed `expo/fetch` WinterCG streaming + `ReadableStream` + `TextDecoder` on iOS/Android/Web with backgrounding caveat → [`docs/ADR/0002-expo-sse-streaming.md`](../ADR/0002-expo-sse-streaming.md).
- **Preliminary Spike S3 research (docs only):** Confirmed official Go MCP SDK (`github.com/modelcontextprotocol/go-sdk/mcp`) exposes `mcp.NewStreamableHTTPHandler` and `mcp.NewInMemoryTransports()`.
- Logged blockers B1–B4 and data-driven questions Q-O1, Q-O2, Q-DATA-1 → [`docs/QUESTIONS.md`](../QUESTIONS.md).
- Initialized status board with Agents 1–5 on **HOLD** → [`docs/STATUS.md`](../STATUS.md).

## Not done (Blocked)
- Repo scaffold: `go.mod`, SPEC C1 directory layout, `CODEOWNERS`, `.env.example`, `Makefile`, CI stub (needs B1 + B2).
- Spike S3 pinned version & runnable Go throwaway proof under `docs/spikes/` (needs B2: Go toolchain).
- Final ADRs for O1, O2, O3, O4 (needs B1: `docs/SPEC.md`).
- `contracts/mcp/*.json` + input/output/error examples + schema validation script (needs B1: SPEC C4).
- `graph/schema/*.graphqls` + `gqlgen` SDL validation (needs B1 + B2: SPEC C5 + Go).
- `docs/SECURITY_CHECKLIST.md` (needs B1: SPEC `SEC-nn` IDs).
- `SPEC v1.0` tag and start announcement for Agents 1–5.

## Deviations from SPEC
- None (cannot verify against `docs/SPEC.md` until supplied).
- Note on Rule 5 vs follow-up instruction: latest user message requested committing to `https://github.com/kirankumar-varri/twiggy.git` after each step; see B3 in `docs/QUESTIONS.md` for push confirmation.

## Commands run + results
- `git clone https://github.com/kirankumar-varri/twiggy.git .` → exit 0 (`30d310f Initial commit`).
- `git checkout -b agent0/spikes-and-research` → exit 0.
- `git add .gitignore; git commit -m "chore: ..."` → exit 0 (`81eaefb`).
- `curl.exe -fsSL -o data\twiggy_genie_v1.zip https://d2ufls9ug2ki79.cloudfront.net/uploaded/1797832421911-twiggy_genie_v1.zip` → exit 0 (87,361 bytes).
- `Expand-Archive -Path data\twiggy_genie_v1.zip -DestinationPath data -Force` → extracted 6 files; `git status` clean (ignored).
- `node analyze_data.mjs` / `analyze_deep.mjs` / `analyze_base.mjs` → exit 0; metrics recorded in `docs/DATA_NOTES.md`.
- `go version` → **not found** (`CommandNotFoundException`).
- `python --version` → `Python 3.12.10` (sandbox prefix error when invoked inside sandbox); `node --version` → `v26.13.0`.

## SEC-nn items covered with test names
- N/A — `docs/SPEC.md` (source of `SEC-nn` IDs) is missing, and no Go feature code or contract tests exist yet.

## Open risks
- **Hidden eval cold starts:** Render Free sleeps after 15 min (~1 min cold start); Fly no-card stops after 5 min.
- **Gemini Free Tier privacy:** Unpaid API requests may be used by Google to improve products — zero real PII/tokens/secrets may ever be sent.
- **Dataset allergen gaps:** `Fish Fry` (`n=93`) has `allergens: []` (`fish` not in dataset taxonomy); `Masala Dosa`/`Bhel Puri` omit real-world `dairy`/`gluten`.
- **Intent #6 mismatch:** `"Spice House 7"` does not exist in `restaurants.json`.
- **Unverified live quotas:** Gemini RPM/TPM/RPD and Cloud Run / Render exact free monthly caps must be checked in live dashboards before M6.

## Blockers
- **B1 (CRITICAL):** Provide `docs/SPEC.md` and `docs/AGENT_PREAMBLE.md`.
- **B2 (CRITICAL):** Install Go 1.23+ (or approve installing via `winget`/`choco`).
- **B3:** Confirm whether to push branch `agent0/spikes-and-research` (or `main`) to `https://github.com/kirankumar-varri/twiggy.git`.
- **B4:** Confirm `d:\twiggy` is the intended repo root (vs `twiggy-genie`).

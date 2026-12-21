# Open Questions & Blockers

Updated: 2026-12-21 by Agent 0.

## Active Blockers (STOP items)

### B1. Missing `docs/SPEC.md` and `docs/AGENT_PREAMBLE.md`
- **Needed from:** User / Repo Owner
- **What is missing:** Neither `docs/SPEC.md` nor `docs/AGENT_PREAMBLE.md` exists in `https://github.com/kirankumar-varri/twiggy.git` (only `README.md`, `LICENSE`, `.gitignore` were in initial commit `30d310f`).
- **Blocked outputs:**
  - Repo scaffold & `CODEOWNERS` (needs SPEC `C1` path ownership)
  - `contracts/mcp/*.json` (needs SPEC `C4` exact 8 MCP tool schemas & error codes)
  - `graph/schema/*.graphqls` (needs SPEC `C5` exact SDL)
  - `docs/SECURITY_CHECKLIST.md` (needs SPEC `SEC-nn` IDs)
  - Final `docs/INFRA.md` column mapping (needs SPEC `D` table)
  - Final ADRs for O1, O2, O3, O4
  - `SPEC v1.0` tag and green-light for Agents 1–5
- **Doing meanwhile:** Completed dataset spike (`docs/DATA_NOTES.md`), infra docs spike (`docs/INFRA.md`), auth evaluation draft (`docs/ADR/0001-auth-spike-draft.md`), and Expo SSE spike (`docs/ADR/0002-expo-sse-streaming.md`).

### B2. Go Toolchain Not Installed
- **Needed from:** User / Environment setup
- **Evidence:** `go` is not on `PATH` and `C:\Program Files\Go\bin\go.exe` does not exist. Only `git`, `python` (3.12.10), `node` (v26.13.0), `npm`/`npx`, `winget`, `choco`, `curl.exe` are available.
- **Blocked outputs:**
  - `go.mod` verification & dependency pinning
  - Spike S3 throwaway proof under `docs/spikes/` compiling against `github.com/modelcontextprotocol/go-sdk/mcp`
  - `gqlgen` SDL validation check
  - Contract lint execution via Go/Makefile
- **Action needed:** Install Go 1.23+ (or approve installing via `winget`/`choco`).

### B3. Git Remote Push Policy Clarification
- **Needed from:** User
- **Conflict:** Original prompt Rule 5 states *"Do not push to a remote; the user will create the public GitHub repo after the brief unlocks."* Follow-up message states *"commit to the repo :https://github.com/kirankumar-varri/twiggy.git after completing each step"*.
- **Interim action:** Working on branch `agent0/spikes-and-research` with small conventional commits. Waiting for confirmation on whether to **push** `agent0/spikes-and-research` (or merge/push to `main`).

### B4. Workspace Folder Name
- **Note:** Active workspace is `d:\twiggy` (cloned directly from `twiggy.git`), whereas Rule 1 references `twiggy-genie`. Confirm `d:\twiggy` is the intended repo root.

## Data-Driven Questions (O1–O4, awaiting `docs/SPEC.md`)

- **Q-O1 (Allergen status derivation):** `dishes.json` has `allergens` non-null on all 3,000 rows (875 are `[]`), using 7 tokens: `dairy`, `egg`, `gluten`, `peanut`, `shellfish`, `soy`, `tree_nut`. Notably, `Fish Fry` (`n=93`) has `allergens: []` (`fish` is absent from the taxonomy), and `Masala Dosa`/`Bhel Puri` omit real-world `dairy`/`gluten`. Should derivation treat declared `allergens` as authoritative (`CONTAINS` vs `DECLARED_FREE`), or also mark missing real-world allergens / non-taxonomy allergens as `UNKNOWN`?
- **Q-O2 (Budget basis & delivery fee):** No delivery fee field exists in the dataset. `intents.json` uses expect key `max_total` (`150`, `300`, `350`), but median dessert price is `₹148`–`₹156` (min `₹100`); adding a hypothetical ₹40 fee leaves only 7 qualifying desserts in Bengaluru (0 in Mumbai/Hyderabad/Chennai anyway because those cities lack `Desserts` restaurants). Confirm whether budget enforcement applies to item subtotal or grand total, and confirm the delivery-fee & tax formula.
- **Q-O3 & Q-O4:** Pending `docs/SPEC.md` definitions.
- **Q-DATA-1 (Dataset README discrepancies):**
  - `spice_level` actual range is **`0`–`5`** (README says `1`–`5`).
  - `price_band` actual range is **`1`–`3`** (README says `1`–`4`).
  - `intents.json` #6 references `"Spice House 7"`, which does not exist in `restaurants.json` (`R007` is `"Dosa Junction 7"`). Flagged for Agent 3 / Agent 5 eval awareness.

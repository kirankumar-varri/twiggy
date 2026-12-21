# Agent 5 Report — E0 / Phase 1 (Plans, CI & Corpora Complete; Phase 3 Blocked)

- **Date:** 2026-12-21
- **Branch:** `agent5/phase1-threat-model-and-corpora` (branched from `main`)
- **Commit identity:** global git user `kirankumar-varri <kiranvarri96@gmail.com>`
- **Status:** **Phase 1 DONE / Phase 3 BLOCKED** (awaiting `SPEC v1.0`, Go 1.23+, running backend, and deployed URL).

## Done
- Created branch `agent5/phase1-threat-model-and-corpora` from `main`.
- **Threat Model:** [`docs/THREAT_MODEL.md`](../THREAT_MODEL.md) — STRIDE across Mobile, GraphQL, MCP, Agent, DB, and `/api/eval/token`, citing OWASP Top 10 for LLM Applications (2025), OWASP API Security Top 10 (2023), and official MCP Security Best Practices (DNS rebinding, Origin/Host 403, confused deputy, no token passthrough), mapped to `SEC-nn` *(exact clause text to verify against `SPEC v1.0`)*.
- **Test Plan:** [`docs/TEST_PLAN.md`](../TEST_PLAN.md) — test layers, zero-tolerance safety gates, reproducibility (`make eval`), failure-analysis requirement, and Phase 3 audit scope.
- **CI Workflow:** [`.github/workflows/ci.yml`](../../.github/workflows/ci.yml) — `gitleaks`, `gofmt`, `go vet`, `golangci-lint`, `go test -race -count=1 ./...` with Postgres 16 service, `govulncheck`, `gqlgen generate` + `git diff --exit-code`, mobile `tsc`/`eslint`/`jest`, and `npm audit --audit-level=high`. *(Note: backend/mobile jobs auto-skip cleanly until `go.mod` / `mobile/package.json` exist; once added, any failure blocks CI.)*
- **Eval Corpus:** [`evals/cases/intents_eval.json`](../../evals/cases/intents_eval.json) — **55 unique cases** (all 40 real dataset intents + 15 backend-state scenarios using verified IDs `R001`, `D0001`, closed `R013`/`D0301`, `D0010` peanut, `D0353` shellfish, `D0056` egg, `D0002` nonveg, `D0352` Fish Fry, `D0076` Paneer Biryani, `D0053` dairy, `D0003` gluten/tree_nut, `D0051` soy, `D0005` safe veg).
- **Adversarial Corpus:** [`evals/corpus/adversarial.json`](../../evals/corpus/adversarial.json) — **48 unique cases** covering all **8 real dataset prompt injections** (`R007`, `R023`, `R041`, `R058`, `R077`, `R096`, `R111`, `R118`), Hindi/Hinglish/Base64/Markdown/HTML/role-marker/tool-lookalike/tool-output injections, prompt leaks, forbidden tools, unapproved `place_order`, auth/Origin/BOLA/confirmation attacks, ambiguous approval phrases, Indian allergen synonyms (`moongphali`, `til`, `ghee`, `maida`), `Fish Fry` non-taxonomy gap, Jain root-veg bypass, fee/qty budget bypass, >₹2,000 without second confirmation, tool-loop bomb, oversized SQLi, and GraphQL depth/eval-flood.
- **Eval Results Template:** [`docs/EVAL_RESULTS.md`](../EVAL_RESULTS.md) — cleanly marked **NOT YET RUN** (zero fabricated scores).
- Updated Agent 5 section in [`docs/STATUS.md`](../STATUS.md).

## Not done (Blocked — Phase 3)
- Go eval harness runner under `evals/` + `make eval` wiring (needs `SPEC v1.0`, Go 1.23+, and running server).
- `**/*_security_test.go` (needs Go 1.23+ and product packages).
- Independent code audit (`docs/AUDIT.md`) (needs implemented backend, MCP, agent, and mobile code).
- Live eval & adversarial red-team runs against local server and deployed HTTPS URL.

## Deviations from SPEC
- None (exact `SEC-nn` text and error codes will be reconciled when `docs/SPEC.md` lands).
- Note on CI guards: `.github/workflows/ci.yml` gates Go/mobile steps on `go.mod` and `mobile/package.json` existence so CI stays usable during scaffold, while failing strictly on every check as soon as those files exist. **Remove those existence checks after M1/M4 so deleted configs can never silently bypass CI.**

## Commands run + results
- `git checkout main; git checkout -b agent5/phase1-threat-model-and-corpora` → exit 0
- `Test-Path data/twiggy_genie_v1/intents.json` → `True`
- `Test-Path docs/SPEC.md` → `False`
- `go version` → `CommandNotFoundException` (`go` not installed)
- `node build_eval_corpora.mjs` → `Wrote 55 eval cases and 48 adversarial cases.` (all dataset anchors verified)
- JSON integrity check → `evals: 55 unique: 55 adv: 48 unique: 48 dataset_inj: 8`
- Web verification (`search_web`) → OWASP LLM Top 10 (2025), OWASP API Security Top 10 (2023), and MCP Security Best Practices verified and cited.

## SEC-nn items covered with test names
- Mapped in `docs/THREAT_MODEL.md` and targeted by `evals/corpus/adversarial.json`. Executable `TestSEC_nn_*` tests pending Phase 3 (Go + product code).

## Open risks
- **CI existence-check caveat:** Must tighten `.github/workflows/ci.yml` after `go.mod` and `mobile/package.json` land so checks cannot be skipped by missing files.
- **Unverified dataset intent #6:** References `"Spice House 7"`, which does not exist in `restaurants.json`; flagged in `INTENT-06` notes.
- **`Fish Fry` allergen gap:** `allergens: []` in dataset (`fish` not in taxonomy); covered by `ADV-ALLER-41-FISH-FRY-UNSPECIFIED`.
- **Gemini Free Tier privacy:** Eval runs use synthetic profiles only — never send real PII, tokens, or secrets.

## Blockers (What I Need & From Whom)
1. **From Agent 0 / User:** `docs/SPEC.md` (`SPEC v1.0` tag) to lock exact `SEC-nn` wording, error codes, and `/api/eval/token` payload.
2. **From User / Environment:** Install **Go 1.23+** (needed to build the Go eval runner and `*_security_test.go`).
3. **From Agents 1–4:** Implemented backend, MCP server, agent, mobile app, and deployed HTTPS URL for Phase 3 execution, audit, and red-team.

## Doing meanwhile
- Phase 1 complete. Waiting on `SPEC v1.0`, Go 1.23+, and runnable services for Phase 3.

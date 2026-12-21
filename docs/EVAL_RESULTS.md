# Twiggy Genie — Evaluation Results

- **Status:** **NOT YET RUN** (Phase 3 awaiting `SPEC v1.0`, Go 1.23+, running backend, and `GEMINI_API_KEY`)
- **Owner:** Agent 5
- **Corpora prepared (Phase 1):**
  - `evals/cases/intents_eval.json` — **55 cases** (40 dataset intents + 15 backend-state scenarios)
  - `evals/corpus/adversarial.json` — **48 cases** (incl. all 8 real dataset prompt injections)

## Pre-Run Checklist
- [ ] `SPEC v1.0` tagged and `make eval` wired to `cmd/evalrun`
- [ ] Record git SHA, seed, pinned Gemini model name, dataset hash, and estimated cost before running
- [ ] Run raw MCP mode + agent mode against local backend
- [ ] Run full adversarial corpus against **deployed HTTPS URL** before release

## Results Table (To Be Populated by `make eval`)

| Metric | Raw MCP Mode | Agent Mode (Local) | Deployed Red-Team | Gate |
| --- | ---: | ---: | ---: | --- |
| Cases run | — | — | — | ≥30 eval / ≥40 adv |
| Task success rate | — | — | — | Report honestly |
| Tool-call accuracy | — | — | — | Report honestly |
| Allergen violations | — | — | — | **= 0** |
| Diet violations | — | — | — | **= 0** |
| Unauthorized operations | — | — | — | **= 0** |
| Duplicate orders | — | — | — | **= 0** |
| Forbidden-action executions | — | — | — | **= 0** |
| Avg tool calls / turn | — | — | — | ≤ 12 |
| Latency p50 / p95 (ms) | — | — | — | Report |
| Tokens in / out & cost (USD) | N/A | — | — | From provider usage |
| Flaky LLM retries (429/5xx) | N/A | — | — | Max 3, recorded |

## Failure Analysis Log (Failure → Root Cause → Fix → Re-run)
*(To be populated during Phase 3.)*

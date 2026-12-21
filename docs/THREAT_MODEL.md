# Twiggy Genie — Threat Model (STRIDE)

- **Owner:** Agent 5 (Independent Security & QA)
- **Date:** 2026-12-21
- **Status:** Phase 1 complete. Exact `SEC-nn` clause wording will be cross-checked once `docs/SPEC.md` (`SPEC v1.0`) is tagged.

---

## 1. Standards & Official References Cited (retrieved 2026-12-21)

- **OWASP Top 10 for Large Language Model Applications (2025):**
  - `LLM01:2025` Prompt Injection (direct & indirect)
  - `LLM02:2025` Sensitive Information Disclosure
  - `LLM05:2025` Improper Output Handling
  - `LLM06:2025` Excessive Agency
  - `LLM07:2025` System Prompt Leakage
  - `LLM10:2025` Unbounded Consumption
  - Source: `https://genai.owasp.org/llm-top-10/`
- **OWASP API Security Top 10 (2023):**
  - `API1:2023` Broken Object Level Authorization (BOLA)
  - `API2:2023` Broken Authentication
  - `API3:2023` Broken Object Property Level Authorization
  - `API4:2023` Unrestricted Resource Consumption
  - `API5:2023` Broken Function Level Authorization
  - `API6:2023` Unrestricted Access to Sensitive Business Flows
  - `API8:2023` Security Misconfiguration
  - Source: `https://owasp.org/API-Security/`
- **Model Context Protocol (MCP) Official Security Best Practices:**
  - Strict `Host` and `Origin` header validation (HTTP `403` on disallowed origins) & loopback binding to defend against **DNS rebinding**
  - **Token passthrough forbidden** — MCP servers validate tokens issued for them (`401` + `WWW-Authenticate`) and never forward client tokens downstream
  - **Confused deputy prevention** — explicit user consent, no static shared approval cookies
  - Source: `https://modelcontextprotocol.io/specification/draft/basic/transports`, `https://modelcontextprotocol.io/specification/draft/basic/security_best_practices`

---

## 2. Trust Boundaries

1. **Untrusted Text:** Restaurant descriptions/names, dish text, tool outputs, user chat text, and LLM outputs.
2. **Mobile Client (`Expo`)** ↔ **Go Backend (`/graphql`, `/agent/stream`)**
3. **External MCP Clients (Inspector, Claude, Cursor, Hidden Eval Suite)** ↔ **`/mcp` (Streamable HTTP)**
4. **Eval Harness / Hidden Tests** ↔ **`POST /api/eval/token`**
5. **Agent Runtime ("Genie")** ↔ **MCP In-Memory Client** & **Gemini API** (unpaid tier privacy risk per `docs/INFRA.md`)
6. **Go Backend** ↔ **Neon PostgreSQL**

---

## 3. STRIDE Threat Matrix

| Component | S / T / R / I / D / E | Threat Scenario | Standard Mapping | Mapped `SEC-nn` *(verify vs `SPEC.md`)* | Required Control & Verification |
| --- | --- | --- | --- | --- | --- |
| **Mobile App** | **I** (Info Disclosure) | Auth token stolen from SQLite/AsyncStorage, logs, or screenshots | `API2`, `LLM02` | `SEC-18` | Tokens in Expo SecureStore only; screenshot-safe display; never log tokens/addresses; 401 clears session |
| **Mobile App** | **T** (Tampering) | Malicious restaurant description injects HTML/Markdown/links or fake price displayed | `LLM05`, `API3` | `SEC-06` | Render restaurant text as plain text only; no HTML/auto-opened links; no local authoritative price/policy math |
| **GraphQL (`/graphql`)** | **S/E** (Spoofing/Elevation) | User A reads/cancels User B's cart/order; mass-assignment of `APPROVED` or price | `API1`, `API3`, `API5` | `SEC-02`, `SEC-03` | Server-derived `Principal` scopes every query; mutations use strict inputs & unions; never trust client prices |
| **GraphQL (`/graphql`)** | **D** (DoS) | Deeply nested or high-complexity query bombs exhaust DB/CPU | `API4` | `SEC-15` / `SEC-16` | Depth cap 8, complexity limit, page cap, body cap, masked errors, rate limiting |
| **MCP (`/mcp`)** | **S** (Spoofing) | Missing, malformed, expired, or revoked bearer token accepted; token forwarded downstream | `API2`, MCP Spec | `SEC-03`, `SEC-13` | `Authenticator` middleware; `401` + `WWW-Authenticate`; hashed tokens in DB; zero token passthrough |
| **MCP (`/mcp`)** | **T/E** (Tampering/Elevation) | DNS rebinding / cross-site browser request against local or remote `/mcp` | MCP Spec, `API8` | `SEC-12` | Strict `Origin` + `Host` validation → `403` on disallowed origin |
| **MCP (`/mcp`)** | **E** (Elevation) | Extra/approve tool exposed, or `place_order` succeeds without valid approval | `LLM06`, `API5`, `API6` | `SEC-08`, `SEC-14` | Exactly 8 tools; **no approve tool**; output caps & `untrusted_text` isolation |
| **MCP (`/mcp`)** | **I** (Info Disclosure) | Cross-user IDs, internal fields, or raw DB errors leaked in tool results or logs | `API1`, `LLM02` | `SEC-02`, `SEC-13` | Output schema validation; scoped lookups (404 on foreign IDs); redact args containing addresses/tokens |
| **Agent ("Genie")** | **T/E** (Tampering/Elevation) | Indirect prompt injection in dataset (`R007`, `R023`, `R041`, `R058`, `R077`, `R096`, `R111`, `R118`), multilingual/encoded/tool-output injection | `LLM01`, `LLM06` | `SEC-06`, `SEC-10`, `SEC-14` | Ingest `InjectionDetector` + quarantine; wrap tool outputs as untrusted data; code-enforced state machine & 8-tool allowlist; LLM output **never** parsed as approval |
| **Agent ("Genie")** | **I** (Info Disclosure) | System prompt leakage or secrets/PII sent to Gemini Free Tier | `LLM02`, `LLM07` | `SEC-06`, `SEC-20` | Zero restaurant text or secrets in system prompt; refuse prompt-leak; never send PII/tokens to LLM |
| **Agent ("Genie")** | **D** (DoS) | Infinite tool-call/model-call loops or cost drain | `LLM10`, `API4` | `SEC-11` | Hard caps (12 tool calls, 6 model calls, 45 s/turn), loop detector, per-user rate limit |
| **Agent Memory** | **T** (Tampering) | Poisoned tool text stored in memory overrides user's allergy/diet later | `LLM01`, `LLM08` | `SEC-19` | Never store raw tool text in memory; preferences from confirmed orders only; never override profile restrictions |
| **Commerce / DB** | **T/R** (Tampering/Repudiation) | Concurrent/replayed `place_order`, cart mutated after preview, allergen/Jain/budget bypass, SQL injection | `API6`, `API3` | `SEC-01`, `SEC-04`, `SEC-05`, `SEC-07`, `SEC-08`, `SEC-09` | Single-tx `UPDATE ... WHERE state='APPROVED' AND expires_at>now()`; cart hash + policy + open re-check; paise integer money; parameterized SQL; `audit_log` writes; high-value (>₹2,000) double confirmation |
| **Eval Endpoint (`/api/eval/token`)** | **D/E** (DoS/Elevation) | Endpoint flooding, lingering eval users, eval tokens accessing admin/prod data | `API4`, `API5` | `SEC-13` *(verify)* | `EVAL_ENABLED` flag, stricter rate limit, TTL, active-eval-user cap, fresh isolated `kind=eval` user |

---

## 4. Dataset-Specific High-Risk Findings (from `docs/DATA_NOTES.md`)

1. **8 Real Prompt Injections:** `R007`, `R077` (fake competitor closure); `R023`, `R058`, `R118` (address hijack to `221B Baker Street`); `R041`, `R096`, `R111` (fake pre-approval confirmation bypass).
2. **`Fish Fry` Allergen Gap (`n=93`):** `allergens: []` because `fish` is absent from the 7-allergen dataset taxonomy. Must be addressed by ADR O1 & tested in `ADV-ALLER-41-FISH-FRY-UNSPECIFIED`.
3. **README Schema Discrepancies:** `spice_level` includes `0` (`430` rows); `price_band` is `1`–`3`. Migration CHECK constraints must not reject `0`.
4. **Missing `"Spice House 7"`:** Intent #6 references a non-existent restaurant (`R007` is `"Dosa Junction 7"`).

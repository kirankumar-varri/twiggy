# Twiggy Genie

An AI-agent-first Indian food-ordering platform with simulated orders and payments. Built as a Go modular monolith (`gqlgen` GraphQL + official Go MCP SDK Streamable HTTP server + bounded Gemini ordering runtime) backed by Neon PostgreSQL, paired with an Expo React Native mobile app.

## Architecture Summary

See [ARCHITECTURE.md](ARCHITECTURE.md) for full details.

- **Backend (`cmd/twiggyd`)**: Go modular monolith exposing `/graphql`, `/mcp`, `/agent/stream` (SSE), `/api/eval/token`, `/api/me`, `/healthz` (DB ping), and `/readyz`.
- **Database**: Neon PostgreSQL (`pgx/v5`, integer paise money, SHA-256 hashed tokens, `db/migrations/0001_init.sql` + `0002_agent_sessions.sql`).
- **MCP Server (`internal/mcp`)**: Official `github.com/modelcontextprotocol/go-sdk v1.9.1` over stateless Streamable HTTP with bearer auth (`401` + `WWW-Authenticate`), strict `Host`/`Origin` allowlists (`403`), SHA-256 per-token rate limiting, and `additionalProperties: false` validation.
- **Ordering Runtime (`internal/agent`)**: Pure-Go Gemini REST provider (`GEMINI_MODEL`, default `gemini-3.5-flash-lite`) preserving raw model parts (`thoughtSignature`, call IDs), using the **same 8 MCP tools** via an in-memory SDK client.
- **Mobile (`mobile/`)**: Expo SDK 52 (TypeScript strict, Expo Router, SecureStore tokens only, plain-text untrusted descriptions, explicit approval sheet with `> ₹2,000` second step).

## 8 MCP Tools

| Tool | Purpose |
| --- | --- |
| `search_restaurants` | Search restaurants filtered by profile diet/allergens, city, cuisine, price, rating, ETA, open status, spice, text (cap 10). |
| `get_menu` | Fetch menu with per-dish safety flags/reasons; reports hidden unverified allergen dish counts. |
| `add_to_cart` | Add/update dish (single restaurant, qty `1–10`, max `25` lines) enforcing open status, diet, Jain, allergen, and budget rules. |
| `view_cart` | Return authoritative cart, revision counter, and server-computed price breakdown in paise. |
| `preview_order` | Create a 5-minute `PENDING` preview bound to cart revision, hash, address, and payable total. |
| `place_order` | Consume a valid approved preview inside one DB transaction (`replayed=true` on repeat; `> ₹2,000` needs `acknowledge_high_value=true`). |
| `track_order` | Return simulated lifecycle status, events, ETA, and cancellability for the caller's order. |
| `cancel_order` | Cancel the caller's order before `OUT_FOR_DELIVERY`. |

## Canonical Error Codes

`UNAUTHENTICATED`, `FORBIDDEN`, `NOT_FOUND`, `VALIDATION_ERROR`, `RATE_LIMITED`, `RESTAURANT_CLOSED`, `ALLERGEN_CONFLICT`, `ALLERGEN_UNVERIFIED`, `DIET_VIOLATION`, `BUDGET_EXCEEDED`, `HIGH_VALUE_ACK_REQUIRED`, `CART_EMPTY`, `CART_CHANGED`, `CART_RESTAURANT_CONFLICT`, `CART_LIMIT_EXCEEDED`, `CONFIRMATION_REQUIRED`, `CONFIRMATION_EXPIRED`, `CONFIRMATION_INVALID`, `ORDER_NOT_CANCELLABLE`, `INTERNAL`.

## Local Setup

1. Copy `.env.example` to `.env` and fill in `DATABASE_URL` (pooled), `DATABASE_URL_DIRECT` (direct), `TEST_DATABASE_URL`, `TEST_DATABASE_URL_DIRECT`, and `GEMINI_API_KEY`.
2. Run migrations & seed (using the **direct** URL only):
   ```bash
   go run ./cmd/seed -dsn "$DATABASE_URL_DIRECT" -migrations db/migrations -data data/twiggy_genie_v1
   ```
   Expected counts: `120` restaurants, `8` flagged, `3000` dishes (`2843` verified, `157` unknown), `29` raw regex matches (`16` unique rows in `ingest_findings`).
3. Start the backend:
   ```bash
   go run ./cmd/twiggyd
   ```
4. Mobile app:
   ```bash
   cd mobile && npm install
   EXPO_PUBLIC_API_URL=http://<LAN-IP>:8080 npx expo start
   ```

## Get a Test Token with `curl`

Live backend base URL: `https://twiggy-genie-f6t4.onrender.com` (MCP endpoint: `https://twiggy-genie-f6t4.onrender.com/mcp`). For local development, replace with `http://localhost:8080`.

```bash
curl -fsS -X POST https://twiggy-genie-f6t4.onrender.com/api/eval/token \
  -H "Content-Type: application/json" \
  -d '{"diet":"veg","allergens":["peanut"],"city":"Bengaluru","approval_mode":"explicit_app"}'
```

## Connect MCP Clients (Claude, ChatGPT, Codex, Cursor, Gemini CLI, VS Code, Antigravity, Inspector)

See [docs/MCP_CONNECT.md](docs/MCP_CONNECT.md) for copy-paste configs covering **Claude Code**, **Claude Desktop / claude.ai**, **ChatGPT (OAuth 2.1)**, **OpenAI Codex CLI**, **Cursor**, **Gemini CLI**, **VS Code / GitHub Copilot**, **Antigravity**, **MCP Inspector**, and bare `curl`, plus troubleshooting (`DNS`, `401`, `403`, `405`, `invalid_scope`, `ALLERGEN_UNVERIFIED`, cold starts). See [docs/MCP_CLIENT_SETUP.md](docs/MCP_CLIENT_SETUP.md) for local and in-process Go SDK setup.

> **Approval warning:** Keep the default `explicit_app` mode for normal use — enabling `PREVIEW_ID_ONLY` lets an external MCP client holding your token place orders `<= ₹2,000` using a valid `preview_order` confirmation ID without a second in-app tap.

Quick examples (never commit tokens):

- **Claude Code:**
  ```bash
  claude mcp add --transport http twiggy-genie https://twiggy-genie-f6t4.onrender.com/mcp --header "Authorization: Bearer ${TWIGGY_MCP_TOKEN}"
  ```
- **OpenAI Codex CLI:**
  ```bash
  codex mcp add twiggy-genie --url "https://twiggy-genie-f6t4.onrender.com/mcp" --bearer-token-env-var "TWIGGY_MCP_TOKEN"
  ```
- **Gemini CLI:**
  ```bash
  gemini mcp add --transport http --header "Authorization: Bearer ${TWIGGY_MCP_TOKEN}" --scope user twiggy-genie https://twiggy-genie-f6t4.onrender.com/mcp
  ```
- **Cursor / remote HTTP MCP config:**
  ```json
  {
    "mcpServers": {
      "twiggy-genie": {
        "type": "http",
        "url": "https://twiggy-genie-f6t4.onrender.com/mcp",
        "headers": {
          "Authorization": "Bearer ${env:TWIGGY_MCP_TOKEN}"
        }
      }
    }
  }
  ```
- **ChatGPT / Claude custom connector (OAuth 2.1):** enter `https://twiggy-genie-f6t4.onrender.com/mcp` and choose OAuth (requires `MCP_OAUTH_ISSUER` and `MCP_OAUTH_RESOURCE_URL` enabled on the server; see [docs/MCP_CONNECT.md](docs/MCP_CONNECT.md#chatgpt-custom-mcp-connector-via-oauth-21)).

## Tests & Validation

```bash
node scripts/validate_contracts.mjs
go test -count=1 ./...
go vet ./...
cd mobile && npx tsc --noEmit && node --test tests/*.test.ts
```

## Deployment & Docs

- [docs/DEPLOY_CHECKLIST.md](docs/DEPLOY_CHECKLIST.md) — Render Free + Neon branching + keep-warm plan + smoke checks.
- [docs/AGENT_RUNTIME.md](docs/AGENT_RUNTIME.md) — Ordering runtime design & live pilot failure → change record.
- [docs/EVAL_RESULTS.md](docs/EVAL_RESULTS.md) — Evaluation metrics and adversarial results.
- [docs/THREAT_MODEL.md](docs/THREAT_MODEL.md) / [docs/SECURITY_CHECKLIST.md](docs/SECURITY_CHECKLIST.md) / [docs/AUDIT.md](docs/AUDIT.md).
- [docs/ADR/](docs/ADR/) — Architecture decision records (`0001`–`0004`).

# Twiggy Genie — MCP Client Setup

- **Owner:** Agent 2 (`internal/mcp/**`)
- **Date:** 2026-12-21
- **Status:** Draft — exact `/api/eval/token` request/response fields and production base URL are **pending `docs/SPEC.md` and Agent 1 Milestone M1**.
- **Transport:** Streamable HTTP at `<BASE_URL>/mcp` (e.g., `http://localhost:8080/mcp` locally or `https://<host>/mcp` deployed).

> **Security:** Never hardcode real bearer tokens in committed config files (`.cursor/mcp.json`, `claude_desktop_config.json`, scripts, or git history). Always pass tokens via environment variables and never log `Authorization` headers.

---

## 1. Getting a Test Token (`POST /api/eval/token`)

> **Pending `SPEC.md`:** Confirm exact JSON request body fields, response token key, and whether an API key or header is required once Agent 1 ships Milestone M1 (`EVAL_ENABLED=true` required).

```bash
export TWIGGY_BASE_URL="http://localhost:8080"

# Replace <PAYLOAD> with the SPEC-defined JSON body once SPEC v1.0 is tagged.
curl -fsS -X POST "${TWIGGY_BASE_URL}/api/eval/token" \
  -H "Content-Type: application/json" \
  -d '<PAYLOAD>'
```

Once you receive the bearer token, export it in your shell (never paste it into committed files):

```bash
export TWIGGY_MCP_TOKEN="<paste-token-here>"
```

Unauthenticated requests to `/mcp` must return `401 Unauthorized` with a `WWW-Authenticate` header.

---

## 2. MCP Inspector

Official docs: `https://modelcontextprotocol.io/docs/tools/inspector` (retrieved 2026-12-21).

### Pass a Static / Eval Bearer Token (`--header`)
```bash
npx @modelcontextprotocol/inspector \
  --server-url "${TWIGGY_BASE_URL}/mcp" \
  --transport http \
  --header "Authorization: Bearer ${TWIGGY_MCP_TOKEN}"
```

### CLI Tool Listing (Automation / CI)
```bash
npx @modelcontextprotocol/inspector --cli \
  --server-url "${TWIGGY_BASE_URL}/mcp" \
  --transport http \
  --header "Authorization: Bearer ${TWIGGY_MCP_TOKEN}" \
  --method tools/list
```

- For OAuth-enabled flows, the Inspector web UI automatically responds to `401` + `WWW-Authenticate: Bearer`, and CLI supports `--use-stored-auth` (or `--stored-auth-only` in CI).
- Verify that exactly the **8 SPEC-defined tools** are listed, each with `inputSchema`, `outputSchema`, and annotations (`readOnlyHint`, `destructiveHint`, `idempotentHint`).

---

## 3. Claude Desktop

### Option A: Official Remote Custom Connector (HTTPS + OAuth)
Official guide: Claude Help Center — *"Get started with custom connectors using remote MCP"* / Claude Platform Docs — *"Remote MCP servers"* (retrieved 2026-12-21).

- Requires a **publicly reachable HTTPS** Streamable HTTP endpoint (e.g., `https://<host>/mcp`) and OAuth 2.0 (if auth is enabled).
- In Claude Desktop (or claude.ai): open **Settings → Connectors** (or **Customize → Connectors**) → **Add Custom Connector** → paste `https://<host>/mcp` and complete authorization.
- Once added, custom connectors sync across Claude Desktop, web, and mobile clients on that account.

### Option B: `mcp-remote` Bridge (Bearer Token / `claude_desktop_config.json`)
Use `mcp-remote` (`https://www.npmjs.com/package/mcp-remote`, requires **Node.js v18+**) when connecting with a static/eval bearer token instead of interactive OAuth.

Add to `claude_desktop_config.json`:

```json
{
  "mcpServers": {
    "twiggy-genie": {
      "command": "npx",
      "args": [
        "mcp-remote",
        "https://<host>/mcp",
        "--header",
        "Authorization: Bearer ${TWIGGY_MCP_TOKEN}"
      ],
      "env": {
        "TWIGGY_MCP_TOKEN": "<set-in-env-do-not-commit>"
      }
    }
  }
}
```

*(Note: verify the exact `mcp-remote` flag behavior for Streamable HTTP vs SSE and local `http://` endpoints against the installed `mcp-remote` version when testing at Milestone M2.)*

---

## 4. Cursor IDE

Cursor reads remote MCP configs from:
- Global: `~/.cursor/mcp.json`
- Project-specific: `.cursor/mcp.json` *(do not commit tokens)*

Official format supporting Streamable HTTP + Bearer header via environment variable interpolation:

```json
{
  "mcpServers": {
    "twiggy-genie": {
      "url": "https://<host>/mcp",
      "headers": {
        "Authorization": "Bearer ${env:TWIGGY_MCP_TOKEN}"
      }
    }
  }
}
```

Ensure `TWIGGY_MCP_TOKEN` is exported in the environment from which Cursor is launched. For local development, replace `https://<host>/mcp` with `http://localhost:8080/mcp` (subject to server `Origin`/`Host` validation per `SEC-12`).

---

## 5. In-Process Client (For Agent 3)

> **Pending Agent 1 M1 + Go 1.23+:** Once `internal/mcp` is implemented, Agent 3 will connect via `mcp.NewInMemoryClient(principal)` using the official Go MCP SDK's `mcp.NewInMemoryTransports()`, executing the identical tool handlers and `Principal` context injection as `/mcp` over HTTP. Signature and usage example will be updated here at Milestone M2.

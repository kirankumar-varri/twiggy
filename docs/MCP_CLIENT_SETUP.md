# Twiggy Genie — MCP Client Setup

- **Endpoint:** `internal/mcp/**`
- **Date:** 2026-12-21
- **Status:** Implemented (official `github.com/modelcontextprotocol/go-sdk v1.9.1` Streamable HTTP transport)
- **Transport:** Stateless Streamable HTTP at `https://twiggy-genie-f6t4.onrender.com/mcp` (or `http://localhost:8080/mcp` locally). For the quick copy-paste guide and troubleshooting (DNS, `401`, `403`, cold starts), see [MCP_CONNECT.md](MCP_CONNECT.md). Supports `POST` with `Accept: application/json, text/event-stream` and returns `application/json` responses (`Stateless: true`, `JSONResponse: true`). `GET` and `DELETE` return `405 Method Not Allowed` with `Allow: POST`. See [ADR 0004](ADR/0004-mcp-sdk-migration.md).

> **Security:** Never hardcode real bearer tokens in committed config files (`.cursor/mcp.json`, `claude_desktop_config.json`, scripts, or git history). Always pass tokens via environment variables and never log `Authorization` headers.

---

## 1. Getting a Test Token (`POST /api/eval/token`)

Requires `EVAL_ENABLED=true` on the backend. Protected by stricter IP rate limiting and an active-eval-user cap (`EVAL_MAX_ACTIVE_USERS`) per ADR 0003 D4.

```bash
export TWIGGY_BASE_URL="https://twiggy-genie-f6t4.onrender.com"

curl -fsS -X POST "${TWIGGY_BASE_URL}/api/eval/token" \
  -H "Content-Type: application/json" \
  -d '{
    "diet": "veg",
    "allergens": ["peanut"],
    "city": "Bengaluru",
    "budget_inr": 600,
    "approval_mode": "explicit_app"
  }'
```

Response shape (ADR 0003 D4):

```json
{
  "token": "twg_evl_...",
  "user_id": "eval-...",
  "expires_at": "2026-12-21T16:00:00Z"
}
```

- `approval_mode` is optional and accepts `"explicit_app"` (default) or `"preview_id_only"`.
- Issued tokens carry the scoped eval principal (`kind: "eval"`) with scopes `catalog:read`, `cart:write`, `order:preview`, `order:place`, `order:read`, and `order:cancel`. Only SHA-256 hashes of opaque tokens are stored server-side.

Once you receive the bearer token, export it in your shell (never paste it into committed files):

```bash
export TWIGGY_MCP_TOKEN="<paste-token-here>"
```

Unauthenticated requests to `/mcp` return `401 Unauthorized` with `WWW-Authenticate: Bearer realm="twiggy-mcp"`. Disallowed browser `Origin` or `Host` headers return `403 Forbidden` (`SEC-12`).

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

- Requires a **publicly reachable HTTPS** Streamable HTTP endpoint (`https://twiggy-genie-f6t4.onrender.com/mcp`) and OAuth 2.0 (if auth is enabled).
- In Claude Desktop (or claude.ai): open **Settings → Connectors** (or **Customize → Connectors**) → **Add Custom Connector** → paste `https://twiggy-genie-f6t4.onrender.com/mcp` and complete authorization.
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
        "https://twiggy-genie-f6t4.onrender.com/mcp",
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

*(Note: verify the exact `mcp-remote` flag behavior for Streamable HTTP vs SSE and local `http://` endpoints against the installed `mcp-remote` version during integration testing.)*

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
      "url": "https://twiggy-genie-f6t4.onrender.com/mcp",
      "headers": {
        "Authorization": "Bearer ${env:TWIGGY_MCP_TOKEN}"
      }
    }
  }
}
```

Ensure `TWIGGY_MCP_TOKEN` is exported in the environment from which Cursor is launched. For local development, replace `https://twiggy-genie-f6t4.onrender.com/mcp` with `http://localhost:8080/mcp` (subject to server `Origin`/`Host` validation per `SEC-12`).

---

## 5. In-Process Client (For Genie Runtime)

The internal ordering runtime connects directly in-process without opening a network socket while traversing the **identical** HTTP middleware, bearer auth, per-token rate limiter, body cap, JSON-RPC 2.0 dispatch, schema validation, and `untrusted_text` hygiene path as `/mcp`:

```go
func NewInMemoryClient(principal Principal, svc CommerceService, opts ...Option) *InMemoryClient
```

Usage example:

```go
client := mcp.NewInMemoryClient(
    principal,
    commerceService,
    mcp.WithResourceReader(resourceReader),
    mcp.WithLogger(logger),
)

tools, err := client.ListTools(ctx)
res, err := client.CallTool(ctx, "search_restaurants", map[string]any{
    "city":  "Bengaluru",
    "limit": 5,
})
```

### Transport Implementation Note

`internal/mcp` runs on the official Go MCP SDK (`github.com/modelcontextprotocol/go-sdk/mcp v1.9.1`):
- Remote `/mcp` uses `mcp.NewStreamableHTTPHandler` with `Stateless: true`, `JSONResponse: true`, and strict outer HTTP middleware for `Host`/`Origin` validation (`403`), Bearer auth (`401`), per-token SHA-256 rate limiting (`429`), zero token passthrough, body caps (`413`), and structured `slog` logging.
- `NewInMemoryClient` connects `mcp.NewClient` and `*mcp.Server` over `mcp.NewInMemoryTransports()` with identical auth, rate-limiting, validation (`additionalProperties: false` per `AUD-001`), scope, and `untrusted_text` hygiene checks.
- Raw HTTP clients calling `/mcp` directly must send `Content-Type: application/json` and `Accept: application/json, text/event-stream` (handled automatically by `mcp.StreamableClientTransport`, MCP Inspector, Claude Desktop, and Cursor).

## 6. Scripted Demo Client (`cmd/mcpclient-demo`)

`cmd/mcpclient-demo` connects via the official SDK client (`mcp.NewClient` + `mcp.StreamableClientTransport` with `DisableStandaloneSSE: true`).

Run against a self-contained local demo server (no database required):

```bash
go run ./cmd/mcpclient-demo
```

Or run against a live `/mcp` server:

```bash
TWIGGY_MCP_TOKEN="<token>" go run ./cmd/mcpclient-demo -url "http://localhost:8080/mcp"
```

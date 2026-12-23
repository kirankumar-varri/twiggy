# Connecting to Twiggy Genie MCP

Quick-start guide for connecting any Streamable HTTP MCP client to the live Twiggy Genie server.

- **MCP Endpoint:** `https://twiggy-genie-f6t4.onrender.com/mcp`
- **Base URL:** `https://twiggy-genie-f6t4.onrender.com`
- **Transport:** Stateless Streamable HTTP (`POST` only; returns `application/json`). `GET` and `DELETE` return `405 Method Not Allowed` with `Allow: POST`.
- **Auth:** Bearer token (`Authorization: Bearer <token>`) for CLI/IDE/eval clients (`twg_evl_`, `twg_pat_`, `twg_ses_`), plus optional **OAuth 2.1 (WorkOS AuthKit)** exclusively on `/mcp` when `MCP_OAUTH_ISSUER` and `MCP_OAUTH_RESOURCE_URL` are configured. Tokens are stored server-side as SHA-256 hashes only; unauthenticated calls return `401 Unauthorized` with `WWW-Authenticate: Bearer realm="twiggy-mcp"` (plus `resource_metadata="..."` when OAuth is enabled).
- **Host/Origin security:** Strict exact-match allowlist enforced on `/mcp` (no wildcards). When OAuth is enabled, exact `https://chatgpt.com` and `https://claude.ai` origins are allowed on `/mcp` only (not on `/api/me`, `/agent/stream`, or `/graphql` CORS). Disallowed `Origin` or `Host` headers return `403 Forbidden`.
- **OAuth discovery endpoints (when `MCP_OAUTH_ISSUER` is configured):**
  - `GET https://twiggy-genie-f6t4.onrender.com/.well-known/oauth-protected-resource`
  - `GET https://twiggy-genie-f6t4.onrender.com/.well-known/oauth-protected-resource/mcp`
  - Advertises `scopes_supported: ["openid", "profile", "email", "offline_access"]` and `bearer_methods_supported: ["header"]`.

> **Never commit tokens** into config files, scripts, docs, or git history. Always pass them via environment variables or masked secret prompts.

---

## 1. Check Connectivity (DNS + TLS)

```bash
# Confirm DNS resolves
nslookup twiggy-genie-f6t4.onrender.com
# Force IPv4 if your network has IPv6 / DNS64 issues:
curl -4 -fsS -I https://twiggy-genie-f6t4.onrender.com/healthz
```

Expected: `HTTP/1.1 200 OK` (and `GET /healthz` returns `{"status":"ok","db":"ok"}`).

Verified DNS chain (2026-12-22):
- `twiggy-genie-f6t4.onrender.com` → CNAME `gcp-us-west1-1.origin.onrender.com` → `gcp-us-west1-1.origin.onrender.com.cdn.cloudflare.net`
- IPv4 `A`: `216.24.57.16`, `216.24.57.18` (valid Cloudflare TLS termination to Render origin)

---

## 2. Get a Token

### Option A: Eval token (`POST /api/eval/token`, 30-minute TTL)

```bash
curl -fsS -X POST https://twiggy-genie-f6t4.onrender.com/api/eval/token \
  -H "Content-Type: application/json" \
  -d '{
    "diet": "veg",
    "allergens": ["peanut"],
    "city": "Bengaluru",
    "budget_inr": 600,
    "approval_mode": "explicit_app"
  }'
```

Response shape:

```json
{
  "token": "twg_evl_...",
  "user_id": "evl_...",
  "expires_at": "2026-12-22T14:21:58Z"
}
```

- Use `"approval_mode": "explicit_app"` (default) when a user approves orders inside the app.
- Use `"approval_mode": "preview_id_only"` only for automated bare-client testing where the `confirmation_id` from `preview_order` authorizes `place_order` (policy, diet, allergen, budget, closed-restaurant, expiry, and `> ₹2,000` high-value checks still run server-side).
- **Warning:** Enabling `PREVIEW_ID_ONLY` in the mobile app's Settings lets any external MCP client holding your token place orders `<= ₹2,000` using a valid `preview_order` confirmation ID without a second in-app tap — keep `explicit_app` enabled for normal use.
- Export the returned token into your shell:

```bash
export TWIGGY_MCP_TOKEN="<paste-token-here>"
```

### Option B: Long-lived Personal Access Token (PAT)

Sign in to the Twiggy Genie mobile app → **Settings → Connect an AI assistant → Create Personal Access Token**. The secret (`twg_pat_...`) is shown once and can be revoked anytime from the same screen.

### Option C: OAuth 2.1 (WorkOS AuthKit — browser/hosted connectors)

When `MCP_OAUTH_ISSUER` and `MCP_OAUTH_RESOURCE_URL` are configured on the server, OAuth-capable clients (such as ChatGPT and Claude custom connectors) automatically discover `/.well-known/oauth-protected-resource/mcp` from the `401` `WWW-Authenticate` challenge and sign in through the configured AuthKit issuer.

- WorkOS AuthKit JWTs are accepted **only** on `/mcp` (rejected with `401` on `/graphql`, `/api/me`, and `/agent/stream`).
- Profile rules (`diet`, `allergens`, `budget`, `approval_mode`) are always loaded from the Twiggy database — never trusted from JWT claims.
- New real users (including OAuth users who have not yet saved allergens in the app) start with `allergen_profile_completed = false` (`approval_mode = explicit_app`) and can browse menus, but must explicitly save their allergens (including `"No known allergies"` = `[]`) before adding to cart, previewing, or ordering. Eval tokens (`POST /api/eval/token`) are unaffected even when `"allergens"` is omitted.

---

## 3. Required HTTP Headers

Every raw HTTP request to `POST https://twiggy-genie-f6t4.onrender.com/mcp` must include:

```http
POST /mcp HTTP/1.1
Host: twiggy-genie-f6t4.onrender.com
Content-Type: application/json
Accept: application/json, text/event-stream
Authorization: Bearer <TWIGGY_MCP_TOKEN>
```

Do **not** include an arbitrary browser `Origin` header from CLI or server-to-server clients.

---

## 4. Client Setup Guides

| Client | Transport / Auth | Config Location |
| --- | --- | --- |
| **Claude Code** | Streamable HTTP + Bearer | `claude mcp add` / `.mcp.json` |
| **Claude Desktop / claude.ai** | Custom Connector (OAuth) or `mcp-remote` (Bearer) | Settings → Connectors / `claude_desktop_config.json` |
| **ChatGPT** | Custom MCP Connector (OAuth 2.1) | Settings → Apps & Connectors |
| **OpenAI Codex CLI** | Streamable HTTP + Bearer env var | `codex mcp add` / `~/.codex/config.toml` |
| **Cursor** | Streamable HTTP + Bearer | `~/.cursor/mcp.json` or `.cursor/mcp.json` |
| **Gemini CLI** | Streamable HTTP + Bearer | `gemini mcp add` / `~/.gemini/settings.json` |
| **VS Code / GitHub Copilot** | Streamable HTTP + masked input prompt | `.vscode/mcp.json` |
| **Antigravity** | Streamable HTTP + Bearer | `~/.gemini/config/mcp_config.json` |
| **MCP Inspector** | Streamable HTTP + Bearer / OAuth | CLI (`npx @modelcontextprotocol/inspector`) |
| **Raw HTTP / `curl`** | Streamable HTTP + Bearer | Shell |

*(Replace `https://twiggy-genie-f6t4.onrender.com/mcp` with `http://localhost:8080/mcp` for local development.)*

### Claude Code

CLI (export `TWIGGY_MCP_TOKEN` first):

```bash
claude mcp add --transport http twiggy-genie \
  https://twiggy-genie-f6t4.onrender.com/mcp \
  --header "Authorization: Bearer ${TWIGGY_MCP_TOKEN}"
```

Verify registration:

```bash
claude mcp list
```

### Claude Desktop & claude.ai

- **Option A — Remote Custom Connector (OAuth 2.1):**
  Open **Settings → Connectors** (or **Customize → Connectors**) → **Add Custom Connector** → enter `https://twiggy-genie-f6t4.onrender.com/mcp` and complete sign-in. Exact origin `https://claude.ai` is permitted on `/mcp` when OAuth is enabled.
- **Option B — `mcp-remote` Bridge (Bearer token in `claude_desktop_config.json`):**

```json
{
  "mcpServers": {
    "twiggy-genie": {
      "command": "npx",
      "args": [
        "-y",
        "mcp-remote",
        "https://twiggy-genie-f6t4.onrender.com/mcp",
        "--header",
        "Authorization: Bearer ${TWIGGY_MCP_TOKEN}"
      ],
      "env": {
        "TWIGGY_MCP_TOKEN": "<set-locally-do-not-commit>"
      }
    }
  }
}
```

### ChatGPT (Custom MCP Connector via OAuth 2.1)

1. Open ChatGPT **Settings → Apps & Connectors** (or **Connectors**) → **Add custom connector**.
2. Enter the MCP URL: `https://twiggy-genie-f6t4.onrender.com/mcp`.
3. Select **OAuth** authentication. ChatGPT reads `/.well-known/oauth-protected-resource/mcp` (exact origin `https://chatgpt.com` is permitted on `/mcp` when OAuth is enabled), discovers the configured WorkOS AuthKit authorization server (`client_id_metadata_document_supported: true` / `registration_endpoint`), and completes PKCE `S256` sign-in with scopes `openid profile email offline_access`.
4. After connecting, verify all **8 tools** appear. New OAuth users default to `explicit_app` approval mode and `allergen_profile_completed = false`, so complete your allergen profile in the mobile app before adding items to cart, and tap **Approve** in the app before `place_order` succeeds.

### OpenAI Codex CLI

CLI (reads the token from the env var at runtime — never written to config):

```bash
export TWIGGY_MCP_TOKEN="<paste-token-here>"
codex mcp add twiggy-genie \
  --url "https://twiggy-genie-f6t4.onrender.com/mcp" \
  --bearer-token-env-var "TWIGGY_MCP_TOKEN"
```

Or add to `~/.codex/config.toml` (global) or `.codex/config.toml` (project):

```toml
[mcp_servers.twiggy-genie]
url = "https://twiggy-genie-f6t4.onrender.com/mcp"
bearer_token_env_var = "TWIGGY_MCP_TOKEN"
```

### Cursor (`~/.cursor/mcp.json` or `.cursor/mcp.json`)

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

Ensure `TWIGGY_MCP_TOKEN` is exported in the environment that launches Cursor.

### Gemini CLI

CLI (use `--scope user` for global, or omit for project-local `.gemini/settings.json`):

```bash
gemini mcp add --transport http \
  --header "Authorization: Bearer ${TWIGGY_MCP_TOKEN}" \
  --scope user \
  twiggy-genie \
  https://twiggy-genie-f6t4.onrender.com/mcp
```

Or add to `~/.gemini/settings.json` (global) / `.gemini/settings.json` (project):

```json
{
  "mcpServers": {
    "twiggy-genie": {
      "httpUrl": "https://twiggy-genie-f6t4.onrender.com/mcp",
      "headers": {
        "Authorization": "Bearer <set-locally-do-not-commit>"
      },
      "timeout": 60000
    }
  }
}
```

Restart Gemini CLI and run `/mcp` to confirm `twiggy-genie` is connected with 8 tools. *(Setting a `60000` ms timeout prevents false failures on cold starts.)*

### VS Code / GitHub Copilot (`.vscode/mcp.json`)

Uses `"servers"` (not `"mcpServers"`) and a masked password prompt so tokens are never saved in the workspace file:

```json
{
  "inputs": [
    {
      "type": "promptString",
      "id": "twiggy-mcp-token",
      "description": "Twiggy Genie MCP Bearer Token (twg_evl_ or twg_pat_)",
      "password": true
    }
  ],
  "servers": {
    "twiggy-genie": {
      "type": "http",
      "url": "https://twiggy-genie-f6t4.onrender.com/mcp",
      "headers": {
        "Authorization": "Bearer ${input:twiggy-mcp-token}"
      }
    }
  }
}
```

### Antigravity (`~/.gemini/config/mcp_config.json`)

```json
{
  "mcpServers": {
    "twiggy-genie": {
      "url": "https://twiggy-genie-f6t4.onrender.com/mcp",
      "headers": {
        "Authorization": "Bearer ${TWIGGY_MCP_TOKEN}"
      }
    }
  }
}
```

Reload MCP servers under **Additional Options (...) → MCP Servers** after saving. *(For OAuth instead of a static bearer token, omit `"headers"` when OAuth is enabled on the server.)*

### Generic HTTP MCP Client

```json
{
  "mcpServers": {
    "twiggy-genie": {
      "type": "http",
      "url": "https://twiggy-genie-f6t4.onrender.com/mcp",
      "headers": {
        "Authorization": "Bearer <TWIGGY_MCP_TOKEN>"
      }
    }
  }
}
```

### MCP Inspector (UI & CLI)

```bash
# Interactive web UI
npx @modelcontextprotocol/inspector \
  --server-url https://twiggy-genie-f6t4.onrender.com/mcp \
  --transport http \
  --header "Authorization: Bearer ${TWIGGY_MCP_TOKEN}"

# Non-interactive CLI listing
npx @modelcontextprotocol/inspector --cli \
  --server-url https://twiggy-genie-f6t4.onrender.com/mcp \
  --transport http \
  --header "Authorization: Bearer ${TWIGGY_MCP_TOKEN}" \
  --method tools/list
```

### Bare `curl` Smoke Check (`initialize` + `tools/list`)

```bash
curl -fsS -X POST https://twiggy-genie-f6t4.onrender.com/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Authorization: Bearer ${TWIGGY_MCP_TOKEN}" \
  -d '{
    "jsonrpc": "2.0",
    "id": 1,
    "method": "initialize",
    "params": {
      "protocolVersion": "2025-03-26",
      "capabilities": {},
      "clientInfo": { "name": "bare-client", "version": "1.0.0" }
    }
  }'

curl -fsS -X POST https://twiggy-genie-f6t4.onrender.com/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Authorization: Bearer ${TWIGGY_MCP_TOKEN}" \
  -d '{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}'
```

You should see exactly 8 tools: `search_restaurants`, `get_menu`, `add_to_cart`, `view_cart`, `preview_order`, `place_order`, `track_order`, `cancel_order`.

---

## 5. Example Order Flow with Approval

All calls go to `POST https://twiggy-genie-f6t4.onrender.com/mcp` with the headers from Section 3.

1. **Search open restaurants (`limit` must be `1..10`):**
   ```json
   {"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"search_restaurants","arguments":{"city":"Bengaluru","open_only":true,"limit":3}}}
   ```
2. **Fetch menu for a returned restaurant (e.g. `R001`):**
   ```json
   {"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"get_menu","arguments":{"restaurant_id":"R001"}}}
   ```
   Pick a dish from `structuredContent.dishes` where `"safe": true` (using its `"id"`, e.g. `"D0001"`). Unverified allergen dishes are hidden/blocked fail-closed when the user has allergens (`structuredContent.hidden_count` reports how many were hidden).
3. **Add dish to cart:**
   ```json
   {"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"add_to_cart","arguments":{"dish_id":"<SAFE_DISH_ID>","quantity":1}}}
   ```
4. **Confirm authoritative cart & server pricing (in paise):**
   ```json
   {"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"view_cart","arguments":{}}}
   ```
5. **Create a 5-minute preview (`PENDING`):**
   ```json
   {"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"preview_order","arguments":{}}}
   ```
   Save `structuredContent.confirmation_id` and show the exact items, fees, GST, payable total, and ETA basis to the user.
6. **Approval gate:**
   - Under `explicit_app` (default): calling `place_order` before the user taps **Approve** in the mobile app returns `CONFIRMATION_REQUIRED`. Wait for the user's explicit in-app approval.
   - Under `preview_id_only` (automated eval accounts only): proceed with the `confirmation_id` from step 5.
   - If payable total is strictly above `₹2,000` (`> 200000` paise), also pass `"acknowledge_high_value": true` after explicit confirmation.
7. **Place order (idempotent on replay):**
   ```json
   {"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"place_order","arguments":{"confirmation_id":"<CONFIRMATION_ID>"}}}
   ```
   Save `structuredContent.order_id`. Repeating with the same `confirmation_id` returns the original order with `"replayed": true`.
8. **Track or cancel order:**
   ```json
   {"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"track_order","arguments":{"order_id":"<ORDER_ID>"}}}
   {"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"cancel_order","arguments":{"order_id":"<ORDER_ID>"}}}
   ```

---

## 6. Common Errors

| Symptom | Likely Cause | Fix |
| --- | --- | --- |
| **DNS resolution error** (`ENOTFOUND`, `getaddrinfo failed`, `Could not resolve host`) | Client runs in a network/DNS-isolated sandbox, used a placeholder hostname (`<host>`, `<your-service>.onrender.com`), pasted `https://` or `/mcp` into a host-only field, or hit an IPv6/DNS64 quirk. | Verify exact hostname `twiggy-genie-f6t4.onrender.com` with no scheme/path. Test `nslookup twiggy-genie-f6t4.onrender.com 1.1.1.1` and `curl -4 https://twiggy-genie-f6t4.onrender.com/healthz`. Ensure outbound HTTPS/DNS is allowed in your client environment. |
| **`401 Unauthorized`** (`WWW-Authenticate: Bearer realm="twiggy-mcp"`) | Missing `Authorization` header, missing `Bearer ` prefix, expired eval token (30-min TTL), or revoked PAT. | Re-issue a token from `POST /api/eval/token` or create a fresh PAT in the app. Verify header is `Authorization: Bearer <token>`. |
| **`403 Forbidden`** (`forbidden_origin` / `host not allowed`) | Disallowed `Origin` or `Host` header. | Remove browser `Origin` headers from CLI/server clients. For hosted OAuth connectors, confirm `MCP_OAUTH_ISSUER` is enabled (which permits exact `https://chatgpt.com` and `https://claude.ai` on `/mcp`) or add the exact origin to `ALLOWED_ORIGINS`. Never use wildcards or spoof `Host`. |
| **OAuth `invalid_scope` or missing DCR/CIMD** | Authorization server metadata does not match `/.well-known/oauth-protected-resource/mcp`, or CIMD/DCR is disabled (or cached by Cloudflare for up to 300s). | Confirm `/.well-known/oauth-protected-resource/mcp` advertises `openid profile email offline_access` and that the AuthKit issuer exposes `client_id_metadata_document_supported: true` and/or `registration_endpoint`. |
| **`ALLERGEN_UNVERIFIED` on `add_to_cart` / `preview_order` / `place_order`** | Dish allergen data is unknown, or the real/OAuth user has not yet saved an allergen profile (`allergen_profile_completed = false`). | Complete the allergen profile in the mobile app (including `"No known allergies"` if none). For unknown-allergen dishes, pick a verified safe dish instead. |
| **`405 Method Not Allowed`** | Client sent `GET /mcp` or `DELETE /mcp` (for example, legacy SSE transport). | Switch client transport to **Streamable HTTP** (`POST /mcp`). |
| **`406 Not Acceptable`** | Missing `Accept: application/json, text/event-stream` header on raw HTTP call. | Add `Accept: application/json, text/event-stream` and `Content-Type: application/json`. |
| **`429 Too Many Requests`** | Exceeded per-IP eval-token limit (`60/min`) or per-token MCP rate limit. | Back off and retry with jitter; reuse one token per session rather than minting per request. |
| **Slow first response / timeout (~30–60s)** | Render Free tier cold start (if keep-warm ping is paused) or Neon compute wake-up. | Warm with `GET https://twiggy-genie-f6t4.onrender.com/healthz` before starting tests and set client HTTP timeout to at least `60s`. |
| **`CONFIRMATION_REQUIRED` / `CART_CHANGED`** | `place_order` called before user approval, or cart modified after `preview_order`. | Ask the user to approve in the app (or use `preview_id_only` for automated eval tokens) and call `preview_order` again after any cart edit. |

For local development and in-process Go client usage, see [MCP_CLIENT_SETUP.md](MCP_CLIENT_SETUP.md).

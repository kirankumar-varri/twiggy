# Connecting to Twiggy Genie MCP

Quick-start guide for connecting any Streamable HTTP MCP client to the live Twiggy Genie server.

- **MCP Endpoint:** `https://twiggy-genie-f6t4.onrender.com/mcp`
- **Base URL:** `https://twiggy-genie-f6t4.onrender.com`
- **Transport:** Stateless Streamable HTTP (`POST` only; returns `application/json`). `GET` and `DELETE` return `405 Method Not Allowed` with `Allow: POST`.
- **Auth:** Bearer token (`Authorization: Bearer <token>`). Tokens are stored server-side as SHA-256 hashes only; unauthenticated calls return `401 Unauthorized` with `WWW-Authenticate: Bearer realm="twiggy-mcp"`.
- **Host/Origin security:** Strict allowlist enforced on `/mcp`. Disallowed browser `Origin` or `Host` headers return `403 Forbidden`. Do not send spoofed browser origins or wildcards.

> **Never commit tokens** into config files, scripts, docs, or git history. Always pass them via environment variables.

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

## 4. Copy-Paste Client Configs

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

### Claude Desktop (`claude_desktop_config.json` via `mcp-remote`)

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

### MCP Inspector (CLI)

```bash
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
| **`403 Forbidden`** | Disallowed `Origin` or `Host` header (or edge block on malformed/oversized request). | Remove browser `Origin` headers from CLI/server clients. Do not spoof `Host`; always connect to `https://twiggy-genie-f6t4.onrender.com/mcp`. |
| **`405 Method Not Allowed`** | Client sent `GET /mcp` or `DELETE /mcp` (for example, legacy SSE transport). | Switch client transport to **Streamable HTTP** (`POST /mcp`). |
| **`406 Not Acceptable`** | Missing `Accept: application/json, text/event-stream` header on raw HTTP call. | Add `Accept: application/json, text/event-stream` and `Content-Type: application/json`. |
| **`429 Too Many Requests`** | Exceeded per-IP eval-token limit (`60/min`) or per-token MCP rate limit. | Back off and retry with jitter; reuse one token per session rather than minting per request. |
| **Slow first response / timeout (~30–60s)** | Render Free tier cold start (if keep-warm ping is paused) or Neon compute wake-up. | Warm with `GET https://twiggy-genie-f6t4.onrender.com/healthz` before starting tests and set client HTTP timeout to at least `60s`. |
| **`CONFIRMATION_REQUIRED` / `CART_CHANGED`** | `place_order` called before user approval, or cart modified after `preview_order`. | Ask the user to approve in the app (or use `preview_id_only` for automated eval tokens) and call `preview_order` again after any cart edit. |

For local development and in-process Go client usage, see [MCP_CLIENT_SETUP.md](MCP_CLIENT_SETUP.md).

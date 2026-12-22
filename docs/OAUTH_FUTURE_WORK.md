# Remote MCP OAuth 2.1 — Future Work Design

- **Status:** Deferred (optional; not required by current repo contracts or `SEC-03`)
- **Date:** 2026-12-22
- **Target endpoint:** `https://twiggy-genie-f6t4.onrender.com/mcp`

## Why Deferred

`SEC-03` requires bearer authentication (`401` + `WWW-Authenticate`) and SHA-256 hashed opaque tokens (`twg_pat_`, `twg_ses_`, `twg_evl_`). Existing MCP clients (Cursor, Inspector, `mcp-remote` bridge for Claude Desktop, eval harness) already work against `/mcp` today. Interactive OAuth 2.1 Authorization Server support is only needed for browser-based remote custom connectors (such as ChatGPT custom connectors, which show `"Couldn't discover OAuth settings"` without RFC 9728 / RFC 8414 metadata).

## Current Gaps Identified

1. No `/.well-known/oauth-protected-resource`, `/.well-known/oauth-protected-resource/mcp`, or `/.well-known/oauth-authorization-server` routes in `cmd/twiggyd/main.go`.
2. `internal/mcp/server.go` returns a bare `WWW-Authenticate: Bearer realm="twiggy-mcp"` without `resource_metadata="..."`.
3. No `/oauth/authorize`, `/oauth/token`, `/oauth/register`, or `/oauth/revoke` endpoints.
4. Global CSP (`default-src 'none'; frame-ancestors 'none'`) in `internal/httpx/middleware.go` must be overridden narrowly on `/oauth/authorize` to allow inline styles and form submission while retaining `frame-ancestors 'none'`.

## External Specification References (retrieved 2026-12-22)

- OpenAI Apps SDK Auth: `https://developers.openai.com/apps-sdk/build/auth`
- OpenAI Remote MCP / Connectors: `https://developers.openai.com/api/docs/guides/tools-connectors-mcp`
- MCP Authorization Spec (`2025-11-25`): `https://modelcontextprotocol.io/specification/2025-11-25/basic/authorization`

Requirements for OAuth-only remote connectors (never unauthenticated or mixed mode):
- RFC 9728 Protected Resource Metadata + `resource_metadata` in `401 WWW-Authenticate`.
- RFC 8414 Authorization Server Metadata advertising `code_challenge_methods_supported: ["S256"]`.
- Authorization Code + **PKCE `S256`** mandatory.
- RFC 8707 `resource` parameter propagation and audience binding.
- RFC 9207 `iss` parameter (`authorization_response_iss_parameter_supported: true` enables ChatGPT's stable redirect URI `https://chatgpt.com/connector_platform_oauth_redirect`).
- Refresh token rotation for public clients.
- Client ID via pre-registered client, CIMD, or RFC 7591 Dynamic Client Registration (DCR).

## Proposed Minimal Design (Opt-in `OAUTH_ENABLED=false`)

### Library Choice
- Reuse `github.com/modelcontextprotocol/go-sdk/oauthex` (already in `go.mod` `v1.9.1`) plus a small `internal/oauth` stdlib package (`crypto/rand`, `crypto/sha256`, `crypto/subtle`, `html/template`) with opaque tokens only. Zero new dependencies.
- Evaluated alternatives:
  - `github.com/ory/fosite`: heavy overkill for 6 fixed scopes, opaque tokens, and a single MCP resource.
  - `github.com/go-oauth2/oauth2`: lacks RFC 9728, RFC 8414, RFC 7591, RFC 8707, RFC 9207, and refresh-family reuse detection.
  - `golang.org/x/oauth2`: client library only.

### Config Flags (`internal/platform/config.go`)
- `OAUTH_ENABLED` (default `false` — fail-closed).
- `PUBLIC_BASE_URL` (`https://twiggy-genie-f6t4.onrender.com`; HTTPS required in production).
- `OAUTH_ACCESS_TOKEN_TTL_MIN` (default `60`), `OAUTH_REFRESH_TOKEN_TTL_DAYS` (default `30`).
- `OAUTH_ALLOWED_REDIRECT_HOSTS` (default `chatgpt.com,claude.ai`; loopback only when explicitly enabled).
- `OAUTH_MAX_CLIENTS` (default `500`), `OAUTH_DCR_ENABLED` (default `true` when `OAUTH_ENABLED=true`).

### Endpoints
- **`GET /.well-known/oauth-protected-resource`** and **`GET /.well-known/oauth-protected-resource/mcp`** (RFC 9728): advertises canonical `resource` (`<PUBLIC_BASE_URL>/mcp`), `authorization_servers`, `scopes_supported`, and `bearer_methods_supported: ["header"]`.
- **`GET /.well-known/oauth-authorization-server`** (RFC 8414): advertises `issuer`, `/oauth/authorize`, `/oauth/token`, `/oauth/register`, `/oauth/revoke`, `code_challenge_methods_supported: ["S256"]`, `token_endpoint_auth_methods_supported: ["none"]`, `authorization_response_iss_parameter_supported: true`, `client_id_metadata_document_supported: false`.
- **`401 WWW-Authenticate`:** optional `WithResourceMetadataURL(...)` appends `resource_metadata="..."` when `OAUTH_ENABLED=true`; remains bare when disabled.
- **`POST /oauth/register` (RFC 7591 DCR):** public clients only (`token_endpoint_auth_method: "none"`), exact HTTPS redirect URIs strictly in `OAUTH_ALLOWED_REDIRECT_HOSTS` (no wildcards, fragments, or userinfo), `10/min/IP` rate limit, `8 KiB` body cap, `OAUTH_MAX_CLIENTS` cap. Defer CIMD (outbound SSRF fetcher) to a later iteration.
- **`GET/POST /oauth/authorize`:** never auto-approves on `GET`. Validates `response_type=code`, `client_id`, exact `redirect_uri`, `code_challenge` + mandatory `S256`, and `resource`. Renders server-side HTML login + consent page with `HttpOnly; Secure; SameSite=Lax` CSRF cookie, `Origin`/`Referer` check, `X-Frame-Options: DENY`, `frame-ancestors 'none'`, `argon2id` password auth, plain-English scopes explicitly noting ordering still requires Twiggy approval, and explicit **Approve / Deny**. On Approve, stores SHA-256 hash of a 32-byte code with `60 s` TTL and redirects with `code`, `state`, and `iss`.
- **`POST /oauth/token`:**
  - `authorization_code`: atomic single-use consumption in Postgres, exact `redirect_uri` + `resource` match, constant-time `PKCE S256` check. Issues opaque `twg_oat_*` (`1 h` TTL) + `twg_ort_*` (`30 d` TTL), stored strictly as SHA-256 digests.
  - `refresh_token`: `FOR UPDATE` rotation within `family_id`; reuse of a rotated/revoked token revokes the entire `family_id` and records an `audit_log` event.
- **`POST /oauth/revoke` (RFC 7009):** invalidates matching client's token/family; always returns `200 OK` on unknown/already-revoked tokens.

### Schema (`db/migrations/0004_oauth.sql`)
- `oauth_clients` (`id`, `name`, `redirect_uris`, `grant_types`, `token_endpoint_auth_method`, timestamps)
- `oauth_auth_codes` (`code_hash` PK, `client_id`, `user_id`, `redirect_uri`, `resource`, `scopes`, `code_challenge`, `expires_at`, `consumed_at`, `created_at`)
- `oauth_tokens` (`id`, `family_id`, `client_id`, `user_id`, `resource`, `scopes`, `access_token_hash` UNIQUE, `refresh_token_hash` UNIQUE, `access_expires_at`, `refresh_expires_at`, `rotated_at`, `revoked_at`, `created_at`)
- Zero raw codes, access tokens, or refresh tokens persisted or logged.

### Non-Negotiable Invariants
- `POST /api/eval/token` and existing `twg_evl_*`, `twg_ses_*`, `twg_pat_*` auth remain unchanged.
- `twg_oat_*` is accepted **only** on `/mcp` with matching `resource` (rejected on `/graphql`, `/api/me`, `/agent/stream`).
- `/mcp` is never unauthenticated.
- Ordering still requires explicit user approval (`explicit_app` default; no OAuth scope approves orders or changes `approval_mode`).

## Effort Estimate
- Best: **~2 days** · Likely: **~3.5–4 days** · Worst: **~6 days** (`0004_oauth.sql` + endpoints 1–3d; consent UI 0.5–1.5d; tests + live verification + docs 0.5–1.5d).

## Key Risks & Mitigations
- **Open-redirect / DCR spam:** exact HTTPS host allowlist, no wildcards/fragments, IP rate limit, `OAUTH_MAX_CLIENTS` cap.
- **CSRF / clickjacking / CSP redirect quirks:** CSRF cookie + `Origin`/`Referer` check + `X-Frame-Options: DENY` + `frame-ancestors 'none'` + real browser redirect test.
- **Code / refresh replay:** 60 s atomic single-use codes, `PKCE S256` mandatory, refresh rotation with `family_id` revocation on reuse.
- **Confused deputy:** RFC 8707 `resource` bound to code & token; MCP-only audience.
- **Google-only accounts:** users without `password_hash` use PAT / `mcp-remote` until web Google login is added.

## Planned Tests (when resumed)
1. `TestOAuth_Discovery` (both RFC 9728 paths + RFC 8414 + `WWW-Authenticate` toggle)
2. `TestOAuth_DCRValidation` (allowlist, wildcards, schemes, rate limit, client cap)
3. `TestOAuth_PKCEMandatory` (missing, `plain`, wrong verifier, replayed code)
4. `TestOAuth_RedirectURIMatch` (unregistered, modified path/query, exchange mismatch)
5. `TestOAuth_ResourceBinding` (wrong `resource`, `twg_oat_*` rejected on non-MCP endpoints)
6. `TestOAuth_ConsentCSRFAndHeaders` (`GET` never issues code, CSRF check, framing headers, Deny flow)
7. `TestOAuth_ExpiryRotationRevocation` (expiry, rotation, reuse revokes family, RFC 7009, SHA-256 only, zero log leaks)
8. `TestOAuth_CrossUserIsolation` (user & client scoping)
9. `TestOAuth_ExistingAuthRegression` (`/api/eval/token`, `twg_evl_*`, `twg_ses_*`, `twg_pat_*` unchanged)
10. `TestOAuth_ApprovalStillEnforced` (`CONFIRMATION_REQUIRED` under `explicit_app`, `> ₹2,000` high-value ack)

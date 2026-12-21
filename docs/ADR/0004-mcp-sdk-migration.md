# ADR 0004 — Official Go MCP SDK (`go-sdk v1.9.1`) Migration

- **Status:** Accepted
- **Date:** 2026-12-21
- **Scope:** `internal/mcp/**`, `cmd/mcpclient-demo/**`, `docs/MCP_CLIENT_SETUP.md`
- **Dependencies:** `github.com/modelcontextprotocol/go-sdk v1.9.1`

## Context

The initial `internal/mcp` implementation used a minimal custom JSON-RPC 2.0 loop over `net/http` while external Go dependencies were pending. Now that `github.com/modelcontextprotocol/go-sdk v1.9.1` is pinned in `go.mod`, we migrate both the server and in-process client onto the official SDK while keeping the exported `internal/mcp` API (`NewServer`, `NewInMemoryClient`, `CommerceService`, `Authenticator`, `ResourceReader`, `Principal`, `ToolError`, `ErrorCode`, `With*` options) stable for `cmd/twiggyd`.

## Decisions

### 1. Stateless Streamable HTTP Transport (`StreamableHTTPHandler`)

`/mcp` mounts `mcp.NewStreamableHTTPHandler` configured with:

- `Stateless: true` — No `Mcp-Session-Id` state is stored in memory; each request executes in a temporary session, allowing horizontal scaling and clean eval client calls without sticky routing.
- `JSONResponse: true` — Single `application/json` responses on `POST` instead of chunked SSE envelopes (compliant with Streamable HTTP spec §2.1.5 and compatible with `StreamableClientTransport`, MCP Inspector, Cursor, and Claude Desktop).
- `MaxRequestBodyBytes: s.maxBodyBytes` — Enforces body caps during read (`413 Request Entity Too Large`) for both `Content-Length` and chunked/HTTP2 bodies, paired with `http.MaxBytesReader` in the outer middleware.
- `DisableLocalhostProtection: true` — Delegated to our outer `isAllowedHost` middleware (`SEC-12`) so non-loopback hosts explicitly configured via `WithAllowedHosts` are accepted while all disallowed hosts are rejected uniformly with structured `403 Forbidden` JSON errors regardless of listener interface.
- Discard logger passed to SDK internals — Avoids high-volume per-request stateless session lifecycle noise and eliminates any risk of SDK internals logging unredacted request metadata. Structured `slog` telemetry (`tool`/`uri`, `user_id`, `principal_kind`, `outcome`, `error_code`, `latency_ms`) is emitted strictly by our middleware and tool/resource handlers.

### 2. SDK Transport & Protocol Quirks Observed (`v1.9.1`)

- **HTTP methods in stateless mode:** `StreamableHTTPOptions{Stateless: true}` supports `POST` only; `GET` and `DELETE` return `405 Method Not Allowed` with `Allow: POST` (previously `DELETE` returned `204`). Our outer HTTP middleware enforces the same `Allow: POST` contract (plus `OPTIONS` returning `204` for CORS preflights when `Origin` is allowlisted).
- **Mandatory `Accept` header:** `serveStateless` requires `Accept` to include both `application/json` and `text/event-stream`, returning `400 Bad Request` otherwise. `mcp.StreamableClientTransport` sets this automatically; raw `curl` callers must include `Accept: application/json, text/event-stream`.
- **Protocol versions & `ping`:** `go-sdk v1.9.1` negotiates `2026-07-28`, `2025-11-25`, `2025-06-18`, `2025-03-26`, and `2024-11-05`. Under the default `2026-07-28` protocol, `ping` is rejected with JSON-RPC `-32601` (`"ping" is not supported in the new protocol`). `InMemoryClient` pins `ClientSessionOptions.ProtocolVersion` to `DefaultProtocolVersion` (`"2025-03-26"`) so `Initialize()` and `Ping()` remain fully supported while the HTTP server continues accepting all SDK protocol versions.
- **`ToolAnnotations.DestructiveHint` is `*bool`:** Unlike `ReadOnlyHint` and `IdempotentHint` (`bool`), `DestructiveHint` is a pointer in `v1.9.1` and defaults to `true` when omitted, so we explicitly pass `&false` / `&true` matching `contracts/mcp/*.json`.
- **Custom schema registration (`Server.AddTool` vs generic `AddTool`):** Using `(*mcp.Server).AddTool` allows registering our exact `contracts/mcp/*.json` `inputSchema` and `outputSchema` maps verbatim (including nullable union types `["string", "null"]`, `additionalProperties: false`, bounds, and enums) while returning canonical domain `ToolError` payloads (`isError: true`, `structuredContent: {code, message, suggestion, retryable}`).
- **Panic isolation:** Tool and resource handlers recover panics locally and return a sanitized JSON-RPC `-32603` (`internal server error`) while emitting `mcp_panic` telemetry without stack traces or secret values.

### 3. Strict Schema Parity & Unknown-Field Rejection (`AUD-001`, `AUD-004`)

- All 8 `contracts/mcp/*.json` `inputSchema` objects include `"additionalProperties": false`. Tool handlers now enforce `rejectUnknownArgs` across **all 8 tools** (including security-critical mutations `add_to_cart`, `preview_order`, `place_order`, and `cancel_order`), rejecting unexpected properties (e.g., `state: "APPROVED"`, `price_paise: 100`, `user_id`) with `VALIDATION_ERROR`.
- `outputSchema` definitions now mirror all `AUD-004` contract bounds and enums (`untrusted_text.maxLength: 500`, `spice_level` `0..5`, `price_paise >= 0`, cart `items.maxItems: 25`, and `events[].status` enum).

### 4. Security Middleware Wrapping Order

Requests to `/mcp` traverse, in order:
1. Security headers (`X-Content-Type-Options: nosniff`, `Cache-Control: no-store`) and outer panic recovery.
2. Strict `Host` allowlist check (`403 Forbidden`, `SEC-12`).
3. Strict `Origin` allowlist check (`403 Forbidden`, `SEC-12`); `OPTIONS` preflight handled with `204`.
4. Stateless HTTP method enforcement (`POST` only; `405` + `Allow: POST` for others).
5. Bearer token authentication (`401 Unauthorized` + `WWW-Authenticate: Bearer realm="twiggy-mcp"`, `SEC-03`).
6. Per-token rate limiter keyed strictly by SHA-256 hex digest (`429 Too Many Requests` + `Retry-After` + JSON-RPC `-32029`).
7. Zero token passthrough: raw token discarded, `Authorization` header stripped from cloned request, only verified `Principal` attached to context.
8. `Content-Type: application/json` validation (`415`) and `http.MaxBytesReader` body cap (`413`).
9. `sdkmcp.StreamableHTTPHandler` dispatch into the 8 tools, 2 resources, and 2 prompts.

### 5. In-Process Client (`mcp.NewInMemoryTransports()`)

`NewInMemoryClient(principal, svc, opts...)` now connects a real `mcp.NewClient` and `*mcp.Server` via `mcp.NewInMemoryTransports()`.

- An ephemeral token is generated and verified through `Authenticator.Authenticate` before binding the `Principal` to the server session context.
- A `Server.AddReceivingMiddleware` hook enforces the same per-token rate limiter (`-32029`) on in-memory calls without double-charging HTTP requests.
- `Close()` cleanly cancels and closes both sessions; a `runtime.SetFinalizer` fallback reaps unclosed sessions for callers that do not yet invoke `Close()`.
- `RawRPC(ctx, payload)` continues to execute through `Server.ServeHTTP` (with `Accept: application/json, text/event-stream`) so HTTP framing and error-path tests exercise the full stack.

### 6. Client Demo (`cmd/mcpclient-demo`)

Updated to connect using `mcp.NewClient` + `mcp.StreamableClientTransport` with `DisableStandaloneSSE: true` and an `Authorization: Bearer` `http.RoundTripper`, exercising auth/Origin probes (`401`/`403`), `ListTools`, `ListResources`, `ReadResource`, `ListPrompts`, all 8 tools, error traps, and `AUD-001` unknown-field rejections.

## Compatibility Notes for `cmd/twiggyd`

- Zero signature changes required in `cmd/twiggyd`. All exported types, options, and methods on `Server` and `InMemoryClient` remain backward-compatible.
- Optional future cleanup: `cmd/twiggyd/adapters.go` may `defer inMemClient.Close()` after each `/agent/stream` turn finishes (currently safe via finalizer).

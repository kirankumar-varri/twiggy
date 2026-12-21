# ADR 0001: Auth Strategy Evaluation (Spike S1)

- **Status:** Draft — pending review against `docs/SPEC.md`
- **Date:** 2026-12-21
- **Decision Makers:** Agent 0 (Architecture & Integration Coordinator)

## Context
Twiggy Genie requires authentication for:
1. Expo React Native mobile app login (including Google sign-in via browser PKCE flow).
2. Stateless/verified identity in the Go modular-monolith backend (for GraphQL and `/mcp`).
3. Token revocation.
4. Plain `POST /api/eval/token` issuing scoped tokens for the hidden test suite calling `/mcp`.

## Options Evaluated

| Criterion | Option A: Neon Auth (managed Better Auth) | Option B: Node Better Auth Sidecar | Option C: Go-Native Auth (behind `Authenticator` interface) |
| --- | --- | --- | --- |
| **Expo mobile login** | Supported via `@better-auth/expo` + `expo-secure-store` + `expo-web-browser` | Same (`@better-auth/expo`) | Direct `expo-auth-session` / PKCE + `expo-secure-store` to Go endpoints |
| **Google sign-in (PKCE)** | Supported, but Neon docs require replacing default shared keys with production Google credentials before launch | Supported, configured in Node | Standard OAuth 2.0 Authorization Code + PKCE handled directly in Go |
| **JWT / JWKS verification from Go** | Exposes `/.well-known/jwks.json`; signs with **EdDSA (Ed25519)**; verifiable in Go with `golang-jwt/jwt/v5` + `MicahParks/keyfunc/v3` | Same if JWT plugin enabled | Go signs & verifies directly (e.g., Ed25519 JWT/JWKS or opaque hashed DB tokens) |
| **Token lifetime / refresh** | Better Auth JWTs are short-lived (~15 min per Neon docs); client calls `authClient.token()` to refresh | Configurable in Better Auth | Fully controlled in Go (access token TTL + rotating refresh token table) |
| **Revocation** | JWTs remain valid until TTL (~15 min) unless Go also maintains a session/revocation check against DB | Same | Immediate revocation via `jti` / session row lookup in PostgreSQL |
| **`/api/eval/token` support** | Does **not** natively mint custom eval-scoped principals (`Kind`, `Scopes`, `ApprovalMode`) — requires separate Go-issued token path anyway | Extra service + still needs custom eval claims | Single cohesive Go implementation for both user and eval tokens |
| **Operational simplicity** | Managed by Neon (separate `neon_auth` schema), adds external dependency & EdDSA JWKS coupling | **Adds a new Node runtime/service** (violates simplicity rule: no new services) | **Zero new services**; single Go binary + Neon PostgreSQL |

### Citations (retrieved 2026-12-21)
- Neon Auth JWT / JWKS docs: `https://neon.com/docs/guides/neon-auth-jwt` (EdDSA/Ed25519 signing, `/.well-known/jwks.json`, short-lived JWTs ~15 min)
- Neon Auth overview & Google OAuth note: `https://neon.com/docs/guides/neon-auth` (`neon_auth` schema, production Google credentials required before launch)
- Better Auth Expo client plugin: `https://www.better-auth.com/docs/integrations/expo` (`@better-auth/expo`, `expo-secure-store`, `expo-linking`, `expo-web-browser`)
- Better Auth JWT plugin: `https://www.better-auth.com/docs/plugins/jwt`

*(Exact Neon URL paths resolved via search redirects; verify exact live URLs during SPEC v1.0 review.)*

## Recommendation (Default if Unclear)
**Option C: Go-native auth behind an `Authenticator` interface.**
- Keeps architecture to a single Go modular-monolith + Neon PostgreSQL (no Node sidecar).
- Handles `/api/eval/token`, revocation, Google PKCE, and Expo login through one unified boundary.
- Leaves the door open to swap in Neon Auth / JWKS verification later by implementing the same `Authenticator` interface.

## Proposed Go Interface (Draft — confirm exact field types against `SPEC.md`)

```go
package auth

import "context"

// PrincipalKind distinguishes end users from automated evaluation callers.
type PrincipalKind string

const (
	PrincipalUser PrincipalKind = "user"
	PrincipalEval PrincipalKind = "eval"
)

// ApprovalMode controls whether order confirmation is required (never settable by LLM).
type ApprovalMode string

// Principal represents the verified caller injected into request context.
type Principal struct {
	UserID       string
	Kind         PrincipalKind
	Scopes       []string
	ApprovalMode ApprovalMode
}

// Authenticator verifies an opaque or JWT bearer credential and returns a Principal.
type Authenticator interface {
	Authenticate(ctx context.Context, rawToken string) (Principal, error)
}
```

## Security Invariants (Non-negotiable)
- **No LLM-reachable tool or GraphQL mutation may mutate `ApprovalMode` or set approvals to `APPROVED`.**
- Tokens must never be logged; store only cryptographic hashes of opaque session/refresh tokens in PostgreSQL.
- `Principal` is derived exclusively on the server from verified credentials — never from tool args, GraphQL input, or chat text.
- Separate signing key / audience or explicit `Kind: "eval"` scope restriction so eval tokens cannot impersonate user approval flows unless explicitly permitted by `SPEC.md`.

## Open Items
- Confirm exact `ApprovalMode` enum values and `Scopes` strings in `docs/SPEC.md`.
- Confirm `/api/eval/token` request/response contract and authorization gate in `docs/SPEC.md`.

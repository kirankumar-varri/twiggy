# Google Sign-In Setup & Auth Option Evaluation

## Decision Summary

| Option | Verdict | Reason |
| --- | --- | --- |
| **Neon Auth (Managed Better Auth)** | Deferred | Stores auth inside `neon_auth` schema with EdDSA/Ed25519 JWKS (`<NEON_AUTH_URL>/.well-known/jwks.json`) and ~15-min short-lived JWTs. Vercel-managed Neon integrations have historically required separate Auth setup and can lag direct Neon Console features. It does not natively mint Twiggy's scoped `Principal{Kind, Scopes, ApprovalMode}` or replace `POST /api/eval/token` or instant DB session revocation. |
| **Go-native Email/Password + Google ID-Token Verification (`POST /api/auth/google`)** | **Chosen** | Zero new services or runtime dependencies. Keeps `POST /api/eval/token`, `/mcp`, PATs, and existing GraphQL email/password auth untouched. Verifies Google ID tokens locally in Go (`RS256` via Google JWKS `https://www.googleapis.com/oauth2/v3/certs`), checks `iss`, `aud`, `exp`, `iat`, `sub`, and `email_verified`, maps `(provider, subject)` to `users` via `external_identities`, stores **zero raw provider tokens**, and issues normal hashed opaque Twiggy sessions. |

### Official References (checked 2026-12-22)
- Google ID token verification: `https://developers.google.com/identity/gsi/web/guides/verify-google-id-token`
- Google JWKS certificates: `https://www.googleapis.com/oauth2/v3/certs`
- Expo `expo-auth-session` / PKCE & native recommendation: `https://docs.expo.dev/guides/google-authentication/` and `https://docs.expo.dev/versions/latest/sdk/auth-session/`
- Neon Auth overview & JWT/JWKS: `https://neon.com/docs/auth/overview` and `https://neon.com/docs/guides/neon-auth-jwt`
- Neon Vercel integration: `https://neon.com/docs/guides/vercel-managed-integration`

## Backend Contract

- **Endpoint:** `POST /api/auth/google`
- **Request body:** `{"id_token": "<google-id-token>", "city": "Bengaluru"}` (`city` optional)
- **Fail-closed:** Returns HTTP `503` if `GOOGLE_CLIENT_IDS` is empty.
- **Rate limit:** 20 requests/min per client IP (`429 RATE_LIMITED`).
- **Validation:**
  - `alg` must be `RS256` (`none` / `HS256` rejected).
  - Signature verified against Google's JWKS (cached by `Cache-Control: max-age`, refreshed on cache miss).
  - `iss` must be `https://accounts.google.com` or `accounts.google.com`.
  - `aud` must match one entry in `GOOGLE_CLIENT_IDS`.
  - `exp` must be in the future (60s skew), `iat` must not be in the future (60s skew).
  - `email_verified` must be `true`.
- **Account mapping:** Stored in `external_identities(provider, subject, user_id, email, created_at)` (`db/migrations/0003_external_identities.sql`). Never links onto `kind='eval'` accounts. Never stores raw Google ID or access tokens.
- **Response:** Standard Twiggy `SessionPayload` (`token`, `refresh_token`, `expires_at`, `user`), stored in `Expo SecureStore` on mobile.

## Manual Steps Required to Enable Google Sign-In

1. Open **Google Cloud Console** → **APIs & Services** → **Credentials** (configure the OAuth consent screen first if prompted).
2. Create an **OAuth 2.0 Client ID** of type **Android**:
   - **Package name:** `com.twiggy.genie` (from `mobile/app.json`)
   - **SHA-1 certificate fingerprint:** run `keytool -list -v -keystore <your-debug-or-release.keystore> -alias <alias>` and paste the SHA-1 digest.
3. Create an **OAuth 2.0 Client ID** of type **Web application** (used as the server audience / ID-token `aud` for Expo browser PKCE or native Google Sign-In):
   - Add authorized redirect URI matching your Expo redirect scheme (`twiggygenie://` or your EAS proxy URI).
4. Put the client IDs in your **git-ignored** `.env` (never commit them):
   ```dotenv
   GOOGLE_CLIENT_IDS=<web-client-id>.apps.googleusercontent.com,<android-client-id>.apps.googleusercontent.com
   ```
5. Put the public client ID in git-ignored `mobile/.env.local` when testing mobile sign-in:
   ```dotenv
   EXPO_PUBLIC_GOOGLE_CLIENT_ID=<web-client-id>.apps.googleusercontent.com
   ```
6. Note: **Expo Go** cannot complete custom-scheme OAuth redirects; test Google Sign-In with a development build or standalone APK (`com.twiggy.genie`, scheme `twiggygenie`).

## Verification

- Backend unit/security tests: `go test -v ./internal/auth -run TestGoogle`
  - Valid token, forged signature, `alg:none`, `HS256` downgrade, expired token, wrong `aud`, wrong `iss`, unverified email, unknown `kid`, `503` when disabled, `429` rate limit, raw token never echoed/stored, repeat `sub` maps to same `user_id`, refuses linking onto `kind='eval'`.
- Regression check: `go test ./cmd/twiggyd -run TestHiddenEval15TasksBareMCP` passes unchanged.

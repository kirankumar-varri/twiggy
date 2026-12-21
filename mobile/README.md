# Twiggy Genie Mobile (Expo + React Native)

Milestone 1 implementation using Expo Router, strict TypeScript, server-authoritative GraphQL operations aligned with `../graph/schema/schema.graphqls`, and SSE streaming via `expo/fetch` (`docs/ADR/0002-expo-sse-streaming.md`).

Customers can browse restaurants, search/filter, inspect menus, edit their cart, and check out manually without using AI chat.

## Environment Variables

| Variable | Purpose | Default |
| --- | --- | --- |
| `EXPO_PUBLIC_API_URL` | Backend base URL (e.g. `http://localhost:8080`) | Falls back to local mock mode when unset |
| `EXPO_PUBLIC_MCP_URL` | Optional explicit `/mcp` endpoint shown in Settings | `${EXPO_PUBLIC_API_URL}/mcp` |
| `EXPO_PUBLIC_USE_MOCK` | Set `true` or `1` to force local mock GraphQL data | Auto-enabled when `EXPO_PUBLIC_API_URL` is empty |

## Running Tests Without Installing `node_modules`

Pure logic and security invariant tests run directly with Node 26 native TypeScript support:

```powershell
node --test tests/*.test.ts
```

After running `npm install` (with network access):

```powershell
npm run codegen      # Overwrites src/graphql/types.ts from ../graph/schema/schema.graphqls
npm run typecheck    # Runs tsc --noEmit
npm run lint         # Runs eslint
npm run test:unit    # Runs Node unit tests
npm test             # Runs jest-expo tests
```

## Expo Go vs Development Build

- **Expo Go:** Works for Browse, Menu, Cart, Checkout, Order Status, Profile, Settings, `expo-secure-store`, `expo-sqlite`, and `expo-clipboard`. Note that `expo-screen-capture` screenshot blocking may be partial on some iOS/Android Expo Go builds, and `newArchEnabled: true` requires a matching Expo SDK 52 Expo Go client.
- **Development Build (recommended for M2+):** Required for full native `expo-screen-capture` verification, custom URL scheme deep links (`twiggygenie://`) for OAuth/PKCE Google sign-in, and production SSE background-resume validation on physical iOS/Android devices.

## M2 Integration Checklist

1. Install packages (`npm install`), add ESLint config matching installed Expo version, and run `npm run codegen`, `npm run typecheck`, `npm run lint`.
2. Point `EXPO_PUBLIC_API_URL` at the live Go backend (`/graphql`, `/agent/stream`, `/mcp`).
3. Verify live `POST /agent/stream` SSE event shapes (`token`, `tool_call`, `tool_result`, `cart_updated`, `approval_required`, `final`, `error`) and `: ping` keep-alives on iOS and Android.
4. Confirm backend `refreshSession` rotation, 401 behavior, and `WWW-Authenticate` headers with `SecureTokenStore`.
5. Validate `PREVIEW_ID_ONLY` warning UX and `HIGH_VALUE_ACK_REQUIRED` (`> ₹2,000`) end-to-end against server transactions.
6. Test `R041`, `R007`, and `R013` live from PostgreSQL seed data in Discovery, Menu, Cart, and AI Chat.
7. Run screenshot capture check on Settings PAT reveal using a Development Build on physical iOS and Android devices.
8. Add Google PKCE sign-in flow (`expo-auth-session` / `expo-web-browser`) once backend OAuth callback contract is finalized.

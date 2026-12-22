# Twiggy Genie Mobile (Expo + React Native)

Expo Router application in strict TypeScript using server-authoritative GraphQL operations aligned with `../graph/schema/schema.graphqls`, and SSE streaming via `expo/fetch` (`docs/ADR/0002-expo-sse-streaming.md`).

Customers can browse restaurants, search/filter, inspect menus, edit their cart, and check out manually without using AI chat.

## Environment Variables

| Variable | Purpose | Default |
| --- | --- | --- |
| `EXPO_PUBLIC_API_URL` | Backend base URL (e.g. `http://localhost:8080`) | Required; when unset, requests fail cleanly with an "API not configured" error banner (no silent mock fallback) |
| `EXPO_PUBLIC_MCP_URL` | Optional explicit `/mcp` endpoint shown in Settings | `${EXPO_PUBLIC_API_URL}/mcp` when `EXPO_PUBLIC_API_URL` is set |
| `EXPO_PUBLIC_USE_MOCK` | Set strictly to `true` in local dev to opt into local mock GraphQL data | Disabled (`false`); ignored when `__DEV__ === false` |

## Security & Offline Behavior

- **No silent mock fallback:** Production builds (`__DEV__ === false`) never activate `mockServer.ts`. Missing `EXPO_PUBLIC_API_URL` surfaces a clear configuration error instead of fake data on Login, Sign Up, Browse, Menu, Cart, Checkout, Orders, Profile, Settings, and AI Chat.
- **Token storage (`SEC-18`):** Access token, refresh token, and expiry are stored exclusively in `expo-secure-store`. Static tests verify zero `AsyncStorage` usage anywhere in `src/` or `app/`.
- **Proactive refresh & 401 sign-out:** `GraphQLClient` refreshes expiring sessions within 60 seconds of expiry, retries once on `401`/`UNAUTHENTICATED`, and clears session state on failed refresh. `AppContext` revalidates session and cart on `AppState` foreground resume.
- **Non-sensitive SQLite cache (`cache.ts`):** Permits only `restaurants`, `menus`, and `last_orders` namespaces and rejects keys/payloads matching tokens, secrets, passwords, credentials, or addresses. Supports stale-while-revalidate metadata (`getRestaurantsWithMeta`, `getMenuWithMeta`, `getLastOrdersWithMeta`) for offline reads, while write attempts display an explicit offline error banner.
- **Untrusted text (`SEC-06`):** Restaurant descriptions are rendered via `sanitizeUntrustedText` / `toSafePlainText` as inert plain text.
- **High-value & approval safety:** Orders strictly above ₹2,000 require a second explicit acknowledgment step before placement; `approvalLogic.ts` prevents double-tap duplicate submits and blocks expired or changed-cart confirmations.

## Verified Commands

Run from `d:\twiggy`:

```powershell
node --test mobile/tests/*.test.ts   # Runs pure logic, SSE, error map, and SEC-06/SEC-18 unit tests (17/17 pass)
npm --prefix mobile run typecheck    # Runs tsc --noEmit (exit 0)
npm --prefix mobile run lint         # Runs eslint . (ESLint 9 flat config; exit 0 for JS configs)
```

Scripts defined in `mobile/package.json`:

| Script | Command | Status |
| --- | --- | --- |
| `typecheck` | `tsc --noEmit` | Verified (exit 0; `"module": "ESNext"` enabled for `import.meta` in tests) |
| `lint` | `eslint .` | Verified (exit 0; `eslint.config.js` covers JS configs — `.ts`/`.tsx` require installing `@typescript-eslint/parser` or `eslint-config-expo`) |
| `test:unit` | `node --test tests/*.test.ts` | Verified (17/17 pass) |
| `test` | `jest` | Configured for `jest-expo`; exits 1 currently because no `**/__tests__/**` or `*.spec.*` files exist (`tests/*.test.ts` runs via Node test runner) |
| `codegen` | `graphql-codegen --config codegen.ts` | Configured (not run here to preserve hand-aligned `ALL_ERROR_CODES` constant in `src/graphql/types.ts`) |
| `export:android` | `expo export --platform android --output-dir .expo-verify-dist` | Blocked by dependency tree issues noted below |

## Android Export Verification Status

Running `npx expo export --platform android --output-dir .expo-verify-dist` (with `EXPO_NO_TELEMETRY=1`) surfaced two dependency resolution issues in the current `node_modules` tree:

1. **`expo-asset` not hoisted:** `@expo/metro-config` resolves `expo-asset/tools/hashAssetFiles` from `mobile/`, but npm nested it at `mobile/node_modules/expo/node_modules/expo-asset` (`11.0.5`). `"expo-asset": "~11.0.5"` has been added to `mobile/package.json`.
2. **`query-string` missing from `expo-router@4.0.22`:** With `NODE_PATH` temporarily pointing at `mobile/node_modules/expo/node_modules`, Metro starts and fails resolving `query-string` (imported via `require("query-string")` in `expo-router/build/fork/getPathFromState.js`, though not listed in `expo-router`'s `dependencies`).

To complete Android export once online:

```powershell
npm --prefix mobile install expo-asset@~11.0.5 query-string@^7.1.3
$env:EXPO_NO_TELEMETRY = '1'
npm --prefix mobile run export:android
Remove-Item -Recurse -Force mobile\.expo-verify-dist
```

Note: Do not run `expo export` without `EXPO_NO_TELEMETRY=1` in restricted environments where `~/.expo` is not writable.

## Expo Go vs Development Build

- **Expo Go:** Suitable for initial UI checks (Browse, Menu, Cart, Checkout, Order Status, Profile, Settings, `expo-secure-store`, `expo-sqlite`, `expo-clipboard`) once dependencies resolve cleanly. `expo-screen-capture` blocking may be partial inside Expo Go on some OS versions, and `newArchEnabled: true` requires a matching Expo SDK 52 Expo Go client.
- **Development Build (recommended for device QA):** Required for full native `expo-screen-capture` verification on PAT reveal, custom URL scheme deep links (`twiggygenie://`), and live SSE background-resume validation against the Go backend on physical iOS/Android devices.

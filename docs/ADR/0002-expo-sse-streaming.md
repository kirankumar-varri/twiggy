# ADR 0002: Expo Streaming Fetch / SSE Client Method (Spike S5)

- **Status:** Accepted (baseline recommendation; verify exact Expo SDK version in `mobile/package.json` once scaffolded)
- **Date:** 2026-12-21
- **Decision Makers:** Agent 0 (Architecture & Integration Coordinator)

## Context
The Twiggy Genie mobile app (Expo React Native) needs to consume Server-Sent Events (SSE) / streaming responses from the Go backend for AI ordering agent chat turns.

## Decision
Use **`expo/fetch`** (WinterCG-compliant `fetch` with `ReadableStream` support) together with native `TextDecoder` on iOS, Android, and Web.

### Rationale & Evidence
- Official Expo documentation confirms `expo/fetch` supports incremental streaming via `response.body.getReader()` across iOS, Android, and Web (`https://docs.expo.dev/versions/latest/sdk/expo/#fetch-api`).
- On iOS and Android, `expo/fetch` is installed automatically as the global `fetch` (unless overridden via `EXPO_PUBLIC_USE_RN_FETCH=1`).
- Streaming chunks arrive as `Uint8Array`; Hermes provides `TextDecoder` to decode with `{ stream: true }`.
- Eliminates third-party SSE polyfills or XHR workarounds.

### Reference Pattern for Agent 4
```ts
import { fetch } from 'expo/fetch';

const response = await fetch(url, {
  method: 'POST',
  headers: {
    'Content-Type': 'application/json',
    Accept: 'text/event-stream',
    Authorization: `Bearer ${token}`,
  },
  body: JSON.stringify(payload),
});

if (!response.ok || !response.body) {
  throw new Error(`Stream failed: ${response.status}`);
}

const reader = response.body.getReader();
const decoder = new TextDecoder();
let buffer = '';

while (true) {
  const { done, value } = await reader.read();
  if (done) break;
  buffer += decoder.decode(value, { stream: true });
  // Split SSE frames on "\n\n", retain trailing incomplete frame in `buffer`
  // Ignore heartbeat comment lines starting with ":" (e.g., ": ping")
}
```

## Caveats & Mitigations
1. **App backgrounding:** Mobile OSes (especially iOS) suspend JS execution when backgrounded, which drops open SSE streams. Agent 4 should re-sync conversation/order state from GraphQL on `AppState` transition back to `active`.
2. **Proxy keep-alives:** Backend should emit `: ping\n\n` every 15–30s (see `docs/INFRA.md`); client parser must silently skip comment lines starting with `:`.
3. **Chunk boundaries:** Always buffer partial UTF-8/SSE frames across `reader.read()` calls (`decoder.decode(value, { stream: true })`) and never assume one chunk equals one SSE event.
4. **Tokens:** Pass bearer token in `Authorization` header only; never put tokens in query strings or logs.

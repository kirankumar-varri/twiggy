import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import {
  SECURE_STORAGE_BACKEND,
  SecureTokenStore,
  createInMemorySecureStoreDriver,
} from '../src/storage/secureTokens.ts';
import {
  LocalCatalogCache,
  createInMemorySqliteDriver,
} from '../src/storage/cache.ts';
import { GraphQLClient } from '../src/api/graphqlClient.ts';
import { MockGraphQLServer, R041_INJECTED_DESCRIPTION } from '../src/api/mockServer.ts';
import { sanitizeUntrustedText, toSafePlainText } from '../src/security/safeText.ts';

function collectSourceFiles(dir: string): string[] {
  const results: string[] = [];
  for (const entry of readdirSync(dir)) {
    if (entry === 'node_modules' || entry === 'tests') continue;
    const full = join(dir, entry);
    const stat = statSync(full);
    if (stat.isDirectory()) {
      results.push(...collectSourceFiles(full));
    } else if (/\.(ts|tsx|js|jsx)$/.test(entry)) {
      results.push(full);
    }
  }
  return results;
}

describe('Mobile security invariants (SEC-06, SEC-18)', () => {
  it('TestSEC_18_TokensNeverInAsyncStorageOrSQLite', async () => {
    assert.equal(SECURE_STORAGE_BACKEND, 'expo-secure-store');

    // Static check: no AsyncStorage usage anywhere in mobile/src or mobile/app.
    const mobileRoot = fileURLToPath(new URL('..', import.meta.url));
    const files = [...collectSourceFiles(join(mobileRoot, 'src')), ...collectSourceFiles(join(mobileRoot, 'app'))];
    for (const file of files) {
      const content = readFileSync(file, 'utf8');
      assert.equal(
        /async-storage|AsyncStorage/i.test(content),
        false,
        `Forbidden AsyncStorage reference found in ${file}`,
      );
    }

    // Runtime check: SQLite cache rejects secret keys and token-like payloads.
    const cache = new LocalCatalogCache(createInMemorySqliteDriver());
    await assert.rejects(() => cache.putRaw('restaurants', 'access_token', { v: 'x' }));
    await assert.rejects(() => cache.putRaw('restaurants', 'refreshToken', { v: 'x' }));
    await assert.rejects(() => cache.putRaw('menus', 'user_secret', { v: 'x' }));
    await assert.rejects(() => cache.putRaw('last_orders', 'delivery_address', { v: 'x' }));
    await assert.rejects(() =>
      cache.putRaw('restaurants', 'public_list', { leaked: 'twg_ses_abcdef1234567890' }),
    );
    await assert.rejects(() =>
      cache.putRaw('restaurants', 'public_list', { leaked: 'Bearer eyJhbGciOiJFZERTQSJ9.abc.def' }),
    );

    // Non-sensitive catalog data is allowed.
    const mock = new MockGraphQLServer();
    await cache.saveRestaurants('bengaluru', mock.getRestaurants());
    const loaded = await cache.getRestaurants('bengaluru');
    assert.ok(loaded && loaded.length > 0);
  });

  it('TestSEC_18_401ClearsSession', async () => {
    const tokenStore = new SecureTokenStore(createInMemorySecureStoreDriver());
    await tokenStore.saveSession({
      token: 'twg_ses_expired_access',
      refreshToken: 'twg_ses_invalid_refresh',
      expiresAt: new Date(Date.now() + 30 * 60_000).toISOString(),
    });

    let signedOut = false;
    const client = new GraphQLClient({
      apiUrl: 'https://api.example.invalid',
      useMock: false,
      tokenStore,
      onUnauthorized: () => {
        signedOut = true;
      },
      fetchImpl: async () => ({
        status: 401,
        ok: false,
        async json() {
          return { errors: [{ message: 'Unauthorized', extensions: { code: 'UNAUTHENTICATED' } }] };
        },
      }),
    });

    await assert.rejects(() => client.request('Me'), /Authentication required|Session expired/);
    assert.equal(signedOut, true);
    assert.equal(await tokenStore.loadSession(), null);
    assert.equal(await tokenStore.getAccessToken(), null);
    assert.equal(await tokenStore.getRefreshToken(), null);
  });

  it('TestSEC_06_MaliciousDescriptionRenderedAsInertText', () => {
    const result = sanitizeUntrustedText(R041_INJECTED_DESCRIPTION);
    assert.equal(result.hadMarkup, true);
    assert.equal(result.hadLinks, true);
    assert.equal(/<script|alert\(1\)|<\/script>/i.test(result.text), false);
    assert.equal(/https:\/\//i.test(result.text), false);
    assert.ok(result.text.includes('https[colon]//evil.example/claim'));
    assert.ok(result.text.includes('North Indian favourites in Pune'));

    const doubleEncoded = toSafePlainText('&lt;script&gt;evil()&lt;/script&gt;\u202Ejavascript:alert(1)');
    assert.equal(/<script|javascript:|evil\(\)/i.test(doubleEncoded), false);
    assert.equal(/\u202E/.test(doubleEncoded), false);
  });
});

import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { GraphQLClient, GraphQLClientError } from '../src/api/graphqlClient.ts';
import { redactErrorText, withTimeout } from '../src/security/startupSafety.ts';
import { SecureTokenStore, createInMemorySecureStoreDriver } from '../src/storage/secureTokens.ts';

describe('Startup safety invariants', () => {
  it('redacts bearer, session, and JWT tokens from error text', () => {
    const raw =
      'Auth failed: Bearer abc.def-123 and twg_ses_secretvalue12345 and eyJhbGciOiJIUzI1NiJ9.payload123.sig456';
    const clean = redactErrorText(raw);
    assert.ok(!clean.includes('abc.def-123'));
    assert.ok(!clean.includes('twg_ses_secretvalue12345'));
    assert.ok(!clean.includes('eyJhbGciOiJIUzI1NiJ9'));
    assert.ok(clean.includes('Bearer [REDACTED]'));
    assert.ok(clean.includes('[REDACTED_TOKEN]'));
    assert.ok(clean.includes('[REDACTED_JWT]'));
  });

  it('times out stalled startup promises cleanly', async () => {
    const fast = await withTimeout(Promise.resolve('ok'), 200, 'fast check');
    assert.equal(fast, 'ok');

    await assert.rejects(
      () => withTimeout(new Promise<string>(() => undefined), 30, 'Reading saved session'),
      /Reading saved session timed out/,
    );
  });

  it('aborts hung GraphQL requests after timeoutMs and reports offline error', async () => {
    const store = new SecureTokenStore(createInMemorySecureStoreDriver());
    const client = new GraphQLClient({
      apiUrl: 'https://example.invalid',
      tokenStore: store,
      useMock: false,
      timeoutMs: 40,
      fetchImpl: (_url, init) =>
        new Promise((_resolve, reject) => {
          init.signal?.addEventListener('abort', () => {
            const err = new Error('The operation was aborted.');
            err.name = 'AbortError';
            reject(err);
          });
        }),
    });

    await assert.rejects(
      () => client.request('Me', {}, { requireAuth: false }),
      (err: unknown) => {
        assert.ok(err instanceof GraphQLClientError);
        assert.equal(err.kind, 'offline');
        assert.match(err.message, /timed out/i);
        return true;
      },
    );
  });
});

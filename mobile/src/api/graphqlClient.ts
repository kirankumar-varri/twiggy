/**
 * Environment-based GraphQL client with auto-refresh and 401 sign-out handling (SEC-18).
 * Never logs bearer tokens, refresh tokens, or user addresses.
 */

import { OPERATIONS, type OperationName } from '../graphql/operations.ts';
import type { AuthPayload, ErrorCode } from '../graphql/types.ts';
import { SecureTokenStore } from '../storage/secureTokens.ts';
import { MockGraphQLServer } from './mockServer.ts';

export class GraphQLClientError extends Error {
  readonly code: ErrorCode;
  readonly status: number;

  constructor(code: ErrorCode, message: string, status = 200) {
    super(message);
    this.name = 'GraphQLClientError';
    this.code = code;
    this.status = status;
  }
}

export interface GraphQLFetchResponse {
  status: number;
  ok: boolean;
  json(): Promise<{
    data?: unknown;
    errors?: Array<{ message: string; extensions?: { code?: string } }>;
  }>;
}

export type FetchLike = (
  url: string,
  init: {
    method: string;
    headers: Record<string, string>;
    body: string;
  },
) => Promise<GraphQLFetchResponse>;

export interface GraphQLClientOptions {
  apiUrl?: string;
  tokenStore: SecureTokenStore;
  fetchImpl?: FetchLike;
  useMock?: boolean;
  mockServer?: MockGraphQLServer;
  onUnauthorized?: () => void;
  refreshWindowMs?: number;
}

function readEnv(key: string): string {
  const proc = (globalThis as { process?: { env?: Record<string, string | undefined> } }).process;
  return proc?.env?.[key]?.trim() ?? '';
}

export function getApiBaseUrl(): string {
  return readEnv('EXPO_PUBLIC_API_URL') || 'http://localhost:8080';
}

export function getMcpUrl(): string {
  const explicit = readEnv('EXPO_PUBLIC_MCP_URL');
  if (explicit) return explicit;
  return `${getApiBaseUrl().replace(/\/+$/, '')}/mcp`;
}

export function isMockModeEnabled(): boolean {
  const raw = readEnv('EXPO_PUBLIC_USE_MOCK').toLowerCase();
  return raw === '1' || raw === 'true' || !readEnv('EXPO_PUBLIC_API_URL');
}

export class GraphQLClient {
  private readonly endpoint: string;
  private readonly tokenStore: SecureTokenStore;
  private readonly fetchImpl: FetchLike;
  private readonly useMock: boolean;
  private readonly mockServer: MockGraphQLServer;
  private readonly onUnauthorized?: () => void;
  private readonly refreshWindowMs: number;
  private refreshInFlight: Promise<boolean> | null = null;

  constructor(options: GraphQLClientOptions) {
    const base = (options.apiUrl ?? getApiBaseUrl()).replace(/\/+$/, '');
    this.endpoint = base.endsWith('/graphql') ? base : `${base}/graphql`;
    this.tokenStore = options.tokenStore;
    this.fetchImpl = options.fetchImpl ?? ((url, init) => fetch(url, init) as Promise<GraphQLFetchResponse>);
    this.useMock = options.useMock ?? isMockModeEnabled();
    this.mockServer = options.mockServer ?? new MockGraphQLServer();
    this.onUnauthorized = options.onUnauthorized;
    this.refreshWindowMs = options.refreshWindowMs ?? 60_000;
  }

  getEndpoint(): string {
    return this.endpoint;
  }

  isMock(): boolean {
    return this.useMock;
  }

  private async handleUnauthorized(): Promise<void> {
    await this.tokenStore.clearSession();
    this.onUnauthorized?.();
  }

  private async attemptRefresh(): Promise<boolean> {
    if (this.refreshInFlight) return this.refreshInFlight;

    this.refreshInFlight = (async () => {
      try {
        const refreshToken = await this.tokenStore.getRefreshToken();
        if (!refreshToken) return false;

        if (this.useMock) {
          const data = await this.mockServer.execute<{ refreshSession: AuthPayload }>('RefreshSession', {
            refreshToken,
          });
          await this.tokenStore.saveSession({
            token: data.refreshSession.token,
            refreshToken: data.refreshSession.refreshToken,
            expiresAt: data.refreshSession.expiresAt,
          });
          return true;
        }

        const res = await this.fetchImpl(this.endpoint, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({
            query: OPERATIONS.RefreshSession,
            operationName: 'RefreshSession',
            variables: { refreshToken },
          }),
        });
        if (!res.ok) return false;
        const body = await res.json();
        const payload = (body.data as { refreshSession?: AuthPayload } | undefined)?.refreshSession;
        if (!payload?.token || !payload.refreshToken) return false;

        await this.tokenStore.saveSession({
          token: payload.token,
          refreshToken: payload.refreshToken,
          expiresAt: payload.expiresAt,
        });
        return true;
      } catch {
        return false;
      } finally {
        this.refreshInFlight = null;
      }
    })();

    return this.refreshInFlight;
  }

  async request<T>(
    operationName: OperationName,
    variables: Record<string, unknown> = {},
    options: { requireAuth?: boolean } = {},
  ): Promise<T> {
    const requireAuth = options.requireAuth ?? true;

    if (requireAuth && !this.useMock) {
      const session = await this.tokenStore.loadSession();
      if (session) {
        const expiresMs = Date.parse(session.expiresAt);
        if (Number.isFinite(expiresMs) && expiresMs - Date.now() <= this.refreshWindowMs) {
          await this.attemptRefresh();
        }
      }
    }

    if (this.useMock) {
      return this.mockServer.execute<T>(operationName, variables);
    }

    const executeOnce = async (): Promise<{ data?: T; unauthorized: boolean; error?: GraphQLClientError }> => {
      const headers: Record<string, string> = {
        'Content-Type': 'application/json',
      };
      if (requireAuth) {
        const token = await this.tokenStore.getAccessToken();
        if (token) {
          headers.Authorization = `Bearer ${token}`;
        }
      }

      const res = await this.fetchImpl(this.endpoint, {
        method: 'POST',
        headers,
        body: JSON.stringify({
          query: OPERATIONS[operationName],
          operationName,
          variables,
        }),
      });

      if (res.status === 401) {
        return {
          unauthorized: true,
          error: new GraphQLClientError('UNAUTHENTICATED', 'Authentication required.', 401),
        };
      }

      if (!res.ok) {
        const code: ErrorCode = res.status === 429 ? 'RATE_LIMITED' : res.status === 403 ? 'FORBIDDEN' : 'INTERNAL';
        return {
          unauthorized: false,
          error: new GraphQLClientError(code, `Request failed with status ${res.status}.`, res.status),
        };
      }

      const body = await res.json();
      if (body.errors && body.errors.length > 0) {
        const first = body.errors[0]!;
        const code = (first.extensions?.code as ErrorCode | undefined) ?? 'INTERNAL';
        if (code === 'UNAUTHENTICATED') {
          return {
            unauthorized: true,
            error: new GraphQLClientError('UNAUTHENTICATED', first.message, 401),
          };
        }
        return {
          unauthorized: false,
          error: new GraphQLClientError(code, first.message, res.status),
        };
      }

      return { data: body.data as T, unauthorized: false };
    };

    const firstAttempt = await executeOnce();
    if (!firstAttempt.unauthorized) {
      if (firstAttempt.error) throw firstAttempt.error;
      return firstAttempt.data as T;
    }

    if (requireAuth) {
      const refreshed = await this.attemptRefresh();
      if (refreshed) {
        const retry = await executeOnce();
        if (!retry.unauthorized && !retry.error) {
          return retry.data as T;
        }
      }
      await this.handleUnauthorized();
    }

    throw firstAttempt.error ?? new GraphQLClientError('UNAUTHENTICATED', 'Session expired.', 401);
  }
}

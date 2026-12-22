/**
 * Environment-based GraphQL client with auto-refresh and 401 sign-out handling (SEC-18).
 * Never logs bearer tokens, refresh tokens, or user addresses.
 */

import { OPERATIONS, type OperationName } from '../graphql/operations.ts';
import type { AuthPayload, ErrorCode } from '../graphql/types.ts';
import { SecureTokenStore } from '../storage/secureTokens.ts';
import { MockGraphQLServer } from './mockServer.ts';

export type GraphQLClientErrorKind = 'unconfigured' | 'offline' | 'http' | 'graphql';

export class GraphQLClientError extends Error {
  readonly code: ErrorCode;
  readonly status: number;
  readonly kind: GraphQLClientErrorKind;

  constructor(code: ErrorCode, message: string, status = 200, kind?: GraphQLClientErrorKind) {
    super(message);
    this.name = 'GraphQLClientError';
    this.code = code;
    this.status = status;
    this.kind = kind ?? (status === 0 ? 'offline' : 'http');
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
    signal?: AbortSignal;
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
  timeoutMs?: number;
}

function readStaticEnv(name: 'EXPO_PUBLIC_API_URL' | 'EXPO_PUBLIC_MCP_URL' | 'EXPO_PUBLIC_USE_MOCK'): string {
  if (typeof process === 'undefined' || !process.env) return '';
  if (name === 'EXPO_PUBLIC_API_URL') return (process.env.EXPO_PUBLIC_API_URL ?? '').trim();
  if (name === 'EXPO_PUBLIC_MCP_URL') return (process.env.EXPO_PUBLIC_MCP_URL ?? '').trim();
  return (process.env.EXPO_PUBLIC_USE_MOCK ?? '').trim();
}

export function isDevRuntime(): boolean {
  return (globalThis as { __DEV__?: boolean }).__DEV__ !== false;
}

export function getConfiguredApiBaseUrl(): string {
  return readStaticEnv('EXPO_PUBLIC_API_URL');
}

export function isApiConfigured(): boolean {
  return getConfiguredApiBaseUrl().length > 0;
}

export function getApiBaseUrl(): string {
  return getConfiguredApiBaseUrl();
}

export function getMcpUrl(): string {
  const explicit = readStaticEnv('EXPO_PUBLIC_MCP_URL');
  if (explicit) return explicit;
  const base = getApiBaseUrl();
  if (!base) return '';
  return `${base.replace(/\/+$/, '')}/mcp`;
}

/**
 * Mock mode is strictly opt-in for local development and automated tests.
 * Production builds (__DEV__ === false) never enable mock mode via env vars,
 * and missing EXPO_PUBLIC_API_URL never silently falls back to mock data.
 */
export function isMockModeEnabled(): boolean {
  if (!isDevRuntime()) return false;
  return readStaticEnv('EXPO_PUBLIC_USE_MOCK').toLowerCase() === 'true';
}

export class GraphQLClient {
  private readonly endpoint: string;
  private readonly tokenStore: SecureTokenStore;
  private readonly fetchImpl: FetchLike;
  private readonly useMock: boolean;
  private mockServer: MockGraphQLServer | null;
  private readonly onUnauthorized?: () => void;
  private readonly refreshWindowMs: number;
  private readonly timeoutMs: number;
  private refreshInFlight: Promise<boolean> | null = null;

  constructor(options: GraphQLClientOptions) {
    const base = (options.apiUrl ?? getApiBaseUrl()).trim().replace(/\/+$/, '');
    this.endpoint = base ? (base.endsWith('/graphql') ? base : `${base}/graphql`) : '';
    this.tokenStore = options.tokenStore;
    this.fetchImpl = options.fetchImpl ?? ((url, init) => fetch(url, init) as Promise<GraphQLFetchResponse>);
    this.useMock = options.useMock ?? isMockModeEnabled();
    this.mockServer = this.useMock ? (options.mockServer ?? new MockGraphQLServer()) : (options.mockServer ?? null);
    this.onUnauthorized = options.onUnauthorized;
    this.refreshWindowMs = options.refreshWindowMs ?? 60_000;
    this.timeoutMs = options.timeoutMs ?? 25_000;
  }

  private async fetchWithTimeout(
    url: string,
    init: { method: string; headers: Record<string, string>; body: string },
    timeoutMs = this.timeoutMs,
  ): Promise<GraphQLFetchResponse> {
    const controller = typeof AbortController !== 'undefined' ? new AbortController() : null;
    const timer =
      controller && timeoutMs > 0
        ? setTimeout(() => controller.abort(), timeoutMs)
        : null;
    try {
      return await this.fetchImpl(url, controller ? { ...init, signal: controller.signal } : init);
    } finally {
      if (timer) clearTimeout(timer);
    }
  }

  private getMockServer(): MockGraphQLServer {
    if (!this.mockServer) {
      this.mockServer = new MockGraphQLServer();
    }
    return this.mockServer;
  }

  isConfigured(): boolean {
    return this.useMock || this.endpoint.length > 0;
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
          const data = await this.getMockServer().execute<{ refreshSession: AuthPayload }>('RefreshSession', {
            refreshToken,
          });
          await this.tokenStore.saveSession({
            token: data.refreshSession.token,
            refreshToken: data.refreshSession.refreshToken,
            expiresAt: data.refreshSession.expiresAt,
          });
          return true;
        }

        if (!this.endpoint) return false;

        const res = await this.fetchWithTimeout(this.endpoint, {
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

    if (this.useMock) {
      return this.getMockServer().execute<T>(operationName, variables);
    }

    if (!this.endpoint) {
      throw new GraphQLClientError(
        'INTERNAL',
        'API endpoint is not configured. Set EXPO_PUBLIC_API_URL to connect to the backend.',
        0,
        'unconfigured',
      );
    }

    if (requireAuth) {
      const session = await this.tokenStore.loadSession();
      if (session) {
        const expiresMs = Date.parse(session.expiresAt);
        if (Number.isFinite(expiresMs) && expiresMs - Date.now() <= this.refreshWindowMs) {
          await this.attemptRefresh();
        }
      }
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

      let res: GraphQLFetchResponse;
      try {
        res = await this.fetchWithTimeout(this.endpoint, {
          method: 'POST',
          headers,
          body: JSON.stringify({
            query: OPERATIONS[operationName],
            operationName,
            variables,
          }),
        });
      } catch (err) {
        const timedOut = err instanceof Error && err.name === 'AbortError';
        return {
          unauthorized: false,
          error: new GraphQLClientError(
            'INTERNAL',
            timedOut
              ? 'Request timed out. If the server was sleeping, please retry in a moment.'
              : 'Unable to reach the server. Check your internet connection and try again.',
            0,
            'offline',
          ),
        };
      }

      if (res.status === 401) {
        return {
          unauthorized: true,
          error: new GraphQLClientError('UNAUTHENTICATED', 'Authentication required.', 401, 'http'),
        };
      }

      if (!res.ok) {
        const code: ErrorCode = res.status === 429 ? 'RATE_LIMITED' : res.status === 403 ? 'FORBIDDEN' : 'INTERNAL';
        return {
          unauthorized: false,
          error: new GraphQLClientError(code, `Request failed with status ${res.status}.`, res.status, 'http'),
        };
      }

      const body = await res.json();
      if (body.errors && body.errors.length > 0) {
        const first = body.errors[0]!;
        const code = (first.extensions?.code as ErrorCode | undefined) ?? 'INTERNAL';
        if (code === 'UNAUTHENTICATED') {
          return {
            unauthorized: true,
            error: new GraphQLClientError('UNAUTHENTICATED', first.message, 401, 'graphql'),
          };
        }
        return {
          unauthorized: false,
          error: new GraphQLClientError(code, first.message, res.status, 'graphql'),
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

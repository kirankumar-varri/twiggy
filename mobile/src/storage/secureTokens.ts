/**
 * Secure token storage adapter (SEC-18).
 * Uses Expo SecureStore exclusively for auth tokens and session metadata.
 * Never logs token values, refresh tokens, or user addresses.
 */

export const SECURE_STORAGE_BACKEND = 'expo-secure-store' as const;

export const TOKEN_STORAGE_KEYS = {
  accessToken: 'twiggy.auth.access_token',
  refreshToken: 'twiggy.auth.refresh_token',
  expiresAt: 'twiggy.auth.expires_at',
} as const;

export interface SessionTokens {
  token: string;
  refreshToken: string;
  expiresAt: string;
}

export interface SecureStoreDriver {
  readonly backend: 'expo-secure-store' | 'memory-test';
  getItemAsync(key: string): Promise<string | null>;
  setItemAsync(key: string, value: string): Promise<void>;
  deleteItemAsync(key: string): Promise<void>;
}

function assertAllowedBackend(driver: SecureStoreDriver): void {
  if (driver.backend !== 'expo-secure-store' && driver.backend !== 'memory-test') {
    throw new Error('Forbidden token storage backend: only expo-secure-store is permitted.');
  }
}

export function createInMemorySecureStoreDriver(): SecureStoreDriver {
  const store = new Map<string, string>();
  return {
    backend: 'memory-test',
    async getItemAsync(key: string) {
      return store.get(key) ?? null;
    },
    async setItemAsync(key: string, value: string) {
      store.set(key, value);
    },
    async deleteItemAsync(key: string) {
      store.delete(key);
    },
  };
}

let cachedExpoDriver: SecureStoreDriver | null = null;

function getExpoSecureStoreDriver(): SecureStoreDriver {
  if (cachedExpoDriver) return cachedExpoDriver;
  // eslint-disable-next-line @typescript-eslint/no-require-imports
  const SecureStore = require('expo-secure-store') as {
    getItemAsync: (key: string) => Promise<string | null>;
    setItemAsync: (key: string, value: string) => Promise<void>;
    deleteItemAsync: (key: string) => Promise<void>;
  };
  cachedExpoDriver = {
    backend: 'expo-secure-store',
    getItemAsync: (key) => SecureStore.getItemAsync(key),
    setItemAsync: (key, value) => SecureStore.setItemAsync(key, value),
    deleteItemAsync: (key) => SecureStore.deleteItemAsync(key),
  };
  return cachedExpoDriver;
}

export class SecureTokenStore {
  private readonly driver: SecureStoreDriver;

  constructor(driver?: SecureStoreDriver) {
    const resolved = driver ?? getExpoSecureStoreDriver();
    assertAllowedBackend(resolved);
    this.driver = resolved;
  }

  getBackend(): string {
    return this.driver.backend;
  }

  async saveSession(session: SessionTokens): Promise<void> {
    if (!session.token || !session.refreshToken || !session.expiresAt) {
      throw new Error('Invalid session payload.');
    }
    await Promise.all([
      this.driver.setItemAsync(TOKEN_STORAGE_KEYS.accessToken, session.token),
      this.driver.setItemAsync(TOKEN_STORAGE_KEYS.refreshToken, session.refreshToken),
      this.driver.setItemAsync(TOKEN_STORAGE_KEYS.expiresAt, session.expiresAt),
    ]);
  }

  async loadSession(): Promise<SessionTokens | null> {
    const [token, refreshToken, expiresAt] = await Promise.all([
      this.driver.getItemAsync(TOKEN_STORAGE_KEYS.accessToken),
      this.driver.getItemAsync(TOKEN_STORAGE_KEYS.refreshToken),
      this.driver.getItemAsync(TOKEN_STORAGE_KEYS.expiresAt),
    ]);
    if (!token || !refreshToken || !expiresAt) {
      return null;
    }
    return { token, refreshToken, expiresAt };
  }

  async getAccessToken(): Promise<string | null> {
    return this.driver.getItemAsync(TOKEN_STORAGE_KEYS.accessToken);
  }

  async getRefreshToken(): Promise<string | null> {
    return this.driver.getItemAsync(TOKEN_STORAGE_KEYS.refreshToken);
  }

  async clearSession(): Promise<void> {
    await Promise.all([
      this.driver.deleteItemAsync(TOKEN_STORAGE_KEYS.accessToken),
      this.driver.deleteItemAsync(TOKEN_STORAGE_KEYS.refreshToken),
      this.driver.deleteItemAsync(TOKEN_STORAGE_KEYS.expiresAt),
    ]);
  }
}

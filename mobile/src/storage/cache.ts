/**
 * Non-sensitive local cache backed by SQLite (SEC-18).
 * Permits ONLY public catalog data and non-secret order summaries:
 * restaurants, menus, and last orders.
 * Explicitly rejects any key or payload that resembles a token, secret, password, or address.
 */

import type { Menu, Order, Restaurant } from '../graphql/types.ts';

export type AllowedCacheNamespace = 'restaurants' | 'menus' | 'last_orders';

const ALLOWED_NAMESPACES = new Set<string>(['restaurants', 'menus', 'last_orders']);

const FORBIDDEN_KEY_PATTERN =
  /(token|secret|password|auth|bearer|cookie|session|credential|refresh|pat|jwt|api[_-]?key|address|line1|lat|lng)/i;

const FORBIDDEN_VALUE_PATTERN =
  /(twg_ses_|twg_pat_|twg_evl_|Bearer\s+[A-Za-z0-9._-]+|eyJ[A-Za-z0-9_-]{10,}\.)/i;

export interface CacheEntry<T> {
  value: T;
  updatedAtMs: number;
}

export interface SqliteCacheDriver {
  init(): Promise<void>;
  get(namespace: string, cacheKey: string): Promise<string | null>;
  getEntry?(namespace: string, cacheKey: string): Promise<CacheEntry<string> | null>;
  set(namespace: string, cacheKey: string, jsonPayload: string, updatedAtMs: number): Promise<void>;
  remove(namespace: string, cacheKey: string): Promise<void>;
  clearAll(): Promise<void>;
}

export function assertSafeCacheKey(namespace: string, cacheKey: string): void {
  if (!ALLOWED_NAMESPACES.has(namespace)) {
    throw new Error(`Disallowed cache namespace: ${namespace}. Only restaurants, menus, and last_orders are allowed.`);
  }
  if (!cacheKey || cacheKey.trim().length === 0) {
    throw new Error('Cache key must be non-empty.');
  }
  if (FORBIDDEN_KEY_PATTERN.test(cacheKey)) {
    throw new Error(`Refusing to cache sensitive key in SQLite: ${cacheKey}`);
  }
}

export function assertSafeCachePayload(jsonPayload: string): void {
  if (FORBIDDEN_VALUE_PATTERN.test(jsonPayload)) {
    throw new Error('Refusing to store token-like or secret data in SQLite cache.');
  }
}

export function createInMemorySqliteDriver(): SqliteCacheDriver {
  const rows = new Map<string, CacheEntry<string>>();
  const keyOf = (ns: string, k: string) => `${ns}:${k}`;
  return {
    async init() {
      // No-op for in-memory driver.
    },
    async get(namespace, cacheKey) {
      return rows.get(keyOf(namespace, cacheKey))?.value ?? null;
    },
    async getEntry(namespace, cacheKey) {
      return rows.get(keyOf(namespace, cacheKey)) ?? null;
    },
    async set(namespace, cacheKey, jsonPayload, updatedAtMs) {
      rows.set(keyOf(namespace, cacheKey), { value: jsonPayload, updatedAtMs });
    },
    async remove(namespace, cacheKey) {
      rows.delete(keyOf(namespace, cacheKey));
    },
    async clearAll() {
      rows.clear();
    },
  };
}

let cachedExpoSqliteDriver: SqliteCacheDriver | null = null;

function getExpoSqliteDriver(): SqliteCacheDriver {
  if (cachedExpoSqliteDriver) return cachedExpoSqliteDriver;
  try {
    // eslint-disable-next-line @typescript-eslint/no-require-imports
    const rn = require('react-native') as { Platform?: { OS?: string } };
    if (rn?.Platform?.OS === 'web') {
      cachedExpoSqliteDriver = createInMemorySqliteDriver();
      return cachedExpoSqliteDriver;
    }
  } catch {
    // Running outside React Native runtime.
  }
  // eslint-disable-next-line @typescript-eslint/no-require-imports
  const SQLite = require('expo-sqlite') as {
    openDatabaseAsync: (name: string) => Promise<{
      execAsync: (sql: string) => Promise<void>;
      getFirstAsync: <T>(sql: string, params: unknown[]) => Promise<T | null>;
      runAsync: (sql: string, params: unknown[]) => Promise<void>;
    }>;
  };
  let dbPromise: ReturnType<typeof SQLite.openDatabaseAsync> | null = null;
  const getDb = async () => {
    if (!dbPromise) {
      dbPromise = SQLite.openDatabaseAsync('twiggy_public_cache.db');
    }
    return dbPromise;
  };

  cachedExpoSqliteDriver = {
    async init() {
      const db = await getDb();
      await db.execAsync(`
        CREATE TABLE IF NOT EXISTS public_cache (
          namespace TEXT NOT NULL,
          cache_key TEXT NOT NULL,
          payload TEXT NOT NULL,
          updated_at_ms INTEGER NOT NULL,
          PRIMARY KEY (namespace, cache_key)
        );
      `);
    },
    async get(namespace, cacheKey) {
      const db = await getDb();
      const row = await db.getFirstAsync<{ payload: string }>(
        'SELECT payload FROM public_cache WHERE namespace = ? AND cache_key = ?',
        [namespace, cacheKey],
      );
      return row?.payload ?? null;
    },
    async getEntry(namespace, cacheKey) {
      const db = await getDb();
      const row = await db.getFirstAsync<{ payload: string; updated_at_ms: number }>(
        'SELECT payload, updated_at_ms FROM public_cache WHERE namespace = ? AND cache_key = ?',
        [namespace, cacheKey],
      );
      if (!row) return null;
      return { value: row.payload, updatedAtMs: row.updated_at_ms };
    },
    async set(namespace, cacheKey, jsonPayload, updatedAtMs) {
      const db = await getDb();
      await db.runAsync(
        `INSERT INTO public_cache (namespace, cache_key, payload, updated_at_ms)
         VALUES (?, ?, ?, ?)
         ON CONFLICT(namespace, cache_key) DO UPDATE SET payload = excluded.payload, updated_at_ms = excluded.updated_at_ms`,
        [namespace, cacheKey, jsonPayload, updatedAtMs],
      );
    },
    async remove(namespace, cacheKey) {
      const db = await getDb();
      await db.runAsync('DELETE FROM public_cache WHERE namespace = ? AND cache_key = ?', [namespace, cacheKey]);
    },
    async clearAll() {
      const db = await getDb();
      await db.runAsync('DELETE FROM public_cache', []);
    },
  };
  return cachedExpoSqliteDriver;
}

export class LocalCatalogCache {
  private readonly driver: SqliteCacheDriver;
  private initialized = false;

  constructor(driver?: SqliteCacheDriver) {
    this.driver = driver ?? getExpoSqliteDriver();
  }

  private async ensureInit(): Promise<void> {
    if (!this.initialized) {
      await this.driver.init();
      this.initialized = true;
    }
  }

  async putRaw(namespace: AllowedCacheNamespace, cacheKey: string, value: unknown): Promise<void> {
    assertSafeCacheKey(namespace, cacheKey);
    const jsonPayload = JSON.stringify(value);
    assertSafeCachePayload(jsonPayload);
    await this.ensureInit();
    await this.driver.set(namespace, cacheKey, jsonPayload, Date.now());
  }

  async getRaw<T>(namespace: AllowedCacheNamespace, cacheKey: string): Promise<T | null> {
    assertSafeCacheKey(namespace, cacheKey);
    await this.ensureInit();
    const raw = await this.driver.get(namespace, cacheKey);
    if (!raw) return null;
    return JSON.parse(raw) as T;
  }

  async getRawWithMeta<T>(namespace: AllowedCacheNamespace, cacheKey: string): Promise<CacheEntry<T> | null> {
    assertSafeCacheKey(namespace, cacheKey);
    await this.ensureInit();
    if (this.driver.getEntry) {
      const entry = await this.driver.getEntry(namespace, cacheKey);
      if (!entry) return null;
      return { value: JSON.parse(entry.value) as T, updatedAtMs: entry.updatedAtMs };
    }
    const raw = await this.driver.get(namespace, cacheKey);
    if (!raw) return null;
    return { value: JSON.parse(raw) as T, updatedAtMs: 0 };
  }

  async saveRestaurants(scopeKey: string, restaurants: Restaurant[]): Promise<void> {
    await this.putRaw('restaurants', scopeKey, restaurants);
  }

  async getRestaurants(scopeKey: string): Promise<Restaurant[] | null> {
    return this.getRaw<Restaurant[]>('restaurants', scopeKey);
  }

  async getRestaurantsWithMeta(scopeKey: string): Promise<CacheEntry<Restaurant[]> | null> {
    return this.getRawWithMeta<Restaurant[]>('restaurants', scopeKey);
  }

  async saveMenu(restaurantId: string, menu: Menu): Promise<void> {
    await this.putRaw('menus', `menu:${restaurantId}`, menu);
  }

  async getMenu(restaurantId: string): Promise<Menu | null> {
    return this.getRaw<Menu>('menus', `menu:${restaurantId}`);
  }

  async getMenuWithMeta(restaurantId: string): Promise<CacheEntry<Menu> | null> {
    return this.getRawWithMeta<Menu>('menus', `menu:${restaurantId}`);
  }

  async saveLastOrders(orders: Order[]): Promise<void> {
    await this.putRaw('last_orders', 'recent', orders);
  }

  async getLastOrders(): Promise<Order[] | null> {
    return this.getRaw<Order[]>('last_orders', 'recent');
  }

  async getLastOrdersWithMeta(): Promise<CacheEntry<Order[]> | null> {
    return this.getRawWithMeta<Order[]>('last_orders', 'recent');
  }

  async clear(): Promise<void> {
    await this.ensureInit();
    await this.driver.clearAll();
  }
}

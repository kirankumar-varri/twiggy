import React, { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react';
import { AppState } from 'react-native';
import { GraphQLClient, GraphQLClientError, getApiBaseUrl, getMcpUrl } from '../api/graphqlClient.ts';
import { redactErrorText, withTimeout } from '../security/startupSafety.ts';
import type { Cart, User } from '../graphql/types.ts';
import { LocalCatalogCache, createInMemorySqliteDriver } from '../storage/cache.ts';
import { SecureTokenStore, type SessionTokens } from '../storage/secureTokens.ts';

export const STARTUP_STORAGE_TIMEOUT_MS = 5_000;
export const STARTUP_SLOW_HINT_MS = 3_000;

interface AppContextValue {
  client: GraphQLClient;
  tokenStore: SecureTokenStore;
  cache: LocalCatalogCache;
  apiBaseUrl: string;
  mcpUrl: string;
  user: User | null;
  cart: Cart | null;
  isAuthenticated: boolean;
  isBootstrapping: boolean;
  bootstrapSlow: boolean;
  bootstrapError: string | null;
  isMockMode: boolean;
  isApiConfigured: boolean;
  isOffline: boolean;
  retryBootstrap: () => void;
  continueToSignIn: () => void;
  setSession: (session: SessionTokens, user: User) => Promise<void>;
  signOut: () => Promise<void>;
  refreshMe: () => Promise<void>;
  refreshCart: () => Promise<Cart | null>;
  setCartState: (cart: Cart | null) => void;
  setUserState: (user: User | null) => void;
}

const AppContext = createContext<AppContextValue | null>(null);

export function AppProvider({ children }: { children: React.ReactNode }) {
  const tokenStoreRef = useRef<SecureTokenStore | null>(null);
  const cacheRef = useRef<LocalCatalogCache | null>(null);
  const initErrorRef = useRef<string | null>(null);

  const [user, setUser] = useState<User | null>(null);
  const [cart, setCart] = useState<Cart | null>(null);
  const [isBootstrapping, setIsBootstrapping] = useState(true);
  const [bootstrapSlow, setBootstrapSlow] = useState(false);
  const [bootstrapError, setBootstrapError] = useState<string | null>(null);
  const [bootstrapAttempt, setBootstrapAttempt] = useState(0);
  const [isOffline, setIsOffline] = useState(false);
  const appStateRef = useRef<string>(AppState.currentState ?? 'active');

  if (!tokenStoreRef.current) {
    try {
      tokenStoreRef.current = new SecureTokenStore();
    } catch (err) {
      initErrorRef.current = redactErrorText(
        `Secure storage failed to initialize: ${err instanceof Error ? err.message : String(err)}`,
      );
      // Do NOT downgrade tokens to SQLite or insecure storage (SEC-18); fail visibly via bootstrapError.
      tokenStoreRef.current = null;
    }
  }
  if (!cacheRef.current) {
    try {
      cacheRef.current = new LocalCatalogCache();
    } catch {
      // Public catalog cache is non-sensitive; fall back to in-memory cache if SQLite fails.
      cacheRef.current = new LocalCatalogCache(createInMemorySqliteDriver());
    }
  }

  const handleUnauthorized = useCallback(() => {
    setUser(null);
    setCart(null);
  }, []);

  const client = useMemo(
    () =>
      new GraphQLClient({
        tokenStore: tokenStoreRef.current ?? ({
          getBackend: () => 'unavailable',
          saveSession: async () => {
            throw new Error(initErrorRef.current ?? 'Secure storage is unavailable.');
          },
          loadSession: async () => null,
          getAccessToken: async () => null,
          getRefreshToken: async () => null,
          clearSession: async () => undefined,
        } as unknown as SecureTokenStore),
        onUnauthorized: handleUnauthorized,
      }),
    [handleUnauthorized],
  );

  const refreshCart = useCallback(async () => {
    try {
      const data = await client.request<{ cart: Cart }>('Cart');
      setCart(data.cart);
      setIsOffline(false);
      return data.cart;
    } catch (err) {
      if (err instanceof GraphQLClientError && err.kind === 'offline') {
        setIsOffline(true);
      }
      return null;
    }
  }, [client]);

  const refreshMe = useCallback(async () => {
    try {
      const data = await client.request<{ me: User }>('Me');
      setUser(data.me);
      setIsOffline(false);
    } catch (err) {
      if (err instanceof GraphQLClientError && err.kind === 'offline') {
        setIsOffline(true);
      }
      throw err;
    }
  }, [client]);

  const setSession = useCallback(
    async (session: SessionTokens, nextUser: User) => {
      if (!tokenStoreRef.current) {
        throw new Error(initErrorRef.current ?? 'Secure storage is unavailable.');
      }
      await withTimeout(tokenStoreRef.current.saveSession(session), STARTUP_STORAGE_TIMEOUT_MS, 'Saving session');
      setUser(nextUser);
      setIsOffline(false);
      await refreshCart();
    },
    [refreshCart],
  );

  const signOut = useCallback(async () => {
    try {
      if (client.isConfigured()) {
        await client.request('SignOut');
      }
    } catch {
      // Ignore network errors while clearing local session.
    }
    if (tokenStoreRef.current) {
      await withTimeout(tokenStoreRef.current.clearSession(), STARTUP_STORAGE_TIMEOUT_MS, 'Clearing session').catch(
        () => undefined,
      );
    }
    setUser(null);
    setCart(null);
    setIsOffline(false);
  }, [client]);

  const retryBootstrap = useCallback(() => {
    setBootstrapError(null);
    setBootstrapSlow(false);
    setIsBootstrapping(true);
    setBootstrapAttempt((n) => n + 1);
  }, []);

  const continueToSignIn = useCallback(() => {
    setBootstrapError(null);
    setBootstrapSlow(false);
    setUser(null);
    setCart(null);
    setIsBootstrapping(false);
  }, []);

  useEffect(() => {
    let active = true;
    const slowTimer = setTimeout(() => {
      if (active) setBootstrapSlow(true);
    }, STARTUP_SLOW_HINT_MS);

    (async () => {
      try {
        if (initErrorRef.current || !tokenStoreRef.current) {
          if (active) setBootstrapError(initErrorRef.current ?? 'Secure storage failed to initialize.');
          return;
        }
        const stored = await withTimeout(
          tokenStoreRef.current.loadSession(),
          STARTUP_STORAGE_TIMEOUT_MS,
          'Reading saved session',
        );
        if (!stored) {
          return;
        }
        const data = await client.request<{ me: User }>('Me');
        if (!active) return;
        setUser(data.me);
        setIsOffline(false);
        const cartData = await client.request<{ cart: Cart }>('Cart');
        if (active) setCart(cartData.cart);
      } catch (err) {
        const isAuthFailure =
          err instanceof GraphQLClientError && (err.code === 'UNAUTHENTICATED' || err.status === 401);
        if (isAuthFailure) {
          await tokenStoreRef.current?.clearSession().catch(() => undefined);
          if (active) {
            setUser(null);
            setCart(null);
          }
        } else if (err instanceof GraphQLClientError && err.kind === 'offline') {
          if (active) {
            setIsOffline(true);
            setBootstrapError(
              redactErrorText(
                err.message || 'Server did not respond in time. If Render was sleeping, tap Retry in a few seconds.',
              ),
            );
          }
        } else if (active) {
          setBootstrapError(
            redactErrorText(err instanceof Error ? err.message : 'Unexpected error during startup.'),
          );
        }
      } finally {
        clearTimeout(slowTimer);
        if (active) {
          setBootstrapSlow(false);
          setIsBootstrapping(false);
        }
      }
    })();

    return () => {
      active = false;
      clearTimeout(slowTimer);
    };
  }, [client, bootstrapAttempt]);

  useEffect(() => {
    const sub = AppState.addEventListener('change', (nextState) => {
      const prevState = appStateRef.current;
      appStateRef.current = nextState;
      const resumedFromBackground =
        (prevState === 'background' || prevState === 'inactive') && nextState === 'active';
      if (!resumedFromBackground || !user || !client.isConfigured()) return;

      refreshMe()
        .then(() => refreshCart())
        .catch(() => {
          // 401 already clears session via GraphQLClient.onUnauthorized; offline errors keep local state.
        });
    });
    return () => {
      sub.remove();
    };
  }, [user, client, refreshMe, refreshCart]);

  const value = useMemo<AppContextValue>(
    () => ({
      client,
      tokenStore: tokenStoreRef.current!,
      cache: cacheRef.current!,
      apiBaseUrl: getApiBaseUrl(),
      mcpUrl: getMcpUrl(),
      user,
      cart,
      isAuthenticated: Boolean(user),
      isBootstrapping,
      bootstrapSlow,
      bootstrapError,
      isMockMode: client.isMock(),
      isApiConfigured: client.isConfigured(),
      isOffline,
      retryBootstrap,
      continueToSignIn,
      setSession,
      signOut,
      refreshMe,
      refreshCart,
      setCartState: setCart,
      setUserState: setUser,
    }),
    [
      client,
      user,
      cart,
      isBootstrapping,
      bootstrapSlow,
      bootstrapError,
      isOffline,
      retryBootstrap,
      continueToSignIn,
      setSession,
      signOut,
      refreshMe,
      refreshCart,
    ],
  );

  return <AppContext.Provider value={value}>{children}</AppContext.Provider>;
}

export function useApp(): AppContextValue {
  const ctx = useContext(AppContext);
  if (!ctx) {
    throw new Error('useApp must be used inside AppProvider.');
  }
  return ctx;
}

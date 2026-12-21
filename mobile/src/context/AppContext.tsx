import React, { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react';
import { AppState } from 'react-native';
import { GraphQLClient, GraphQLClientError, getApiBaseUrl, getMcpUrl } from '../api/graphqlClient.ts';
import type { Cart, User } from '../graphql/types.ts';
import { LocalCatalogCache } from '../storage/cache.ts';
import { SecureTokenStore, type SessionTokens } from '../storage/secureTokens.ts';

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
  isMockMode: boolean;
  isApiConfigured: boolean;
  isOffline: boolean;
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
  const [user, setUser] = useState<User | null>(null);
  const [cart, setCart] = useState<Cart | null>(null);
  const [isBootstrapping, setIsBootstrapping] = useState(true);
  const [isOffline, setIsOffline] = useState(false);
  const appStateRef = useRef<string>(AppState.currentState ?? 'active');

  if (!tokenStoreRef.current) {
    tokenStoreRef.current = new SecureTokenStore();
  }
  if (!cacheRef.current) {
    cacheRef.current = new LocalCatalogCache();
  }

  const handleUnauthorized = useCallback(() => {
    setUser(null);
    setCart(null);
  }, []);

  const client = useMemo(
    () =>
      new GraphQLClient({
        tokenStore: tokenStoreRef.current!,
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
      await tokenStoreRef.current!.saveSession(session);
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
    await tokenStoreRef.current!.clearSession();
    setUser(null);
    setCart(null);
    setIsOffline(false);
  }, [client]);

  useEffect(() => {
    let active = true;
    (async () => {
      try {
        const stored = await tokenStoreRef.current!.loadSession();
        if (!stored) {
          if (active) setIsBootstrapping(false);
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
          await tokenStoreRef.current!.clearSession();
          if (active) {
            setUser(null);
            setCart(null);
          }
        } else if (err instanceof GraphQLClientError && err.kind === 'offline' && active) {
          setIsOffline(true);
        }
      } finally {
        if (active) setIsBootstrapping(false);
      }
    })();
    return () => {
      active = false;
    };
  }, [client]);

  useEffect(() => {
    const sub = AppState.addEventListener('change', (nextState) => {
      const prevState = appStateRef.current;
      appStateRef.current = nextState;
      const resumedFromBackground =
        (prevState === 'background' || prevState === 'inactive') && nextState === 'active';
      if (!resumedFromBackground || !user || !client.isConfigured()) return;

      // Revalidate session (triggers proactive token refresh or 401 sign-out) and cart state.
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
      isMockMode: client.isMock(),
      isApiConfigured: client.isConfigured(),
      isOffline,
      setSession,
      signOut,
      refreshMe,
      refreshCart,
      setCartState: setCart,
      setUserState: setUser,
    }),
    [client, user, cart, isBootstrapping, isOffline, setSession, signOut, refreshMe, refreshCart],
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

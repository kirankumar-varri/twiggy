import React, { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react';
import { GraphQLClient, getApiBaseUrl, getMcpUrl } from '../api/graphqlClient.ts';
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
      return data.cart;
    } catch {
      return null;
    }
  }, [client]);

  const refreshMe = useCallback(async () => {
    const data = await client.request<{ me: User }>('Me');
    setUser(data.me);
  }, [client]);

  const setSession = useCallback(
    async (session: SessionTokens, nextUser: User) => {
      await tokenStoreRef.current!.saveSession(session);
      setUser(nextUser);
      await refreshCart();
    },
    [refreshCart],
  );

  const signOut = useCallback(async () => {
    try {
      await client.request('SignOut');
    } catch {
      // Ignore network errors while clearing local session.
    }
    await tokenStoreRef.current!.clearSession();
    setUser(null);
    setCart(null);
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
        const cartData = await client.request<{ cart: Cart }>('Cart');
        if (active) setCart(cartData.cart);
      } catch {
        await tokenStoreRef.current!.clearSession();
        if (active) {
          setUser(null);
          setCart(null);
        }
      } finally {
        if (active) setIsBootstrapping(false);
      }
    })();
    return () => {
      active = false;
    };
  }, [client]);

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
      setSession,
      signOut,
      refreshMe,
      refreshCart,
      setCartState: setCart,
      setUserState: setUser,
    }),
    [client, user, cart, isBootstrapping, setSession, signOut, refreshMe, refreshCart],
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

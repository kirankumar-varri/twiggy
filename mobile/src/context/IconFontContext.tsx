import React, { createContext, useContext, useEffect, useMemo, useState } from 'react';
import { Ionicons } from '@expo/vector-icons';
import { useFonts } from 'expo-font';

export interface IconFontStatus {
  loaded: boolean;
  error: boolean;
  timedOut: boolean;
}

const FONT_LOAD_TIMEOUT_MS = 4000;

const IconFontContext = createContext<IconFontStatus>({
  loaded: true,
  error: false,
  timedOut: false,
});

/**
 * Preloads Ionicons.font once at app startup so icons never race uncoordinated
 * component-level Font.loadAsync calls. Includes a hard timeout and error guard
 * so startup never stalls or shows a blank screen if font loading fails.
 */
export function IconFontProvider({ children }: { children: React.ReactNode }) {
  const [fontsLoaded, fontError] = useFonts(Ionicons.font);
  const [timedOut, setTimedOut] = useState(false);

  useEffect(() => {
    if (fontsLoaded || fontError) return;
    const timer = setTimeout(() => {
      setTimedOut(true);
    }, FONT_LOAD_TIMEOUT_MS);
    return () => clearTimeout(timer);
  }, [fontsLoaded, fontError]);

  const value = useMemo<IconFontStatus>(
    () => ({
      loaded: fontsLoaded,
      error: Boolean(fontError),
      timedOut,
    }),
    [fontsLoaded, fontError, timedOut],
  );

  return <IconFontContext.Provider value={value}>{children}</IconFontContext.Provider>;
}

export function useIconFontStatus(): IconFontStatus {
  return useContext(IconFontContext);
}

import React, { useEffect, useMemo } from 'react';
import { ActivityIndicator, Platform, StyleSheet, Text, View } from 'react-native';
import { Stack, useRootNavigationState, useRouter, useSegments } from 'expo-router';
import { StatusBar } from 'expo-status-bar';
import { SafeAreaProvider } from 'react-native-safe-area-context';
import { StartupErrorBoundary, StartupErrorView } from '../src/components/StartupErrorBoundary.tsx';
import { AppProvider, useApp } from '../src/context/AppContext.tsx';
import { IconFontProvider } from '../src/context/IconFontContext.tsx';
import { getThemeColors, useThemeScheme, type ThemeColors } from '../src/theme/colors.ts';
import { RADII, SPACE, TYPOGRAPHY } from '../src/theme/tokens.ts';

export function ErrorBoundary({ error, retry }: { error: Error; retry: () => void }) {
  return (
    <StartupErrorView
      title="Something went wrong"
      message={error.message || error.name || 'Unexpected screen error'}
      onRetry={retry}
    />
  );
}

function RootNavigator() {
  const {
    isAuthenticated,
    isBootstrapping,
    bootstrapSlow,
    bootstrapError,
    retryBootstrap,
    continueToSignIn,
  } = useApp();
  const scheme = useThemeScheme();
  const colors = getThemeColors(scheme);
  const styles = useMemo(() => createStyles(colors), [colors]);
  const segments = useSegments();
  const router = useRouter();
  const rootNavState = useRootNavigationState();
  const navReady = Boolean(rootNavState?.key);

  useEffect(() => {
    if (Platform.OS !== 'web' || typeof document === 'undefined') return;
    const styleId = 'twiggy-web-perf';
    let el = document.getElementById(styleId) as HTMLStyleElement | null;
    if (!el) {
      el = document.createElement('style');
      el.id = styleId;
      document.head.appendChild(el);
    }
    const thumb = scheme === 'dark' ? 'rgba(245, 240, 234, 0.22)' : 'rgba(28, 25, 23, 0.2)';
    el.textContent = `
      html, body, #root {
        -webkit-font-smoothing: antialiased;
        -moz-osx-font-smoothing: grayscale;
        overscroll-behavior-y: none;
        background-color: ${colors.bg};
      }
      * {
        -webkit-tap-highlight-color: transparent;
      }
      ::-webkit-scrollbar { width: 8px; height: 8px; }
      ::-webkit-scrollbar-track { background: transparent; }
      ::-webkit-scrollbar-thumb { background: ${thumb}; border-radius: 999px; }
      @keyframes twiggyShimmerPulse {
        0%, 100% { opacity: 0.58; }
        50% { opacity: 1; }
      }
      @keyframes twiggyShimmerSweep {
        0% { transform: translateX(-110px); }
        100% { transform: translateX(220px); }
      }
      @keyframes twiggyMicPulse {
        0%, 100% { transform: scale(1); opacity: 1; }
        50% { transform: scale(1.09); opacity: 0.82; }
      }
      @media (prefers-reduced-motion: reduce) {
        * { animation-duration: 0.01ms !important; transition-duration: 0.01ms !important; }
      }
    `;
  }, [scheme, colors.bg]);

  useEffect(() => {
    if (!navReady || isBootstrapping || bootstrapError) return;
    const inAuthGroup = segments[0] === '(auth)';
    if (!isAuthenticated && !inAuthGroup) {
      router.replace('/(auth)/login');
    } else if (isAuthenticated && inAuthGroup) {
      router.replace('/(tabs)');
    }
  }, [navReady, isAuthenticated, isBootstrapping, bootstrapError, segments, router]);

  // Always keep <Stack /> mounted so expo-router never throws on early navigation or stalls on a blank screen.
  return (
    <View style={styles.root}>
      <StatusBar style={scheme === 'dark' ? 'light' : 'dark'} />
      <Stack
        screenOptions={{
          headerStyle: { backgroundColor: colors.surface },
          headerTintColor: colors.text,
          headerTitleStyle: { fontWeight: '700', fontSize: 17 },
          headerShadowVisible: false,
          contentStyle: { backgroundColor: colors.bg },
        }}
      >
        <Stack.Screen name="index" options={{ headerShown: false }} />
        <Stack.Screen name="(auth)" options={{ headerShown: false }} />
        <Stack.Screen name="(tabs)" options={{ headerShown: false }} />
        <Stack.Screen name="restaurant/[id]" options={{ title: 'Menu' }} />
        <Stack.Screen name="checkout" options={{ title: 'Checkout' }} />
        <Stack.Screen name="orders/[id]" options={{ title: 'Order Status' }} />
        <Stack.Screen name="profile" options={{ title: 'Profile & Preferences' }} />
      </Stack>

      {isBootstrapping ? (
        <View style={styles.overlay} accessibilityLabel="Loading Twiggy Genie">
          <View style={styles.brandMark}>
            <Text style={styles.brandMarkText}>TG</Text>
          </View>
          <Text style={styles.brand}>Twiggy Genie</Text>
          <ActivityIndicator size="large" color={colors.primaryText} />
          <Text style={styles.statusText}>
            {bootstrapSlow
              ? 'Waking up the server… This can take a moment after idling.'
              : 'Starting up…'}
          </Text>
        </View>
      ) : bootstrapError ? (
        <View style={styles.overlay}>
          <StartupErrorView
            title="Could not finish startup"
            message={bootstrapError}
            onRetry={retryBootstrap}
            onSecondaryAction={continueToSignIn}
            secondaryLabel="Continue to Sign In"
          />
        </View>
      ) : null}
    </View>
  );
}

export default function RootLayout() {
  return (
    <SafeAreaProvider>
      <StartupErrorBoundary>
        <IconFontProvider>
          <AppProvider>
            <RootNavigator />
          </AppProvider>
        </IconFontProvider>
      </StartupErrorBoundary>
    </SafeAreaProvider>
  );
}

function createStyles(colors: ThemeColors) {
  return StyleSheet.create({
    root: {
      flex: 1,
      backgroundColor: colors.bg,
    },
    overlay: {
      ...StyleSheet.absoluteFillObject,
      justifyContent: 'center',
      alignItems: 'center',
      backgroundColor: colors.bg,
      gap: SPACE.md + 2,
      padding: SPACE.xxl,
    },
    brandMark: {
      width: 60,
      height: 60,
      borderRadius: RADII.lg,
      backgroundColor: colors.primary,
      alignItems: 'center',
      justifyContent: 'center',
    },
    brandMarkText: {
      color: colors.textInverse,
      fontSize: 22,
      fontWeight: '800',
      letterSpacing: 0.5,
    },
    brand: {
      ...TYPOGRAPHY.display,
      color: colors.primaryText,
    },
    statusText: {
      ...TYPOGRAPHY.body,
      color: colors.textMuted,
      textAlign: 'center',
      maxWidth: 280,
    },
  });
}

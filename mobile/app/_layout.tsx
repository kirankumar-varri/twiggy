import React, { useEffect, useMemo } from 'react';
import { ActivityIndicator, StyleSheet, Text, View } from 'react-native';
import { Stack, useRootNavigationState, useRouter, useSegments } from 'expo-router';
import { StatusBar } from 'expo-status-bar';
import { StartupErrorBoundary, StartupErrorView } from '../src/components/StartupErrorBoundary.tsx';
import { AppProvider, useApp } from '../src/context/AppContext.tsx';
import { getThemeColors, useThemeScheme, type ThemeColors } from '../src/theme/colors.ts';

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
    <StartupErrorBoundary>
      <AppProvider>
        <RootNavigator />
      </AppProvider>
    </StartupErrorBoundary>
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
      gap: 14,
      padding: 24,
    },
    brand: {
      fontSize: 26,
      fontWeight: '800',
      color: colors.primaryText,
    },
    statusText: {
      fontSize: 14,
      color: colors.textMuted,
      textAlign: 'center',
      maxWidth: 280,
    },
  });
}

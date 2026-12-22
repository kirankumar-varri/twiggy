import React, { useMemo, useState } from 'react';
import {
  ActivityIndicator,
  KeyboardAvoidingView,
  Platform,
  Pressable,
  StyleSheet,
  Text,
  TextInput,
  View,
} from 'react-native';
import { Link, useRouter } from 'expo-router';
import { useApp } from '../../src/context/AppContext.tsx';
import { ErrorBanner } from '../../src/components/ErrorBanner.tsx';
import {
  getApiNotConfiguredPresentation,
  getErrorPresentation,
  getOfflineErrorPresentation,
  type ErrorPresentation,
} from '../../src/errors/errorMap.ts';
import type { AuthPayload } from '../../src/graphql/types.ts';
import { GraphQLClientError } from '../../src/api/graphqlClient.ts';
import { RADIUS, SPACING, useThemeColors, type ThemeColors } from '../../src/theme/colors.ts';

export default function LoginScreen() {
  const { client, setSession, isMockMode, isApiConfigured } = useApp();
  const colors = useThemeColors();
  const styles = useMemo(() => createStyles(colors), [colors]);
  const router = useRouter();
  const [email, setEmail] = useState('demo@twiggy.local');
  const [password, setPassword] = useState('');
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<ErrorPresentation | null>(null);

  const handleSignIn = async () => {
    setError(null);
    if (!email.trim() || !password) {
      setError(getErrorPresentation('VALIDATION_ERROR', 'Enter your email and password.'));
      return;
    }
    setLoading(true);
    try {
      const data = await client.request<{ signIn: AuthPayload }>(
        'SignIn',
        { email: email.trim().toLowerCase(), password },
        { requireAuth: false },
      );
      const auth = data.signIn;
      await setSession(
        { token: auth.token, refreshToken: auth.refreshToken, expiresAt: auth.expiresAt },
        auth.user,
      );
      router.replace('/(tabs)');
    } catch (err) {
      if (err instanceof GraphQLClientError) {
        if (err.kind === 'unconfigured') {
          setError(getApiNotConfiguredPresentation());
        } else if (err.kind === 'offline') {
          setError(getOfflineErrorPresentation('write', err.message));
        } else {
          setError(getErrorPresentation(err.code, err.message));
        }
      } else {
        setError(getErrorPresentation('INTERNAL'));
      }
    } finally {
      setLoading(false);
    }
  };

  return (
    <KeyboardAvoidingView
      style={styles.container}
      behavior={Platform.OS === 'ios' ? 'padding' : undefined}
    >
      <View style={styles.card}>
        <Text style={styles.brand}>Twiggy Genie</Text>
        <Text style={styles.subtitle}>Browse normally or order with your assistant</Text>
        {isMockMode ? (
          <View style={styles.mockPill}>
            <Text style={styles.mockText}>Local mock mode active (EXPO_PUBLIC_USE_MOCK=true)</Text>
          </View>
        ) : !isApiConfigured ? (
          <ErrorBanner error={getApiNotConfiguredPresentation()} />
        ) : null}

        {error ? <ErrorBanner error={error} onDismiss={() => setError(null)} /> : null}

        <Text style={styles.label}>Email</Text>
        <TextInput
          style={styles.input}
          value={email}
          onChangeText={setEmail}
          autoCapitalize="none"
          keyboardType="email-address"
          placeholder="you@example.com"
          placeholderTextColor={colors.textMuted}
        />

        <Text style={styles.label}>Password</Text>
        <TextInput
          style={styles.input}
          value={password}
          onChangeText={setPassword}
          secureTextEntry
          placeholder="Enter password"
          placeholderTextColor={colors.textMuted}
        />

        <Pressable
          style={({ pressed }) => [
            styles.primaryBtn,
            loading && styles.disabled,
            pressed && !loading && styles.pressed,
          ]}
          onPress={handleSignIn}
          disabled={loading}
        >
          {loading ? (
            <ActivityIndicator color={colors.textInverse} />
          ) : (
            <Text style={styles.primaryBtnText}>Sign in</Text>
          )}
        </Pressable>

        <Link href="/(auth)/signup" style={styles.link}>
          New to Twiggy Genie? Create an account
        </Link>
      </View>
    </KeyboardAvoidingView>
  );
}

function createStyles(colors: ThemeColors) {
  return StyleSheet.create({
    container: {
      flex: 1,
      justifyContent: 'center',
      padding: SPACING.xl + 2,
      backgroundColor: colors.bg,
    },
    card: {
      backgroundColor: colors.surface,
      borderRadius: RADIUS.xl,
      padding: 22,
      borderWidth: 1,
      borderColor: colors.border,
      gap: 10,
    },
    brand: {
      fontSize: 28,
      fontWeight: '800',
      color: colors.primaryText,
    },
    subtitle: {
      fontSize: 14,
      color: colors.textMuted,
      marginBottom: 4,
    },
    mockPill: {
      backgroundColor: colors.infoSoft,
      borderWidth: 1,
      borderColor: colors.infoBorder,
      paddingHorizontal: 10,
      paddingVertical: 6,
      borderRadius: RADIUS.sm,
    },
    mockText: {
      fontSize: 12,
      color: colors.infoText,
      fontWeight: '600',
    },
    label: {
      fontSize: 13,
      fontWeight: '600',
      color: colors.text,
      marginTop: 4,
    },
    input: {
      borderWidth: 1,
      borderColor: colors.border,
      borderRadius: RADIUS.md,
      paddingHorizontal: 12,
      paddingVertical: 11,
      fontSize: 15,
      color: colors.text,
      backgroundColor: colors.surfaceMuted,
    },
    primaryBtn: {
      backgroundColor: colors.primary,
      borderRadius: RADIUS.md,
      paddingVertical: 14,
      alignItems: 'center',
      marginTop: 8,
    },
    primaryBtnText: {
      color: colors.textInverse,
      fontSize: 15,
      fontWeight: '700',
    },
    pressed: {
      opacity: 0.85,
    },
    disabled: {
      opacity: 0.6,
    },
    link: {
      color: colors.primaryText,
      textAlign: 'center',
      fontSize: 14,
      fontWeight: '600',
      marginTop: 8,
    },
  });
}

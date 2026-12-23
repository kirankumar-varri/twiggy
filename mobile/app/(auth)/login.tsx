import React, { useMemo, useState } from 'react';
import {
  KeyboardAvoidingView,
  Platform,
  ScrollView,
  StyleSheet,
  Text,
  TextInput,
  View,
} from 'react-native';
import { Link, useRouter } from 'expo-router';
import { useApp } from '../../src/context/AppContext.tsx';
import { AppButton } from '../../src/components/AppButton.tsx';
import { AppIcon } from '../../src/components/AppIcon.tsx';
import { ErrorBanner } from '../../src/components/ErrorBanner.tsx';
import {
  getApiNotConfiguredPresentation,
  getErrorPresentation,
  getOfflineErrorPresentation,
  type ErrorPresentation,
} from '../../src/errors/errorMap.ts';
import type { AuthPayload } from '../../src/graphql/types.ts';
import { GraphQLClientError } from '../../src/api/graphqlClient.ts';
import { useThemeColors, type ThemeColors } from '../../src/theme/colors.ts';
import { RADII, SHADOWS, SPACE, TYPOGRAPHY } from '../../src/theme/tokens.ts';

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
      style={styles.flex}
      behavior={Platform.OS === 'ios' ? 'padding' : undefined}
    >
      <ScrollView contentContainerStyle={styles.container} keyboardShouldPersistTaps="handled">
        <View style={styles.hero}>
          <View style={styles.logoTile}>
            <AppIcon name="restaurant" size={28} color={colors.textInverse} />
          </View>
          <Text style={styles.brand}>Twiggy Genie</Text>
          <Text style={styles.subtitle}>Browse normally or order safely with your assistant</Text>
        </View>

        <View style={styles.card}>
          {isMockMode ? (
            <View style={styles.mockPill}>
              <AppIcon name="information-circle-outline" size={14} color={colors.infoText} />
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
            returnKeyType="done"
            onSubmitEditing={handleSignIn}
          />

          <View style={styles.submitWrap}>
            <AppButton
              label="Sign in"
              size="lg"
              loading={loading}
              onPress={handleSignIn}
              fullWidth
            />
          </View>

          <Link href="/(auth)/signup" style={styles.link}>
            New to Twiggy Genie? Create an account
          </Link>
        </View>
      </ScrollView>
    </KeyboardAvoidingView>
  );
}

function createStyles(colors: ThemeColors) {
  return StyleSheet.create({
    flex: { flex: 1, backgroundColor: colors.bg },
    container: {
      flexGrow: 1,
      justifyContent: 'center',
      padding: SPACE.xl,
      gap: SPACE.xl,
    },
    hero: {
      alignItems: 'center',
      gap: SPACE.xs + 2,
    },
    logoTile: {
      width: 60,
      height: 60,
      borderRadius: RADII.lg,
      backgroundColor: colors.primary,
      alignItems: 'center',
      justifyContent: 'center',
      marginBottom: SPACE.xs,
      ...SHADOWS.card,
    },
    brand: {
      ...TYPOGRAPHY.display,
      color: colors.primaryText,
    },
    subtitle: {
      ...TYPOGRAPHY.body,
      color: colors.textMuted,
      textAlign: 'center',
    },
    card: {
      backgroundColor: colors.surface,
      borderRadius: RADII.xl,
      padding: SPACE.xl,
      borderWidth: 1,
      borderColor: colors.border,
      gap: SPACE.sm + 2,
      ...SHADOWS.card,
    },
    mockPill: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: 6,
      backgroundColor: colors.infoSoft,
      borderWidth: 1,
      borderColor: colors.infoBorder,
      paddingHorizontal: 10,
      paddingVertical: 7,
      borderRadius: RADII.sm,
    },
    mockText: {
      flex: 1,
      fontSize: 12,
      color: colors.infoText,
      fontWeight: '600',
    },
    label: {
      ...TYPOGRAPHY.label,
      color: colors.text,
      marginTop: 2,
    },
    input: {
      borderWidth: 1,
      borderColor: colors.borderStrong,
      borderRadius: RADII.md,
      paddingHorizontal: SPACE.md,
      paddingVertical: 11,
      fontSize: 15,
      color: colors.text,
      backgroundColor: colors.surfaceMuted,
    },
    submitWrap: {
      marginTop: SPACE.sm,
    },
    link: {
      color: colors.primaryText,
      textAlign: 'center',
      fontSize: 14,
      fontWeight: '700',
      marginTop: SPACE.xs,
    },
  });
}

import React, { useMemo, useState } from 'react';
import {
  KeyboardAvoidingView,
  Platform,
  Pressable,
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

const CITIES = ['Bengaluru', 'Mumbai', 'Delhi', 'Hyderabad', 'Pune', 'Chennai'];

export default function SignUpScreen() {
  const { client, setSession, isApiConfigured, isMockMode } = useApp();
  const colors = useThemeColors();
  const styles = useMemo(() => createStyles(colors), [colors]);
  const router = useRouter();
  const [name, setName] = useState('');
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [city, setCity] = useState('Bengaluru');
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<ErrorPresentation | null>(null);

  const handleSignUp = async () => {
    setError(null);
    if (!name.trim() || !email.trim() || password.length < 8) {
      setError(
        getErrorPresentation(
          'VALIDATION_ERROR',
          'Provide your name, a valid email, and a password of at least 8 characters.',
        ),
      );
      return;
    }
    setLoading(true);
    try {
      const data = await client.request<{ signUp: AuthPayload }>(
        'SignUp',
        { name: name.trim(), email: email.trim().toLowerCase(), password, city },
        { requireAuth: false },
      );
      const auth = data.signUp;
      await setSession(
        { token: auth.token, refreshToken: auth.refreshToken, expiresAt: auth.expiresAt },
        auth.user,
      );
      router.replace('/profile');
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
    <KeyboardAvoidingView style={styles.flex} behavior={Platform.OS === 'ios' ? 'padding' : undefined}>
      <ScrollView contentContainerStyle={styles.container} keyboardShouldPersistTaps="handled">
        <View style={styles.card}>
          <View style={styles.headerRow}>
            <View style={styles.iconCircle}>
              <AppIcon name="shield-checkmark-outline" size={20} color={colors.primaryText} />
            </View>
            <View style={styles.flexText}>
              <Text style={styles.title}>Create Account</Text>
              <Text style={styles.subtitle}>Tokens are stored securely in device SecureStore only.</Text>
            </View>
          </View>

          {!isApiConfigured && !isMockMode ? (
            <ErrorBanner error={getApiNotConfiguredPresentation()} />
          ) : null}

          {error ? <ErrorBanner error={error} onDismiss={() => setError(null)} /> : null}

          <Text style={styles.label}>Full name</Text>
          <TextInput
            style={styles.input}
            value={name}
            onChangeText={setName}
            placeholder="Your name"
            placeholderTextColor={colors.textMuted}
          />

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

          <Text style={styles.label}>Password (min 8 chars)</Text>
          <TextInput
            style={styles.input}
            value={password}
            onChangeText={setPassword}
            secureTextEntry
            placeholder="Create password"
            placeholderTextColor={colors.textMuted}
          />

          <Text style={styles.label}>City</Text>
          <View style={styles.chips}>
            {CITIES.map((item) => {
              const active = city === item;
              return (
                <Pressable
                  key={item}
                  onPress={() => setCity(item)}
                  style={({ pressed }) => [
                    styles.chip,
                    active && styles.chipActive,
                    pressed && styles.pressed,
                  ]}
                >
                  <Text style={[styles.chipText, active && styles.chipTextActive]}>{item}</Text>
                </Pressable>
              );
            })}
          </View>

          <View style={styles.submitWrap}>
            <AppButton
              label="Create account"
              size="lg"
              loading={loading}
              onPress={handleSignUp}
              fullWidth
            />
          </View>

          <Link href="/(auth)/login" style={styles.link}>
            Already have an account? Sign in
          </Link>
        </View>
      </ScrollView>
    </KeyboardAvoidingView>
  );
}

function createStyles(colors: ThemeColors) {
  return StyleSheet.create({
    flex: { flex: 1, backgroundColor: colors.bg },
    flexText: { flex: 1 },
    container: { flexGrow: 1, justifyContent: 'center', padding: SPACE.xl },
    card: {
      backgroundColor: colors.surface,
      borderRadius: RADII.xl,
      padding: SPACE.xl,
      borderWidth: 1,
      borderColor: colors.border,
      gap: SPACE.sm + 2,
      ...SHADOWS.card,
    },
    headerRow: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: SPACE.md,
      marginBottom: 4,
    },
    iconCircle: {
      width: 44,
      height: 44,
      borderRadius: 22,
      backgroundColor: colors.primarySoft,
      borderWidth: 1,
      borderColor: colors.primaryBorder,
      alignItems: 'center',
      justifyContent: 'center',
    },
    title: { ...TYPOGRAPHY.title, color: colors.text },
    subtitle: { fontSize: 12.5, color: colors.textMuted },
    label: { ...TYPOGRAPHY.label, color: colors.text, marginTop: 2 },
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
    chips: { flexDirection: 'row', flexWrap: 'wrap', gap: SPACE.sm, marginTop: 2 },
    chip: {
      paddingHorizontal: 12,
      paddingVertical: 7,
      borderRadius: RADII.pill,
      borderWidth: 1,
      borderColor: colors.border,
      backgroundColor: colors.surfaceMuted,
    },
    chipActive: { backgroundColor: colors.primary, borderColor: colors.primary },
    chipText: { fontSize: 13, color: colors.text, fontWeight: '500' },
    chipTextActive: { color: colors.textInverse, fontWeight: '700' },
    submitWrap: { marginTop: SPACE.sm },
    pressed: { opacity: 0.85 },
    link: {
      color: colors.primaryText,
      textAlign: 'center',
      fontSize: 14,
      fontWeight: '700',
      marginTop: SPACE.xs,
    },
  });
}

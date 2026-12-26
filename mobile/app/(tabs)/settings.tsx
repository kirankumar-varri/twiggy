import React, { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Alert,
  Modal,
  Platform,
  Pressable,
  ScrollView,
  StyleSheet,
  Switch,
  Text,
  TextInput,
  View,
} from 'react-native';
import { useRouter } from 'expo-router';
import { useApp } from '../../src/context/AppContext.tsx';
import { AppButton } from '../../src/components/AppButton.tsx';
import { AppIcon } from '../../src/components/AppIcon.tsx';
import { ErrorBanner } from '../../src/components/ErrorBanner.tsx';
import { ScreenshotSafeView } from '../../src/components/ScreenshotSafeView.tsx';
import {
  getApiNotConfiguredPresentation,
  getErrorPresentation,
  getOfflineErrorPresentation,
  type ErrorPresentation,
} from '../../src/errors/errorMap.ts';
import type { ApprovalMode, CreatedToken, PersonalAccessToken, User } from '../../src/graphql/types.ts';
import { GraphQLClientError } from '../../src/api/graphqlClient.ts';
import { useThemeColors, type ThemeColors } from '../../src/theme/colors.ts';
import { RADII, SHADOWS, SPACE, TYPOGRAPHY } from '../../src/theme/tokens.ts';

export default function SettingsScreen() {
  const { client, user, mcpUrl, setUserState, signOut } = useApp();
  const colors = useThemeColors();
  const styles = useMemo(() => createStyles(colors), [colors]);
  const router = useRouter();
  const [tokens, setTokens] = useState<PersonalAccessToken[]>([]);
  const [tokenName, setTokenName] = useState('');
  const [revealedSecret, setRevealedSecret] = useState<string | null>(null);
  const [copiedNotice, setCopiedNotice] = useState<string | null>(null);
  const [confirmPreviewMode, setConfirmPreviewMode] = useState(false);
  const [error, setError] = useState<ErrorPresentation | null>(null);

  const loadTokens = useCallback(async () => {
    try {
      const data = await client.request<{ personalAccessTokens: PersonalAccessToken[] }>(
        'PersonalAccessTokens',
      );
      setTokens(data.personalAccessTokens);
    } catch (err) {
      if (err instanceof GraphQLClientError) {
        setError(getErrorPresentation(err.code, err.message));
      }
    }
  }, [client]);

  useEffect(() => {
    loadTokens();
  }, [loadTokens]);

  const copyToClipboard = async (value: string, label: string) => {
    try {
      if (Platform.OS === 'web') {
        if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
          await navigator.clipboard.writeText(value);
          setCopiedNotice(`${label} copied`);
          setTimeout(() => setCopiedNotice(null), 2500);
          return;
        }
        throw new Error('clipboard unavailable');
      }
      // eslint-disable-next-line @typescript-eslint/no-require-imports
      const Clipboard = require('expo-clipboard') as { setStringAsync: (text: string) => Promise<boolean> };
      await Clipboard.setStringAsync(value);
      setCopiedNotice(`${label} copied`);
      setTimeout(() => setCopiedNotice(null), 2500);
    } catch {
      Alert.alert('Copy unavailable', 'Clipboard is unavailable in this browser or runtime.');
    }
  };

  const handleCreateToken = async () => {
    setError(null);
    const name = tokenName.trim() || 'AI Assistant';
    try {
      const data = await client.request<{ createPersonalAccessToken: CreatedToken }>(
        'CreatePersonalAccessToken',
        {
          name,
          scopes: ['catalog:read', 'cart:write', 'order:preview', 'order:read'],
        },
      );
      setTokenName('');
      setRevealedSecret(data.createPersonalAccessToken.secret);
      await loadTokens();
    } catch (err) {
      if (err instanceof GraphQLClientError) {
        if (err.kind === 'unconfigured') {
          setError(getApiNotConfiguredPresentation());
        } else if (err.kind === 'offline') {
          setError(getOfflineErrorPresentation('write', 'You are offline. Creating a token requires a live connection.'));
        } else {
          setError(getErrorPresentation(err.code, err.message));
        }
      } else {
        setError(getErrorPresentation('INTERNAL'));
      }
    }
  };

  const handleRevoke = async (id: string) => {
    setError(null);
    try {
      await client.request('RevokePersonalAccessToken', { id });
      await loadTokens();
    } catch (err) {
      if (err instanceof GraphQLClientError) {
        if (err.kind === 'unconfigured') {
          setError(getApiNotConfiguredPresentation());
        } else if (err.kind === 'offline') {
          setError(getOfflineErrorPresentation('write', 'You are offline. Revoking a token requires a live connection.'));
        } else {
          setError(getErrorPresentation(err.code, err.message));
        }
      }
    }
  };

  const updateApprovalMode = async (mode: ApprovalMode) => {
    setError(null);
    try {
      const data = await client.request<{ setApprovalMode: User }>('SetApprovalMode', { mode });
      setUserState(data.setApprovalMode);
      setConfirmPreviewMode(false);
    } catch (err) {
      if (err instanceof GraphQLClientError) {
        if (err.kind === 'unconfigured') {
          setError(getApiNotConfiguredPresentation());
        } else if (err.kind === 'offline') {
          setError(getOfflineErrorPresentation('write', 'You are offline. Updating approval mode requires a live connection.'));
        } else {
          setError(getErrorPresentation(err.code, err.message));
        }
      } else {
        setError(getErrorPresentation('INTERNAL'));
      }
    }
  };

  const isPreviewIdOnly = user?.approvalMode === 'PREVIEW_ID_ONLY';
  const allergenSummary =
    user?.allergenProfileCompleted === false
      ? 'Not confirmed yet'
      : user?.allergens.length
        ? user.allergens.join(', ')
        : 'No known allergies';

  return (
    <ScrollView style={styles.container} contentContainerStyle={styles.content}>
      {error ? <ErrorBanner error={error} onDismiss={() => setError(null)} /> : null}
      {copiedNotice ? (
        <View style={styles.copiedToast}>
          <AppIcon name="checkmark-circle" size={16} color={colors.successText} />
          <Text style={styles.copiedToastText}>{copiedNotice}</Text>
        </View>
      ) : null}

      <Pressable
        style={({ pressed }) => [styles.card, pressed && styles.pressed]}
        onPress={() => router.push('/profile')}
        accessibilityRole="button"
      >
        <View style={styles.cardHeaderRow}>
          <View style={styles.titleWithIcon}>
            <AppIcon name="person-circle-outline" size={20} color={colors.primaryText} />
            <Text style={styles.cardTitle}>Profile, Diet & Allergens</Text>
          </View>
          {user?.allergenProfileCompleted === false ? (
            <View style={styles.pendingPill}>
              <Text style={styles.pendingText}>Pending</Text>
            </View>
          ) : (
            <AppIcon name="chevron-forward" size={18} color={colors.textMuted} />
          )}
        </View>
        <Text style={styles.meta}>
          {user?.name ?? 'User'}  •  Diet: {user?.diet ?? 'VEG'}  •  Allergens: {allergenSummary}
        </Text>
        <Text style={styles.linkText}>Edit preferences & addresses ›</Text>
      </Pressable>

      <View style={styles.card}>
        <View style={styles.titleWithIcon}>
          <AppIcon name="shield-checkmark-outline" size={20} color={colors.primaryText} />
          <Text style={styles.cardTitle}>Order Approval Mode</Text>
        </View>
        <View style={styles.switchRow}>
          <View style={styles.flex}>
            <Text style={styles.label}>
              {isPreviewIdOnly ? 'PREVIEW_ID_ONLY (reduced friction)' : 'EXPLICIT_APP (recommended)'}
            </Text>
            <Text style={styles.meta}>
              {isPreviewIdOnly
                ? 'Valid unexpired preview confirmation ID can authorize placement without a separate app tap. Policy and diet checks still run.'
                : 'Every order requires explicit approval in the app before placement.'}
            </Text>
          </View>
          <Switch
            value={isPreviewIdOnly}
            trackColor={{ false: colors.borderStrong, true: colors.primary }}
            thumbColor={colors.surface}
            onValueChange={(nextValue) => {
              if (nextValue) {
                setConfirmPreviewMode(true);
              } else {
                updateApprovalMode('EXPLICIT_APP');
              }
            }}
          />
        </View>
      </View>

      <View style={styles.card}>
        <View style={styles.titleWithIcon}>
          <AppIcon name="key-outline" size={19} color={colors.primaryText} />
          <Text style={styles.cardTitle}>Connect an AI assistant</Text>
        </View>
        <Text style={styles.meta}>Use your MCP server URL with a Personal Access Token (PAT).</Text>

        <Text style={styles.label}>MCP Endpoint URL</Text>
        <View style={styles.copyBox}>
          <Text style={styles.mono} numberOfLines={1}>
            {mcpUrl || 'Not configured (set EXPO_PUBLIC_API_URL)'}
          </Text>
          <AppButton
            label="Copy"
            variant="secondary"
            size="sm"
            icon="copy-outline"
            disabled={!mcpUrl}
            onPress={() => copyToClipboard(mcpUrl, 'MCP URL')}
          />
        </View>

        <Text style={styles.label}>Create Personal Access Token</Text>
        <View style={styles.createRow}>
          <TextInput
            style={[styles.input, styles.flex]}
            value={tokenName}
            onChangeText={setTokenName}
            placeholder="e.g. Claude Desktop"
            placeholderTextColor={colors.textMuted}
          />
          <AppButton label="Create" size="sm" icon="add" onPress={handleCreateToken} />
        </View>

        {revealedSecret ? (
          <ScreenshotSafeView active={Boolean(revealedSecret)}>
            <Text style={styles.warningTitle}>Shown once — copy and store securely</Text>
            <Text style={styles.mono} selectable>
              {revealedSecret}
            </Text>
            <View style={styles.secretActions}>
              <AppButton
                label="Copy token"
                size="sm"
                icon="copy-outline"
                onPress={() => copyToClipboard(revealedSecret, 'PAT')}
              />
              <AppButton
                label="Done, hide token"
                variant="secondary"
                size="sm"
                onPress={() => setRevealedSecret(null)}
              />
            </View>
          </ScreenshotSafeView>
        ) : null}

        <View style={styles.divider} />
        <Text style={styles.label}>Active & Revoked Tokens</Text>
        {tokens.length === 0 ? (
          <Text style={styles.meta}>No personal access tokens created yet.</Text>
        ) : (
          tokens.map((tok, idx) => (
            <View
              key={tok.id}
              style={[styles.tokenRow, idx === tokens.length - 1 && styles.tokenRowLast]}
            >
              <View style={styles.flex}>
                <Text style={styles.tokenName}>{tok.name}</Text>
                <Text style={styles.meta}>Scopes: {tok.scopes.join(', ')}</Text>
                <Text style={tok.revokedAt ? styles.revokedMeta : styles.activeMeta}>
                  {tok.revokedAt ? 'Revoked' : 'Active'}
                </Text>
              </View>
              {!tok.revokedAt ? (
                <AppButton
                  label="Revoke"
                  variant="danger"
                  size="sm"
                  onPress={() => handleRevoke(tok.id)}
                />
              ) : null}
            </View>
          ))
        )}
      </View>

      <AppButton
        label="Sign out"
        variant="danger"
        size="lg"
        icon="log-out-outline"
        onPress={signOut}
        fullWidth
      />

      <Modal visible={confirmPreviewMode} transparent animationType="fade" onRequestClose={() => setConfirmPreviewMode(false)}>
        <View style={styles.modalBackdrop}>
          <View style={styles.modalCard}>
            <View style={styles.titleWithIcon}>
              <AppIcon name="warning-outline" size={20} color={colors.warningText} />
              <Text style={styles.warningTitle}>Enable PREVIEW_ID_ONLY?</Text>
            </View>
            <Text style={styles.meta}>
              With PREVIEW_ID_ONLY, an external AI client holding a valid confirmationId from preview_order can place orders without a second tap in the app. Diet, allergen, closed-restaurant, budget, and expiry checks are still enforced server-side.
            </Text>
            <View style={styles.modalActions}>
              <AppButton
                label="Keep EXPLICIT_APP"
                variant="secondary"
                size="sm"
                onPress={() => setConfirmPreviewMode(false)}
              />
              <AppButton
                label="Enable anyway"
                variant="danger"
                size="sm"
                onPress={() => updateApprovalMode('PREVIEW_ID_ONLY')}
              />
            </View>
          </View>
        </View>
      </Modal>
    </ScrollView>
  );
}

function createStyles(colors: ThemeColors) {
  return StyleSheet.create({
    container: { flex: 1, backgroundColor: colors.bg },
    content: { padding: SPACE.lg, gap: SPACE.md, paddingBottom: SPACE.xxl },
    flex: { flex: 1 },
    copiedToast: {
      flexDirection: 'row',
      alignItems: 'center',
      justifyContent: 'center',
      gap: 6,
      backgroundColor: colors.successSoft,
      borderColor: colors.successBorder,
      borderWidth: 1,
      padding: 10,
      borderRadius: RADII.sm,
    },
    copiedToastText: {
      color: colors.successText,
      fontWeight: '700',
      fontSize: 13,
    },
    card: {
      backgroundColor: colors.surface,
      borderRadius: RADII.lg,
      padding: SPACE.lg,
      borderWidth: 1,
      borderColor: colors.border,
      gap: SPACE.sm,
      ...SHADOWS.card,
    },
    cardHeaderRow: { flexDirection: 'row', justifyContent: 'space-between', alignItems: 'center' },
    titleWithIcon: { flexDirection: 'row', alignItems: 'center', gap: 7 },
    cardTitle: { ...TYPOGRAPHY.subheading, color: colors.text },
    pendingPill: {
      backgroundColor: colors.warningSoft,
      borderWidth: 1,
      borderColor: colors.warningBorder,
      paddingHorizontal: 8,
      paddingVertical: 2,
      borderRadius: RADII.pill,
    },
    pendingText: { fontSize: 11, fontWeight: '700', color: colors.warningText },
    label: { ...TYPOGRAPHY.label, color: colors.text },
    meta: { fontSize: 12, color: colors.textMuted, lineHeight: 17 },
    activeMeta: { fontSize: 12, color: colors.successText, fontWeight: '600' },
    revokedMeta: { fontSize: 12, color: colors.dangerText, fontWeight: '600' },
    linkText: { fontSize: 13, fontWeight: '700', color: colors.primaryText },
    switchRow: { flexDirection: 'row', alignItems: 'center', gap: SPACE.md },
    copyBox: {
      flexDirection: 'row',
      alignItems: 'center',
      justifyContent: 'space-between',
      gap: SPACE.sm,
      backgroundColor: colors.surfaceMuted,
      borderWidth: 1,
      borderColor: colors.border,
      padding: 10,
      borderRadius: RADII.sm,
    },
    mono: { fontSize: 12, color: colors.text, flex: 1 },
    createRow: { flexDirection: 'row', gap: SPACE.sm, alignItems: 'center' },
    input: {
      borderWidth: 1,
      borderColor: colors.borderStrong,
      backgroundColor: colors.surfaceMuted,
      borderRadius: RADII.sm,
      paddingHorizontal: SPACE.md,
      paddingVertical: 9,
      fontSize: 14,
      color: colors.text,
    },
    secretActions: { flexDirection: 'row', gap: SPACE.sm, flexWrap: 'wrap' },
    warningTitle: { fontSize: 14, fontWeight: '700', color: colors.warningText },
    divider: { height: 1, backgroundColor: colors.border, marginVertical: 4 },
    tokenRow: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: 10,
      paddingVertical: 7,
      borderBottomWidth: 1,
      borderBottomColor: colors.border,
    },
    tokenRowLast: {
      borderBottomWidth: 0,
      paddingBottom: 2,
    },
    tokenName: { fontSize: 14, fontWeight: '600', color: colors.text },
    modalBackdrop: {
      flex: 1,
      backgroundColor: colors.backdrop,
      justifyContent: 'center',
      padding: SPACE.xl,
    },
    modalCard: {
      backgroundColor: colors.surface,
      borderWidth: 1,
      borderColor: colors.border,
      borderRadius: RADII.xl,
      padding: SPACE.xl,
      gap: SPACE.md,
    },
    modalActions: { flexDirection: 'row', justifyContent: 'flex-end', gap: SPACE.sm, flexWrap: 'wrap' },
    pressed: { opacity: 0.85 },
  });
}

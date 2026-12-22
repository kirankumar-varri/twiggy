import React, { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Alert,
  Modal,
  Pressable,
  ScrollView,
  StyleSheet,
  Switch,
  Text,
  TextInput,
  View,
} from 'react-native';
import { useRouter } from 'expo-router';
import { Ionicons } from '@expo/vector-icons';
import { useApp } from '../../src/context/AppContext.tsx';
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
import { RADIUS, SPACING, useThemeColors, type ThemeColors } from '../../src/theme/colors.ts';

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
      // eslint-disable-next-line @typescript-eslint/no-require-imports
      const Clipboard = require('expo-clipboard') as { setStringAsync: (text: string) => Promise<boolean> };
      await Clipboard.setStringAsync(value);
      setCopiedNotice(`${label} copied`);
      setTimeout(() => setCopiedNotice(null), 2500);
    } catch {
      Alert.alert('Copy unavailable', 'Clipboard module is unavailable in this runtime.');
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
      {copiedNotice ? <Text style={styles.copiedToast}>{copiedNotice}</Text> : null}

      <Pressable
        style={({ pressed }) => [styles.card, pressed && styles.pressed]}
        onPress={() => router.push('/profile')}
      >
        <View style={styles.cardHeaderRow}>
          <Text style={styles.cardTitle}>Profile, Diet & Allergens</Text>
          {user?.allergenProfileCompleted === false ? (
            <View style={styles.pendingPill}>
              <Text style={styles.pendingText}>Pending</Text>
            </View>
          ) : (
            <Ionicons name="chevron-forward" size={18} color={colors.textMuted} />
          )}
        </View>
        <Text style={styles.meta}>
          {user?.name ?? 'User'}  •  Diet: {user?.diet ?? 'VEG'}  •  Allergens: {allergenSummary}
        </Text>
        <Text style={styles.linkText}>Edit preferences & addresses</Text>
      </Pressable>

      <View style={styles.card}>
        <Text style={styles.cardTitle}>Order Approval Mode</Text>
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
        <Text style={styles.cardTitle}>Connect an AI assistant</Text>
        <Text style={styles.meta}>Use your MCP server URL with a Personal Access Token (PAT).</Text>

        <Text style={styles.label}>MCP Endpoint URL</Text>
        <View style={styles.copyBox}>
          <Text style={styles.mono} numberOfLines={1}>
            {mcpUrl || 'Not configured (set EXPO_PUBLIC_API_URL)'}
          </Text>
          <Pressable
            style={({ pressed }) => [
              styles.smallBtn,
              !mcpUrl && styles.disabled,
              pressed && Boolean(mcpUrl) && styles.pressed,
            ]}
            disabled={!mcpUrl}
            onPress={() => copyToClipboard(mcpUrl, 'MCP URL')}
          >
            <Text style={styles.smallBtnText}>Copy</Text>
          </Pressable>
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
          <Pressable
            style={({ pressed }) => [styles.primaryBtn, pressed && styles.pressed]}
            onPress={handleCreateToken}
          >
            <Text style={styles.primaryBtnText}>Create</Text>
          </Pressable>
        </View>

        {revealedSecret ? (
          <ScreenshotSafeView active={Boolean(revealedSecret)}>
            <Text style={styles.warningTitle}>Shown once — copy and store securely</Text>
            <Text style={styles.mono} selectable>
              {revealedSecret}
            </Text>
            <View style={styles.secretActions}>
              <Pressable
                style={({ pressed }) => [styles.smallBtn, pressed && styles.pressed]}
                onPress={() => copyToClipboard(revealedSecret, 'PAT')}
              >
                <Text style={styles.smallBtnText}>Copy token</Text>
              </Pressable>
              <Pressable
                style={({ pressed }) => [styles.dismissBtn, pressed && styles.pressed]}
                onPress={() => setRevealedSecret(null)}
              >
                <Text style={styles.dismissBtnText}>Done, hide token</Text>
              </Pressable>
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
                <Pressable
                  style={({ pressed }) => [styles.revokeBtn, pressed && styles.pressed]}
                  onPress={() => handleRevoke(tok.id)}
                >
                  <Text style={styles.revokeText}>Revoke</Text>
                </Pressable>
              ) : null}
            </View>
          ))
        )}
      </View>

      <Pressable
        style={({ pressed }) => [styles.signOutBtn, pressed && styles.pressed]}
        onPress={signOut}
      >
        <Text style={styles.signOutText}>Sign out</Text>
      </Pressable>

      <Modal visible={confirmPreviewMode} transparent animationType="fade" onRequestClose={() => setConfirmPreviewMode(false)}>
        <View style={styles.modalBackdrop}>
          <View style={styles.modalCard}>
            <Text style={styles.warningTitle}>Enable PREVIEW_ID_ONLY?</Text>
            <Text style={styles.meta}>
              With PREVIEW_ID_ONLY, an external AI client holding a valid confirmationId from preview_order can place orders without a second tap in the app. Diet, allergen, closed-restaurant, budget, and expiry checks are still enforced server-side.
            </Text>
            <View style={styles.modalActions}>
              <Pressable
                style={({ pressed }) => [styles.dismissBtn, pressed && styles.pressed]}
                onPress={() => setConfirmPreviewMode(false)}
              >
                <Text style={styles.dismissBtnText}>Keep EXPLICIT_APP</Text>
              </Pressable>
              <Pressable
                style={({ pressed }) => [styles.dangerBtn, pressed && styles.pressed]}
                onPress={() => updateApprovalMode('PREVIEW_ID_ONLY')}
              >
                <Text style={styles.dangerBtnText}>Enable anyway</Text>
              </Pressable>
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
    content: { padding: SPACING.lg, gap: SPACING.md, paddingBottom: SPACING.xxl },
    flex: { flex: 1 },
    copiedToast: {
      backgroundColor: colors.successSoft,
      borderColor: colors.successBorder,
      borderWidth: 1,
      color: colors.successText,
      fontWeight: '700',
      padding: 10,
      borderRadius: RADIUS.sm,
      textAlign: 'center',
      overflow: 'hidden',
    },
    card: {
      backgroundColor: colors.surface,
      borderRadius: RADIUS.lg,
      padding: SPACING.lg,
      borderWidth: 1,
      borderColor: colors.border,
      gap: SPACING.sm,
    },
    cardHeaderRow: { flexDirection: 'row', justifyContent: 'space-between', alignItems: 'center' },
    cardTitle: { fontSize: 16, fontWeight: '700', color: colors.text },
    pendingPill: {
      backgroundColor: colors.warningSoft,
      borderWidth: 1,
      borderColor: colors.warningBorder,
      paddingHorizontal: 8,
      paddingVertical: 2,
      borderRadius: RADIUS.pill,
    },
    pendingText: { fontSize: 11, fontWeight: '700', color: colors.warningText },
    label: { fontSize: 13, fontWeight: '600', color: colors.text },
    meta: { fontSize: 12, color: colors.textMuted, lineHeight: 17 },
    activeMeta: { fontSize: 12, color: colors.successText, fontWeight: '600' },
    revokedMeta: { fontSize: 12, color: colors.dangerText, fontWeight: '600' },
    linkText: { fontSize: 13, fontWeight: '700', color: colors.primaryText },
    switchRow: { flexDirection: 'row', alignItems: 'center', gap: SPACING.md },
    copyBox: {
      flexDirection: 'row',
      alignItems: 'center',
      justifyContent: 'space-between',
      gap: SPACING.sm,
      backgroundColor: colors.surfaceMuted,
      borderWidth: 1,
      borderColor: colors.border,
      padding: 10,
      borderRadius: RADIUS.sm,
    },
    mono: { fontSize: 12, color: colors.text, flex: 1 },
    createRow: { flexDirection: 'row', gap: SPACING.sm, alignItems: 'center' },
    input: {
      borderWidth: 1,
      borderColor: colors.border,
      backgroundColor: colors.surfaceMuted,
      borderRadius: RADIUS.sm,
      paddingHorizontal: 10,
      paddingVertical: 9,
      fontSize: 14,
      color: colors.text,
    },
    primaryBtn: { backgroundColor: colors.primary, paddingHorizontal: 14, paddingVertical: 10, borderRadius: RADIUS.sm },
    primaryBtnText: { color: colors.textInverse, fontWeight: '700', fontSize: 13 },
    smallBtn: { backgroundColor: colors.info, paddingHorizontal: 12, paddingVertical: 7, borderRadius: 6 },
    smallBtnText: { color: colors.textInverse, fontWeight: '700', fontSize: 12 },
    secretActions: { flexDirection: 'row', gap: SPACING.sm },
    dismissBtn: {
      backgroundColor: colors.surfaceMuted,
      borderWidth: 1,
      borderColor: colors.border,
      paddingHorizontal: 12,
      paddingVertical: 8,
      borderRadius: 6,
    },
    dismissBtnText: { color: colors.text, fontWeight: '600', fontSize: 12 },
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
    revokeBtn: {
      backgroundColor: colors.dangerSoft,
      borderWidth: 1,
      borderColor: colors.dangerBorder,
      paddingHorizontal: 10,
      paddingVertical: 6,
      borderRadius: 6,
    },
    revokeText: { color: colors.dangerText, fontWeight: '700', fontSize: 12 },
    signOutBtn: {
      backgroundColor: colors.dangerSoft,
      borderColor: colors.dangerBorder,
      borderWidth: 1,
      borderRadius: RADIUS.md,
      paddingVertical: 13,
      alignItems: 'center',
    },
    signOutText: { color: colors.dangerText, fontWeight: '700', fontSize: 14 },
    modalBackdrop: {
      flex: 1,
      backgroundColor: colors.backdrop,
      justifyContent: 'center',
      padding: SPACING.xl + 2,
    },
    modalCard: {
      backgroundColor: colors.surface,
      borderWidth: 1,
      borderColor: colors.border,
      borderRadius: RADIUS.xl - 2,
      padding: SPACING.xl,
      gap: SPACING.md,
    },
    modalActions: { flexDirection: 'row', justifyContent: 'flex-end', gap: SPACING.sm },
    dangerBtn: { backgroundColor: colors.danger, paddingHorizontal: 12, paddingVertical: 8, borderRadius: 6 },
    dangerBtnText: { color: colors.textInverse, fontWeight: '700', fontSize: 12 },
    pressed: { opacity: 0.85 },
    disabled: { opacity: 0.45 },
  });
}

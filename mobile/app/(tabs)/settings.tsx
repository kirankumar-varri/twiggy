import React, { useCallback, useEffect, useState } from 'react';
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
import { COLORS } from '../../src/theme/colors.ts';

export default function SettingsScreen() {
  const { client, user, mcpUrl, setUserState, signOut } = useApp();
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

  return (
    <ScrollView style={styles.container} contentContainerStyle={styles.content}>
      {error ? <ErrorBanner error={error} onDismiss={() => setError(null)} /> : null}
      {copiedNotice ? <Text style={styles.copiedToast}>{copiedNotice}</Text> : null}

      <Pressable style={styles.card} onPress={() => router.push('/profile')}>
        <Text style={styles.cardTitle}>Profile, Diet & Allergens</Text>
        <Text style={styles.meta}>
          {user?.name ?? 'User'}  |  Diet: {user?.diet ?? 'VEG'}  |  Allergens:{' '}
          {user?.allergens.length ? user.allergens.join(', ') : 'None'}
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
            style={[styles.smallBtn, !mcpUrl && styles.disabled]}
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
            placeholderTextColor={COLORS.textMuted}
          />
          <Pressable style={styles.primaryBtn} onPress={handleCreateToken}>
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
              <Pressable style={styles.smallBtn} onPress={() => copyToClipboard(revealedSecret, 'PAT')}>
                <Text style={styles.smallBtnText}>Copy token</Text>
              </Pressable>
              <Pressable style={styles.dismissBtn} onPress={() => setRevealedSecret(null)}>
                <Text style={styles.dismissBtnText}>Done, hide token</Text>
              </Pressable>
            </View>
          </ScreenshotSafeView>
        ) : null}

        <View style={styles.divider} />
        <Text style={styles.label}>Active & Revoked Tokens</Text>
        {tokens.map((tok) => (
          <View key={tok.id} style={styles.tokenRow}>
            <View style={styles.flex}>
              <Text style={styles.tokenName}>{tok.name}</Text>
              <Text style={styles.meta}>Scopes: {tok.scopes.join(', ')}</Text>
              <Text style={styles.meta}>
                {tok.revokedAt ? `Revoked` : `Active`}
              </Text>
            </View>
            {!tok.revokedAt ? (
              <Pressable style={styles.revokeBtn} onPress={() => handleRevoke(tok.id)}>
                <Text style={styles.revokeText}>Revoke</Text>
              </Pressable>
            ) : null}
          </View>
        ))}
      </View>

      <Pressable style={styles.signOutBtn} onPress={signOut}>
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
              <Pressable style={styles.dismissBtn} onPress={() => setConfirmPreviewMode(false)}>
                <Text style={styles.dismissBtnText}>Keep EXPLICIT_APP</Text>
              </Pressable>
              <Pressable style={styles.dangerBtn} onPress={() => updateApprovalMode('PREVIEW_ID_ONLY')}>
                <Text style={styles.dangerBtnText}>Enable anyway</Text>
              </Pressable>
            </View>
          </View>
        </View>
      </Modal>
    </ScrollView>
  );
}

const styles = StyleSheet.create({
  container: { flex: 1, backgroundColor: COLORS.bg },
  content: { padding: 14, gap: 12 },
  flex: { flex: 1 },
  copiedToast: {
    backgroundColor: COLORS.successSoft,
    color: COLORS.success,
    fontWeight: '700',
    padding: 10,
    borderRadius: 8,
    textAlign: 'center',
  },
  card: {
    backgroundColor: COLORS.surface,
    borderRadius: 12,
    padding: 14,
    borderWidth: 1,
    borderColor: COLORS.border,
    gap: 8,
  },
  cardTitle: { fontSize: 16, fontWeight: '700', color: COLORS.text },
  label: { fontSize: 13, fontWeight: '600', color: COLORS.text },
  meta: { fontSize: 12, color: COLORS.textMuted, lineHeight: 17 },
  linkText: { fontSize: 13, fontWeight: '700', color: COLORS.primary },
  switchRow: { flexDirection: 'row', alignItems: 'center', gap: 12 },
  copyBox: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    gap: 8,
    backgroundColor: COLORS.surfaceMuted,
    padding: 10,
    borderRadius: 8,
  },
  mono: { fontSize: 12, color: COLORS.text, flex: 1 },
  createRow: { flexDirection: 'row', gap: 8, alignItems: 'center' },
  input: {
    borderWidth: 1,
    borderColor: COLORS.border,
    borderRadius: 8,
    paddingHorizontal: 10,
    paddingVertical: 9,
    fontSize: 14,
    color: COLORS.text,
  },
  primaryBtn: { backgroundColor: COLORS.primary, paddingHorizontal: 14, paddingVertical: 10, borderRadius: 8 },
  primaryBtnText: { color: '#FFFFFF', fontWeight: '700', fontSize: 13 },
  smallBtn: { backgroundColor: COLORS.info, paddingHorizontal: 12, paddingVertical: 7, borderRadius: 6 },
  smallBtnText: { color: '#FFFFFF', fontWeight: '700', fontSize: 12 },
  secretActions: { flexDirection: 'row', gap: 8 },
  dismissBtn: { backgroundColor: COLORS.surfaceMuted, paddingHorizontal: 12, paddingVertical: 8, borderRadius: 6 },
  dismissBtnText: { color: COLORS.text, fontWeight: '600', fontSize: 12 },
  warningTitle: { fontSize: 14, fontWeight: '700', color: COLORS.warning },
  divider: { height: 1, backgroundColor: COLORS.border, marginVertical: 4 },
  tokenRow: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
    paddingVertical: 6,
    borderBottomWidth: 1,
    borderBottomColor: COLORS.border,
  },
  tokenName: { fontSize: 14, fontWeight: '600', color: COLORS.text },
  revokeBtn: { backgroundColor: COLORS.dangerSoft, paddingHorizontal: 10, paddingVertical: 6, borderRadius: 6 },
  revokeText: { color: COLORS.danger, fontWeight: '700', fontSize: 12 },
  signOutBtn: {
    backgroundColor: COLORS.dangerSoft,
    borderColor: COLORS.danger,
    borderWidth: 1,
    borderRadius: 10,
    paddingVertical: 13,
    alignItems: 'center',
  },
  signOutText: { color: COLORS.danger, fontWeight: '700', fontSize: 14 },
  modalBackdrop: {
    flex: 1,
    backgroundColor: 'rgba(28, 25, 23, 0.55)',
    justifyContent: 'center',
    padding: 20,
  },
  modalCard: {
    backgroundColor: COLORS.surface,
    borderRadius: 14,
    padding: 18,
    gap: 12,
  },
  modalActions: { flexDirection: 'row', justifyContent: 'flex-end', gap: 8 },
  dangerBtn: { backgroundColor: COLORS.danger, paddingHorizontal: 12, paddingVertical: 8, borderRadius: 6 },
  dangerBtnText: { color: '#FFFFFF', fontWeight: '700', fontSize: 12 },
  disabled: { opacity: 0.45 },
});

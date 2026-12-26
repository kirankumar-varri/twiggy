import React, { memo, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  ActivityIndicator,
  AppState,
  FlatList,
  KeyboardAvoidingView,
  Platform,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  TextInput,
  View,
} from 'react-native';
import { useRouter } from 'expo-router';
import {
  createChatSessionId,
  createForegroundResyncController,
  streamAgentChat,
  type AgentStreamEvent,
} from '../../src/api/chatStream.ts';
import { useApp } from '../../src/context/AppContext.tsx';
import { AllergenPromptCard } from '../../src/components/AllergenPromptCard.tsx';
import { AppIcon } from '../../src/components/AppIcon.tsx';
import { ErrorBanner } from '../../src/components/ErrorBanner.tsx';
import { ShimmerStatusLine } from '../../src/components/ShimmerStatusLine.tsx';
import {
  CHAT_STATUS_TEXT,
  mapToolEventToStatusText,
  type ChatStatusText,
} from '../../src/domain/chatStatus.ts';
import {
  getApiNotConfiguredPresentation,
  getErrorPresentation,
  getOfflineErrorPresentation,
  type ErrorPresentation,
} from '../../src/errors/errorMap.ts';
import { toSafePlainText } from '../../src/security/safeText.ts';
import { useThemeColors, type ThemeColors } from '../../src/theme/colors.ts';
import { RADII, SHADOWS, SPACE, TOUCH_TARGET, WEB_INTERACTIVE } from '../../src/theme/tokens.ts';

interface ChatMessage {
  id: string;
  role: 'user' | 'assistant';
  text: string;
  card?:
    | { kind: 'cart_updated'; revision?: number }
    | { kind: 'approval_required' }
    | {
        kind: 'order_tracking';
        orderId: string;
        status: string;
        etaMinutes?: number;
        cancellable?: boolean;
      };
}

const WELCOME_MESSAGE: ChatMessage = {
  id: 'welcome',
  role: 'assistant',
  text: 'Tell me what you feel like eating. I respect your saved diet, allergen, and budget rules, and I will always ask before placing an order.',
};

const QUICK_REPLIES = [
  'Suggest veg dinner under ₹300',
  'Show my current cart',
  'Find Jain options nearby',
];

export default function ChatScreen() {
  const { apiBaseUrl, tokenStore, user, refreshCart, refreshMe, signOut, isMockMode, isApiConfigured } = useApp();
  const colors = useThemeColors();
  const styles = useMemo(() => createStyles(colors), [colors]);
  const router = useRouter();
  const [messages, setMessages] = useState<ChatMessage[]>([WELCOME_MESSAGE]);
  const [streaming, setStreaming] = useState(false);
  const [activeAssistantId, setActiveAssistantId] = useState<string | null>(null);
  const [statusText, setStatusText] = useState<ChatStatusText>(CHAT_STATUS_TEXT.searching);
  const [error, setError] = useState<ErrorPresentation | null>(null);
  const abortRef = useRef<AbortController | null>(null);
  const sendingRef = useRef(false);
  const sessionIdRef = useRef<string>(createChatSessionId());
  const listRef = useRef<FlatList<ChatMessage> | null>(null);
  const resyncActionRef = useRef<() => Promise<void>>(async () => undefined);
  resyncActionRef.current = async () => {
    try {
      await refreshMe();
    } catch {
      // 401 is handled by GraphQLClient onUnauthorized; offline keeps local view.
    }
    await refreshCart();
  };
  const resyncRef = useRef(
    createForegroundResyncController(async () => {
      await resyncActionRef.current();
    }),
  );

  useEffect(() => {
    const sub = AppState.addEventListener('change', (nextState) => {
      resyncRef.current.handleAppStateChange(nextState).catch(() => undefined);
    });
    return () => {
      sub.remove();
      abortRef.current?.abort();
    };
  }, []);

  const handleCancel = useCallback(() => {
    abortRef.current?.abort();
    abortRef.current = null;
    sendingRef.current = false;
    resyncRef.current.setStreamActive(false);
    setStreaming(false);
    setActiveAssistantId(null);
    setStatusText(CHAT_STATUS_TEXT.searching);
  }, []);

  const handleNewChat = useCallback(() => {
    if (sendingRef.current) return;
    sessionIdRef.current = createChatSessionId();
    setError(null);
    setActiveAssistantId(null);
    setStatusText(CHAT_STATUS_TEXT.searching);
    setMessages([WELCOME_MESSAGE]);
  }, []);

  const handleEvent = useCallback((assistantId: string, event: AgentStreamEvent) => {
    if (event.type === 'token') {
      const chunk = typeof event.data.text === 'string' ? event.data.text : '';
      if (!chunk) return;
      setMessages((prev) =>
        prev.map((m) => (m.id === assistantId ? { ...m, text: m.text + toSafePlainText(chunk, 1000) } : m)),
      );
      return;
    }

    if (event.type === 'tool_call') {
      const toolName = typeof event.data.name === 'string' ? event.data.name : undefined;
      setStatusText(mapToolEventToStatusText(event.type, toolName));
      return;
    }

    if (event.type === 'tool_result') {
      return;
    }

    if (event.type === 'cart_updated') {
      refreshCart().catch(() => undefined);
      const revision = typeof event.data.revision === 'number' ? event.data.revision : undefined;
      setMessages((prev) =>
        prev.map((m) => (m.id === assistantId ? { ...m, card: { kind: 'cart_updated', revision } } : m)),
      );
      return;
    }

    if (event.type === 'approval_required') {
      setStatusText(mapToolEventToStatusText(event.type));
      setMessages((prev) =>
        prev.map((m) => (m.id === assistantId ? { ...m, card: { kind: 'approval_required' } } : m)),
      );
      return;
    }

    if (event.type === 'order_tracking') {
      setStatusText(mapToolEventToStatusText(event.type));
      const orderId = typeof event.data.order_id === 'string' ? event.data.order_id : '';
      const status = typeof event.data.status === 'string' ? event.data.status : 'UPDATED';
      const etaMinutes = typeof event.data.eta_minutes === 'number' ? event.data.eta_minutes : undefined;
      const cancellable = typeof event.data.cancellable === 'boolean' ? event.data.cancellable : undefined;
      if (orderId) {
        setMessages((prev) =>
          prev.map((m) =>
            m.id === assistantId
              ? { ...m, card: { kind: 'order_tracking', orderId, status, etaMinutes, cancellable } }
              : m,
          ),
        );
      }
      return;
    }

    if (event.type === 'error') {
      const code = typeof event.data.code === 'string' ? event.data.code : 'INTERNAL';
      const msg = typeof event.data.message === 'string' ? event.data.message : undefined;
      setMessages((prev) => prev.filter((m) => m.id !== assistantId || m.text.length > 0 || Boolean(m.card)));
      setError(getErrorPresentation(code, msg));
    }
  }, [refreshCart]);

  const sendMessage = useCallback(async (rawText: string) => {
    const trimmed = rawText.trim();
    if (!trimmed || sendingRef.current || streaming) return;

    setError(null);

    if (!isApiConfigured && !isMockMode) {
      setError(getApiNotConfiguredPresentation());
      return;
    }

    sendingRef.current = true;
    const userId = `u_${Date.now()}`;
    const assistantId = `a_${Date.now() + 1}`;
    setStatusText(mapToolEventToStatusText());
    setMessages((prev) => [
      ...prev,
      { id: userId, role: 'user', text: trimmed },
      { id: assistantId, role: 'assistant', text: '' },
    ]);

    if (isMockMode) {
      setMessages((prev) =>
        prev.map((m) =>
          m.id === assistantId
            ? {
                ...m,
                text: 'Local mock mode is active (EXPO_PUBLIC_USE_MOCK=true). Set EXPO_PUBLIC_API_URL to stream live responses. Meanwhile you can browse restaurants, edit your cart, and test checkout directly.',
                card: { kind: 'cart_updated' },
              }
            : m,
        ),
      );
      sendingRef.current = false;
      return;
    }

    if (!apiBaseUrl.trim()) {
      setMessages((prev) => prev.filter((m) => m.id !== assistantId));
      setError(getApiNotConfiguredPresentation());
      sendingRef.current = false;
      return;
    }

    const token = await tokenStore.getAccessToken();
    if (!token) {
      setMessages((prev) => prev.filter((m) => m.id !== assistantId));
      sendingRef.current = false;
      await signOut();
      return;
    }

    const controller = new AbortController();
    abortRef.current = controller;
    setActiveAssistantId(assistantId);
    setStreaming(true);
    resyncRef.current.setStreamActive(true);

    try {
      const streamUrl = `${apiBaseUrl.replace(/\/+$/, '')}/agent/stream`;
      await streamAgentChat({
        url: streamUrl,
        accessToken: token,
        sessionId: sessionIdRef.current,
        message: trimmed,
        signal: controller.signal,
        onUnauthorized: async () => {
          await signOut();
        },
        onEvent: (event) => handleEvent(assistantId, event),
      });
    } catch (err) {
      if (!controller.signal.aborted) {
        setMessages((prev) => prev.filter((m) => m.id !== assistantId || m.text.length > 0 || Boolean(m.card)));
        const detail = err instanceof Error ? err.message : undefined;
        setError(getOfflineErrorPresentation('write', detail || 'Could not reach the chat stream. Check your connection and try again.'));
      }
    } finally {
      abortRef.current = null;
      sendingRef.current = false;
      resyncRef.current.setStreamActive(false);
      setStreaming(false);
      setActiveAssistantId(null);
      setStatusText(CHAT_STATUS_TEXT.searching);
    }
  }, [apiBaseUrl, handleEvent, isApiConfigured, isMockMode, signOut, streaming, tokenStore]);

  const needsAllergenProfile = user?.allergenProfileCompleted === false;

  const keyExtractor = useCallback((item: ChatMessage) => item.id, []);
  const handleOpenCart = useCallback(() => router.push('/(tabs)/cart'), [router]);
  const handleOpenCheckout = useCallback(() => router.push('/checkout'), [router]);
  const handleOpenOrder = useCallback(
    (orderId: string) => router.push({ pathname: '/orders/[id]', params: { id: orderId } }),
    [router],
  );
  const handleContentSizeChange = useCallback(() => {
    listRef.current?.scrollToEnd({ animated: true });
  }, []);

  const renderMessage = useCallback(
    ({ item }: { item: ChatMessage }) => (
      <ChatMessageRow
        msg={item}
        isActiveAssistant={streaming && item.role === 'assistant' && item.id === activeAssistantId}
        statusText={statusText}
        colors={colors}
        styles={styles}
        onOpenCart={handleOpenCart}
        onOpenCheckout={handleOpenCheckout}
        onOpenOrder={handleOpenOrder}
      />
    ),
    [activeAssistantId, colors, handleOpenCart, handleOpenCheckout, handleOpenOrder, statusText, streaming, styles],
  );

  const listHeader = useMemo(() => {
    if (!needsAllergenProfile && !(!isApiConfigured && !isMockMode) && !error) {
      return null;
    }
    return (
      <View style={styles.headerStack}>
        {needsAllergenProfile ? (
          <AllergenPromptCard onPress={() => router.push('/profile')} />
        ) : null}

        {!isApiConfigured && !isMockMode ? (
          <ErrorBanner error={getApiNotConfiguredPresentation()} />
        ) : null}

        {error ? (
          <ErrorBanner
            error={error}
            onAction={error.recoveryRoute ? () => router.push(error.recoveryRoute!) : undefined}
            onDismiss={() => setError(null)}
          />
        ) : null}
      </View>
    );
  }, [error, isApiConfigured, isMockMode, needsAllergenProfile, router, styles.headerStack]);

  return (
    <KeyboardAvoidingView
      style={styles.container}
      behavior={Platform.OS === 'ios' ? 'padding' : 'height'}
      keyboardVerticalOffset={Platform.OS === 'ios' ? 92 : 76}
    >
      <FlatList
        ref={listRef}
        style={styles.messages}
        contentContainerStyle={styles.messagesContent}
        data={messages}
        keyExtractor={keyExtractor}
        renderItem={renderMessage}
        ListHeaderComponent={listHeader}
        extraData={streaming ? `${activeAssistantId}:${statusText}` : null}
        initialNumToRender={12}
        maxToRenderPerBatch={10}
        windowSize={9}
        removeClippedSubviews={Platform.OS !== 'web'}
        onContentSizeChange={handleContentSizeChange}
        keyboardShouldPersistTaps="handled"
      />

      <ScrollView
        horizontal
        showsHorizontalScrollIndicator={false}
        style={styles.quickRow}
        contentContainerStyle={styles.quickContent}
        keyboardShouldPersistTaps="handled"
      >
        <Pressable
          style={({ pressed }) => [
            styles.quickChip,
            styles.newChatChip,
            streaming && styles.disabled,
            pressed && !streaming && styles.pressed,
          ]}
          onPress={handleNewChat}
          disabled={streaming}
          accessibilityRole="button"
        >
          <AppIcon name="add-circle-outline" size={14} color={colors.primaryText} />
          <Text style={styles.newChatText}>New chat</Text>
        </Pressable>
        {QUICK_REPLIES.map((prompt) => (
          <Pressable
            key={prompt}
            style={({ pressed }) => [
              styles.quickChip,
              streaming && styles.disabled,
              pressed && !streaming && styles.pressed,
            ]}
            onPress={() => sendMessage(prompt)}
            disabled={streaming}
            accessibilityRole="button"
          >
            <Text style={styles.quickText}>{prompt}</Text>
          </Pressable>
        ))}
      </ScrollView>

      <ChatComposer
        streaming={streaming}
        colors={colors}
        styles={styles}
        onSend={sendMessage}
        onCancel={handleCancel}
      />
    </KeyboardAvoidingView>
  );
}

const ChatMessageRow = memo(function ChatMessageRow({
  msg,
  isActiveAssistant,
  statusText,
  colors,
  styles,
  onOpenCart,
  onOpenCheckout,
  onOpenOrder,
}: {
  msg: ChatMessage;
  isActiveAssistant: boolean;
  statusText: ChatStatusText;
  colors: ThemeColors;
  styles: ReturnType<typeof createStyles>;
  onOpenCart: () => void;
  onOpenCheckout: () => void;
  onOpenOrder: (orderId: string) => void;
}) {
  const isUser = msg.role === 'user';
  return (
    <View style={[styles.messageRow, isUser ? styles.messageRowUser : styles.messageRowAssistant]}>
      {!isUser ? (
        <View style={styles.avatar}>
          <AppIcon name="sparkles" size={14} color={colors.primaryText} />
        </View>
      ) : null}
      <View style={[styles.bubble, isUser ? styles.userBubble : styles.assistantBubble]}>
        {msg.text.length > 0 ? (
          <Text style={[styles.bubbleText, isUser && styles.userBubbleText]}>{msg.text}</Text>
        ) : null}

        {isActiveAssistant ? <ShimmerStatusLine label={statusText} /> : null}

        {msg.card?.kind === 'cart_updated' ? (
          <Pressable
            style={({ pressed }) => [styles.inlineCard, pressed && styles.pressed]}
            onPress={onOpenCart}
            accessibilityRole="button"
          >
            <View style={styles.inlineCardLeft}>
              <AppIcon name="cart-outline" size={16} color={colors.primaryText} />
              <Text style={styles.inlineCardTitle}>
                Cart updated{msg.card.revision ? ` (rev #${msg.card.revision})` : ''}
              </Text>
            </View>
            <View style={styles.inlineActionRow}>
              <Text style={styles.inlineCardAction}>Open cart</Text>
              <AppIcon name="chevron-forward" size={14} color={colors.primaryText} />
            </View>
          </Pressable>
        ) : null}

        {msg.card?.kind === 'approval_required' ? (
          <Pressable
            style={({ pressed }) => [styles.inlineCard, styles.approvalCard, pressed && styles.pressed]}
            onPress={onOpenCheckout}
            accessibilityRole="button"
          >
            <View style={styles.inlineCardLeft}>
              <AppIcon name="shield-checkmark-outline" size={16} color={colors.warningText} />
              <Text style={styles.inlineCardTitle}>Explicit approval required</Text>
            </View>
            <View style={styles.inlineActionRow}>
              <Text style={styles.approvalCardAction}>Review in Checkout</Text>
              <AppIcon name="chevron-forward" size={14} color={colors.warningText} />
            </View>
          </Pressable>
        ) : null}

        {msg.card?.kind === 'order_tracking' ? (
          <Pressable
            style={({ pressed }) => [styles.inlineCard, styles.trackingCard, pressed && styles.pressed]}
            onPress={() => onOpenOrder(msg.card!.kind === 'order_tracking' ? msg.card!.orderId : '')}
            accessibilityRole="button"
          >
            <View style={styles.inlineCardLeft}>
              <AppIcon name="bicycle-outline" size={16} color={colors.infoText} />
              <Text style={styles.inlineCardTitle}>
                Order {msg.card.status}
                {msg.card.etaMinutes ? ` • ETA ${msg.card.etaMinutes}m` : ''}
              </Text>
            </View>
            <View style={styles.inlineActionRow}>
              <Text style={styles.trackingCardAction}>Track order</Text>
              <AppIcon name="chevron-forward" size={14} color={colors.infoText} />
            </View>
          </Pressable>
        ) : null}
      </View>
    </View>
  );
});

const ChatComposer = memo(function ChatComposer({
  streaming,
  colors,
  styles,
  onSend,
  onCancel,
}: {
  streaming: boolean;
  colors: ThemeColors;
  styles: ReturnType<typeof createStyles>;
  onSend: (text: string) => void;
  onCancel: () => void;
}) {
  const [input, setInput] = useState('');
  const canSend = Boolean(input.trim()) && !streaming;

  const submit = () => {
    const trimmed = input.trim();
    if (!trimmed || streaming) return;
    setInput('');
    onSend(trimmed);
  };

  return (
    <View style={styles.composer}>
      <TextInput
        style={styles.input}
        value={input}
        onChangeText={setInput}
        placeholder="Ask Genie for safe dishes or cart..."
        placeholderTextColor={colors.textMuted}
        editable={!streaming}
        returnKeyType="send"
        onSubmitEditing={submit}
      />
      {streaming ? (
        <Pressable
          style={({ pressed }) => [styles.cancelBtn, pressed && styles.pressed]}
          onPress={onCancel}
          accessibilityRole="button"
          accessibilityLabel="Stop response"
        >
          <ActivityIndicator size="small" color={colors.textInverse} />
          <Text style={styles.sendText}>Stop</Text>
        </Pressable>
      ) : (
        <Pressable
          style={({ pressed }) => [
            styles.sendBtn,
            !canSend && styles.disabled,
            pressed && canSend && styles.pressed,
          ]}
          onPress={submit}
          disabled={!canSend}
          accessibilityRole="button"
          accessibilityLabel="Send message"
        >
          <AppIcon name="send" size={16} color={colors.textInverse} />
        </Pressable>
      )}
    </View>
  );
});

function createStyles(colors: ThemeColors) {
  return StyleSheet.create({
    container: { flex: 1, backgroundColor: colors.bg },
    messages: { flex: 1 },
    messagesContent: { padding: SPACE.lg, gap: SPACE.md, paddingBottom: SPACE.xl },
    headerStack: { gap: SPACE.md, marginBottom: SPACE.xs },
    messageRow: {
      flexDirection: 'row',
      alignItems: 'flex-end',
      gap: SPACE.sm,
    },
    messageRowUser: {
      justifyContent: 'flex-end',
    },
    messageRowAssistant: {
      justifyContent: 'flex-start',
    },
    avatar: {
      width: 28,
      height: 28,
      borderRadius: 14,
      backgroundColor: colors.primarySoft,
      borderWidth: 1,
      borderColor: colors.primaryBorder,
      alignItems: 'center',
      justifyContent: 'center',
      marginBottom: 2,
    },
    bubble: {
      borderRadius: RADII.lg,
      padding: SPACE.md + 1,
      maxWidth: '84%',
      gap: SPACE.sm,
    },
    userBubble: {
      backgroundColor: colors.primary,
      borderBottomRightRadius: 4,
    },
    assistantBubble: {
      backgroundColor: colors.surface,
      borderWidth: 1,
      borderColor: colors.border,
      borderBottomLeftRadius: 4,
      ...SHADOWS.card,
    },
    bubbleText: { fontSize: 15, color: colors.text, lineHeight: 21 },
    userBubbleText: { color: colors.textInverse },
    inlineCard: {
      borderWidth: 1,
      borderColor: colors.primaryBorder,
      backgroundColor: colors.primarySoft,
      borderRadius: RADII.sm,
      padding: 10,
      gap: 6,
      ...WEB_INTERACTIVE,
    },
    inlineCardLeft: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: 6,
    },
    inlineActionRow: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: 2,
    },
    approvalCard: {
      borderColor: colors.warningBorder,
      backgroundColor: colors.warningSoft,
    },
    trackingCard: {
      borderColor: colors.infoBorder,
      backgroundColor: colors.infoSoft,
    },
    inlineCardTitle: { fontSize: 13, fontWeight: '700', color: colors.text, flexShrink: 1 },
    inlineCardAction: { fontSize: 12, fontWeight: '700', color: colors.primaryText },
    approvalCardAction: { fontSize: 12, fontWeight: '700', color: colors.warningText },
    trackingCardAction: { fontSize: 12, fontWeight: '700', color: colors.infoText },
    quickRow: {
      maxHeight: 50,
      borderTopWidth: 1,
      borderTopColor: colors.border,
      backgroundColor: colors.surface,
    },
    quickContent: { paddingHorizontal: SPACE.md, alignItems: 'center', gap: SPACE.sm },
    quickChip: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: 5,
      backgroundColor: colors.surfaceMuted,
      borderWidth: 1,
      borderColor: colors.border,
      paddingHorizontal: 12,
      paddingVertical: 7,
      borderRadius: RADII.pill,
      ...WEB_INTERACTIVE,
    },
    newChatChip: {
      backgroundColor: colors.primarySoft,
      borderColor: colors.primaryBorder,
    },
    newChatText: { fontSize: 12, color: colors.primaryText, fontWeight: '700' },
    quickText: { fontSize: 12, color: colors.text, fontWeight: '600' },
    composer: {
      flexDirection: 'row',
      alignItems: 'center',
      padding: SPACE.sm + 2,
      gap: SPACE.sm,
      backgroundColor: colors.surface,
      borderTopWidth: 1,
      borderTopColor: colors.border,
    },
    input: {
      flex: 1,
      borderWidth: 1,
      borderColor: colors.borderStrong,
      backgroundColor: colors.surfaceMuted,
      borderRadius: RADII.pill,
      paddingHorizontal: SPACE.lg,
      paddingVertical: 10,
      minHeight: TOUCH_TARGET,
      fontSize: 14.5,
      color: colors.text,
    },
    sendBtn: {
      width: TOUCH_TARGET,
      height: TOUCH_TARGET,
      borderRadius: TOUCH_TARGET / 2,
      backgroundColor: colors.primary,
      justifyContent: 'center',
      alignItems: 'center',
      ...WEB_INTERACTIVE,
    },
    cancelBtn: {
      flexDirection: 'row',
      gap: 6,
      minHeight: TOUCH_TARGET,
      backgroundColor: colors.danger,
      borderRadius: RADII.pill,
      paddingHorizontal: 14,
      justifyContent: 'center',
      alignItems: 'center',
      ...WEB_INTERACTIVE,
    },
    sendText: { color: colors.textInverse, fontWeight: '700', fontSize: 13.5 },
    pressed: { opacity: 0.85 },
    disabled: { opacity: 0.45 },
  });
}

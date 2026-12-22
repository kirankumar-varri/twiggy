import React, { useEffect, useMemo, useRef, useState } from 'react';
import {
  ActivityIndicator,
  AppState,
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
import { Ionicons } from '@expo/vector-icons';
import {
  createChatSessionId,
  createForegroundResyncController,
  streamAgentChat,
  type AgentStreamEvent,
} from '../../src/api/chatStream.ts';
import { useApp } from '../../src/context/AppContext.tsx';
import { AllergenPromptCard } from '../../src/components/AllergenPromptCard.tsx';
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
import { RADIUS, SPACING, useThemeColors, type ThemeColors } from '../../src/theme/colors.ts';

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
  const [input, setInput] = useState('');
  const [streaming, setStreaming] = useState(false);
  const [activeAssistantId, setActiveAssistantId] = useState<string | null>(null);
  const [statusText, setStatusText] = useState<ChatStatusText>(CHAT_STATUS_TEXT.searching);
  const [error, setError] = useState<ErrorPresentation | null>(null);
  const abortRef = useRef<AbortController | null>(null);
  const sendingRef = useRef(false);
  const sessionIdRef = useRef<string>(createChatSessionId());
  const scrollRef = useRef<ScrollView | null>(null);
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

  const handleCancel = () => {
    abortRef.current?.abort();
    abortRef.current = null;
    sendingRef.current = false;
    resyncRef.current.setStreamActive(false);
    setStreaming(false);
    setActiveAssistantId(null);
    setStatusText(CHAT_STATUS_TEXT.searching);
  };

  const handleNewChat = () => {
    if (sendingRef.current) return;
    sessionIdRef.current = createChatSessionId();
    setError(null);
    setActiveAssistantId(null);
    setStatusText(CHAT_STATUS_TEXT.searching);
    setMessages([WELCOME_MESSAGE]);
  };

  const handleEvent = (assistantId: string, event: AgentStreamEvent) => {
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
  };

  const sendMessage = async (rawText: string) => {
    const trimmed = rawText.trim();
    if (!trimmed || sendingRef.current || streaming) return;

    setError(null);
    setInput('');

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
  };

  const needsAllergenProfile = user?.allergenProfileCompleted === false;

  return (
    <KeyboardAvoidingView
      style={styles.container}
      behavior={Platform.OS === 'ios' ? 'padding' : undefined}
      keyboardVerticalOffset={90}
    >
      <ScrollView
        ref={scrollRef}
        style={styles.messages}
        contentContainerStyle={styles.messagesContent}
        onContentSizeChange={() => scrollRef.current?.scrollToEnd({ animated: true })}
      >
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

        {messages.map((msg) => {
          const isActiveAssistant = streaming && msg.role === 'assistant' && msg.id === activeAssistantId;
          return (
            <View
              key={msg.id}
              style={[styles.bubble, msg.role === 'user' ? styles.userBubble : styles.assistantBubble]}
            >
              {msg.text.length > 0 ? (
                <Text style={[styles.bubbleText, msg.role === 'user' && styles.userBubbleText]}>
                  {msg.text}
                </Text>
              ) : null}

              {isActiveAssistant ? <ShimmerStatusLine label={statusText} /> : null}

              {msg.card?.kind === 'cart_updated' ? (
                <Pressable
                  style={({ pressed }) => [styles.inlineCard, pressed && styles.pressed]}
                  onPress={() => router.push('/(tabs)/cart')}
                >
                  <View style={styles.inlineCardLeft}>
                    <Ionicons name="cart-outline" size={16} color={colors.primaryText} />
                    <Text style={styles.inlineCardTitle}>
                      Cart updated{msg.card.revision ? ` (rev #${msg.card.revision})` : ''}
                    </Text>
                  </View>
                  <Text style={styles.inlineCardAction}>Open cart</Text>
                </Pressable>
              ) : null}

              {msg.card?.kind === 'approval_required' ? (
                <Pressable
                  style={({ pressed }) => [styles.inlineCard, styles.approvalCard, pressed && styles.pressed]}
                  onPress={() => router.push('/checkout')}
                >
                  <View style={styles.inlineCardLeft}>
                    <Ionicons name="shield-checkmark-outline" size={16} color={colors.warningText} />
                    <Text style={styles.inlineCardTitle}>Explicit approval required</Text>
                  </View>
                  <Text style={styles.approvalCardAction}>Review & confirm in Checkout</Text>
                </Pressable>
              ) : null}

              {msg.card?.kind === 'order_tracking' ? (
                <Pressable
                  style={({ pressed }) => [styles.inlineCard, styles.trackingCard, pressed && styles.pressed]}
                  onPress={() =>
                    router.push({
                      pathname: '/orders/[id]',
                      params: { id: msg.card!.kind === 'order_tracking' ? msg.card!.orderId : '' },
                    })
                  }
                >
                  <View style={styles.inlineCardLeft}>
                    <Ionicons name="bicycle-outline" size={16} color={colors.infoText} />
                    <Text style={styles.inlineCardTitle}>
                      Order {msg.card.status}
                      {msg.card.etaMinutes ? ` • ETA ${msg.card.etaMinutes}m` : ''}
                    </Text>
                  </View>
                  <Text style={styles.trackingCardAction}>Track order</Text>
                </Pressable>
              ) : null}
            </View>
          );
        })}
      </ScrollView>

      <ScrollView
        horizontal
        showsHorizontalScrollIndicator={false}
        style={styles.quickRow}
        contentContainerStyle={styles.quickContent}
      >
        <Pressable
          style={({ pressed }) => [styles.quickChip, styles.newChatChip, streaming && styles.disabled, pressed && !streaming && styles.pressed]}
          onPress={handleNewChat}
          disabled={streaming}
        >
          <Ionicons name="add-circle-outline" size={14} color={colors.primaryText} />
          <Text style={styles.newChatText}>New chat</Text>
        </Pressable>
        {QUICK_REPLIES.map((prompt) => (
          <Pressable
            key={prompt}
            style={({ pressed }) => [styles.quickChip, streaming && styles.disabled, pressed && !streaming && styles.pressed]}
            onPress={() => sendMessage(prompt)}
            disabled={streaming}
          >
            <Text style={styles.quickText}>{prompt}</Text>
          </Pressable>
        ))}
      </ScrollView>

      <View style={styles.composer}>
        <TextInput
          style={styles.input}
          value={input}
          onChangeText={setInput}
          placeholder="Ask Genie for dishes or cart..."
          placeholderTextColor={colors.textMuted}
          editable={!streaming}
          returnKeyType="send"
          onSubmitEditing={() => sendMessage(input)}
        />
        {streaming ? (
          <Pressable
            style={({ pressed }) => [styles.cancelBtn, pressed && styles.pressed]}
            onPress={handleCancel}
          >
            <ActivityIndicator size="small" color={colors.textInverse} />
            <Text style={styles.sendText}>Stop</Text>
          </Pressable>
        ) : (
          <Pressable
            style={({ pressed }) => [
              styles.sendBtn,
              !input.trim() && styles.disabled,
              pressed && Boolean(input.trim()) && styles.pressed,
            ]}
            onPress={() => sendMessage(input)}
            disabled={!input.trim()}
          >
            <Ionicons name="send" size={15} color={colors.textInverse} />
            <Text style={styles.sendText}>Send</Text>
          </Pressable>
        )}
      </View>
    </KeyboardAvoidingView>
  );
}

function createStyles(colors: ThemeColors) {
  return StyleSheet.create({
    container: { flex: 1, backgroundColor: colors.bg },
    messages: { flex: 1 },
    messagesContent: { padding: SPACING.lg, gap: 10, paddingBottom: SPACING.xl },
    bubble: {
      borderRadius: RADIUS.xl - 2,
      padding: SPACING.md + 1,
      maxWidth: '90%',
      gap: SPACING.sm,
    },
    userBubble: {
      alignSelf: 'flex-end',
      backgroundColor: colors.primary,
    },
    assistantBubble: {
      alignSelf: 'flex-start',
      backgroundColor: colors.surface,
      borderWidth: 1,
      borderColor: colors.border,
    },
    bubbleText: { fontSize: 15, color: colors.text, lineHeight: 21 },
    userBubbleText: { color: colors.textInverse },
    inlineCard: {
      borderWidth: 1,
      borderColor: colors.primaryBorder,
      backgroundColor: colors.primarySoft,
      borderRadius: RADIUS.sm + 1,
      padding: 10,
      flexDirection: 'row',
      justifyContent: 'space-between',
      alignItems: 'center',
      gap: 10,
      flexWrap: 'wrap',
    },
    inlineCardLeft: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: 6,
      flexShrink: 1,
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
      maxHeight: 48,
      borderTopWidth: 1,
      borderTopColor: colors.border,
      backgroundColor: colors.surface,
    },
    quickContent: { paddingHorizontal: SPACING.md, alignItems: 'center', gap: SPACING.sm },
    quickChip: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: 4,
      backgroundColor: colors.surfaceMuted,
      borderWidth: 1,
      borderColor: colors.border,
      paddingHorizontal: 11,
      paddingVertical: 7,
      borderRadius: RADIUS.pill,
    },
    newChatChip: {
      backgroundColor: colors.primarySoft,
      borderColor: colors.primaryBorder,
    },
    newChatText: { fontSize: 12, color: colors.primaryText, fontWeight: '700' },
    quickText: { fontSize: 12, color: colors.text, fontWeight: '500' },
    composer: {
      flexDirection: 'row',
      padding: 10,
      gap: SPACING.sm,
      backgroundColor: colors.surface,
      borderTopWidth: 1,
      borderTopColor: colors.border,
    },
    input: {
      flex: 1,
      borderWidth: 1,
      borderColor: colors.border,
      backgroundColor: colors.surfaceMuted,
      borderRadius: RADIUS.md,
      paddingHorizontal: 12,
      paddingVertical: 10,
      fontSize: 14,
      color: colors.text,
    },
    sendBtn: {
      flexDirection: 'row',
      gap: 6,
      backgroundColor: colors.primary,
      borderRadius: RADIUS.md,
      paddingHorizontal: 15,
      justifyContent: 'center',
      alignItems: 'center',
    },
    cancelBtn: {
      flexDirection: 'row',
      gap: 6,
      backgroundColor: colors.danger,
      borderRadius: RADIUS.md,
      paddingHorizontal: 13,
      justifyContent: 'center',
      alignItems: 'center',
    },
    sendText: { color: colors.textInverse, fontWeight: '700', fontSize: 14 },
    pressed: { opacity: 0.85 },
    disabled: { opacity: 0.45 },
  });
}

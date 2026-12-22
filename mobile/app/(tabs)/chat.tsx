import React, { useEffect, useRef, useState } from 'react';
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
import {
  createChatSessionId,
  createForegroundResyncController,
  streamAgentChat,
  type AgentStreamEvent,
} from '../../src/api/chatStream.ts';
import { useApp } from '../../src/context/AppContext.tsx';
import { ErrorBanner } from '../../src/components/ErrorBanner.tsx';
import {
  getApiNotConfiguredPresentation,
  getErrorPresentation,
  getOfflineErrorPresentation,
  type ErrorPresentation,
} from '../../src/errors/errorMap.ts';
import { toSafePlainText } from '../../src/security/safeText.ts';
import { COLORS } from '../../src/theme/colors.ts';

interface ToolTraceItem {
  id: string;
  name: string;
  argsText: string;
  summary?: string;
}

interface ChatMessage {
  id: string;
  role: 'user' | 'assistant';
  text: string;
  tools: ToolTraceItem[];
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

const QUICK_REPLIES = [
  'Suggest safe veg dinner under ₹300',
  'Show my current cart',
  'Find Jain options nearby',
];

export default function ChatScreen() {
  const { apiBaseUrl, tokenStore, refreshCart, refreshMe, signOut, isMockMode, isApiConfigured } = useApp();
  const router = useRouter();
  const [messages, setMessages] = useState<ChatMessage[]>([
    {
      id: 'welcome',
      role: 'assistant',
      text: 'Tell me what you feel like eating. I respect your saved diet, allergen, and budget rules, and I will always ask before placing an order.',
      tools: [],
    },
  ]);
  const [input, setInput] = useState('');
  const [streaming, setStreaming] = useState(false);
  const [expandedTraces, setExpandedTraces] = useState<Record<string, boolean>>({});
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

  const toggleTrace = (msgId: string) => {
    setExpandedTraces((prev) => ({ ...prev, [msgId]: !prev[msgId] }));
  };

  const handleCancel = () => {
    abortRef.current?.abort();
    abortRef.current = null;
    sendingRef.current = false;
    resyncRef.current.setStreamActive(false);
    setStreaming(false);
  };

  const handleNewChat = () => {
    if (sendingRef.current) return;
    sessionIdRef.current = createChatSessionId();
    setError(null);
    setMessages([
      {
        id: 'welcome',
        role: 'assistant',
        text: 'Tell me what you feel like eating. I respect your saved diet, allergen, and budget rules, and I will always ask before placing an order.',
        tools: [],
      },
    ]);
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
      const toolName = String(event.data.name ?? 'tool');
      const argsText = toSafePlainText(JSON.stringify(event.data.args ?? {}), 240);
      setMessages((prev) =>
        prev.map((m) =>
          m.id === assistantId
            ? {
                ...m,
                tools: [...m.tools, { id: `${Date.now()}_${m.tools.length}`, name: toolName, argsText }],
              }
            : m,
        ),
      );
      return;
    }

    if (event.type === 'tool_result') {
      const summary = toSafePlainText(String(event.data.summary ?? 'Done'), 200);
      setMessages((prev) =>
        prev.map((m) => {
          if (m.id !== assistantId || m.tools.length === 0) return m;
          const updated = [...m.tools];
          const last = updated[updated.length - 1]!;
          updated[updated.length - 1] = { ...last, summary };
          return { ...m, tools: updated };
        }),
      );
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
      setMessages((prev) =>
        prev.map((m) => (m.id === assistantId ? { ...m, card: { kind: 'approval_required' } } : m)),
      );
      return;
    }

    if (event.type === 'order_tracking') {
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
      setMessages((prev) => prev.filter((m) => m.id !== assistantId || m.text.length > 0 || m.tools.length > 0));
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
    setMessages((prev) => [
      ...prev,
      { id: userId, role: 'user', text: trimmed, tools: [] },
      { id: assistantId, role: 'assistant', text: '', tools: [] },
    ]);

    if (isMockMode) {
      setMessages((prev) =>
        prev.map((m) =>
          m.id === assistantId
            ? {
                ...m,
                text: 'Local mock mode is active (EXPO_PUBLIC_USE_MOCK=true). Set EXPO_PUBLIC_API_URL to stream live responses from POST /agent/stream. Meanwhile you can browse restaurants, edit your cart, and test checkout directly.',
                tools: [
                  {
                    id: 'mock_tool_1',
                    name: 'search_restaurants',
                    argsText: '{"openOnly":true}',
                    summary: 'Mock trace (opt-in local mock mode)',
                  },
                ],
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
        setMessages((prev) => prev.filter((m) => m.id !== assistantId || m.text.length > 0 || m.tools.length > 0));
        const detail = err instanceof Error ? err.message : undefined;
        setError(getOfflineErrorPresentation('write', detail || 'Could not reach the chat stream. Check your connection and try again.'));
      }
    } finally {
      abortRef.current = null;
      sendingRef.current = false;
      resyncRef.current.setStreamActive(false);
      setStreaming(false);
    }
  };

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

        {messages.map((msg) => (
          <View key={msg.id} style={[styles.bubble, msg.role === 'user' ? styles.userBubble : styles.assistantBubble]}>
            <Text style={[styles.bubbleText, msg.role === 'user' && styles.userBubbleText]}>
              {msg.text || (streaming && msg.role === 'assistant' ? 'Thinking...' : '')}
            </Text>

            {msg.tools.length > 0 ? (
              <View style={styles.traceBox}>
                <Pressable onPress={() => toggleTrace(msg.id)}>
                  <Text style={styles.traceToggle}>
                    {expandedTraces[msg.id] ? 'Hide' : 'Show'} tool trace ({msg.tools.length})
                  </Text>
                </Pressable>
                {expandedTraces[msg.id]
                  ? msg.tools.map((tool) => (
                      <View key={tool.id} style={styles.traceRow}>
                        <Text style={styles.traceName}>{tool.name}</Text>
                        <Text style={styles.traceDetail}>args: {tool.argsText}</Text>
                        {tool.summary ? <Text style={styles.traceDetail}>result: {tool.summary}</Text> : null}
                      </View>
                    ))
                  : null}
              </View>
            ) : null}

            {msg.card?.kind === 'cart_updated' ? (
              <Pressable style={styles.inlineCard} onPress={() => router.push('/(tabs)/cart')}>
                <Text style={styles.inlineCardTitle}>
                  Cart updated{msg.card.revision ? ` (rev #${msg.card.revision})` : ''}
                </Text>
                <Text style={styles.inlineCardAction}>Open cart</Text>
              </Pressable>
            ) : null}

            {msg.card?.kind === 'approval_required' ? (
              <Pressable style={[styles.inlineCard, styles.approvalCard]} onPress={() => router.push('/checkout')}>
                <Text style={styles.inlineCardTitle}>Explicit approval required</Text>
                <Text style={styles.inlineCardAction}>Review & confirm in Checkout</Text>
              </Pressable>
            ) : null}

            {msg.card?.kind === 'order_tracking' ? (
              <Pressable
                style={[styles.inlineCard, styles.trackingCard]}
                onPress={() => router.push({ pathname: '/orders/[id]', params: { id: msg.card!.kind === 'order_tracking' ? msg.card!.orderId : '' } })}
              >
                <Text style={styles.inlineCardTitle}>
                  Order {msg.card.status}
                  {msg.card.etaMinutes ? ` • ETA ${msg.card.etaMinutes}m` : ''}
                </Text>
                <Text style={styles.inlineCardAction}>Track order</Text>
              </Pressable>
            ) : null}
          </View>
        ))}
      </ScrollView>

      <ScrollView horizontal showsHorizontalScrollIndicator={false} style={styles.quickRow} contentContainerStyle={styles.quickContent}>
        <Pressable style={styles.quickChip} onPress={handleNewChat} disabled={streaming}>
          <Text style={styles.quickText}>New chat</Text>
        </Pressable>
        {QUICK_REPLIES.map((prompt) => (
          <Pressable key={prompt} style={styles.quickChip} onPress={() => sendMessage(prompt)} disabled={streaming}>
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
          placeholderTextColor={COLORS.textMuted}
          editable={!streaming}
          onSubmitEditing={() => sendMessage(input)}
        />
        {streaming ? (
          <Pressable style={styles.cancelBtn} onPress={handleCancel}>
            <ActivityIndicator size="small" color="#FFFFFF" />
            <Text style={styles.sendText}>Stop</Text>
          </Pressable>
        ) : (
          <Pressable style={[styles.sendBtn, !input.trim() && styles.disabled]} onPress={() => sendMessage(input)} disabled={!input.trim()}>
            <Text style={styles.sendText}>Send</Text>
          </Pressable>
        )}
      </View>
    </KeyboardAvoidingView>
  );
}

const styles = StyleSheet.create({
  container: { flex: 1, backgroundColor: COLORS.bg },
  messages: { flex: 1 },
  messagesContent: { padding: 14, gap: 10 },
  bubble: {
    borderRadius: 14,
    padding: 12,
    maxWidth: '90%',
    gap: 8,
  },
  userBubble: {
    alignSelf: 'flex-end',
    backgroundColor: COLORS.primary,
  },
  assistantBubble: {
    alignSelf: 'flex-start',
    backgroundColor: COLORS.surface,
    borderWidth: 1,
    borderColor: COLORS.border,
  },
  bubbleText: { fontSize: 15, color: COLORS.text, lineHeight: 21 },
  userBubbleText: { color: '#FFFFFF' },
  traceBox: {
    backgroundColor: COLORS.surfaceMuted,
    borderRadius: 8,
    padding: 8,
    gap: 6,
  },
  traceToggle: { fontSize: 12, fontWeight: '700', color: COLORS.info },
  traceRow: { borderTopWidth: 1, borderTopColor: COLORS.border, paddingTop: 4, gap: 2 },
  traceName: { fontSize: 12, fontWeight: '700', color: COLORS.text },
  traceDetail: { fontSize: 11, color: COLORS.textMuted },
  inlineCard: {
    borderWidth: 1,
    borderColor: COLORS.primary,
    backgroundColor: COLORS.primarySoft,
    borderRadius: 8,
    padding: 10,
    flexDirection: 'row',
    justifyContent: 'space-between',
    alignItems: 'center',
    gap: 12,
  },
  approvalCard: {
    borderColor: COLORS.warning,
    backgroundColor: COLORS.warningSoft,
  },
  trackingCard: {
    borderColor: COLORS.info,
    backgroundColor: COLORS.infoSoft,
  },
  inlineCardTitle: { fontSize: 13, fontWeight: '700', color: COLORS.text },
  inlineCardAction: { fontSize: 12, fontWeight: '700', color: COLORS.primary },
  quickRow: { maxHeight: 42, borderTopWidth: 1, borderTopColor: COLORS.border, backgroundColor: COLORS.surface },
  quickContent: { paddingHorizontal: 12, alignItems: 'center', gap: 8 },
  quickChip: {
    backgroundColor: COLORS.surfaceMuted,
    paddingHorizontal: 10,
    paddingVertical: 6,
    borderRadius: 999,
  },
  quickText: { fontSize: 12, color: COLORS.text, fontWeight: '500' },
  composer: {
    flexDirection: 'row',
    padding: 10,
    gap: 8,
    backgroundColor: COLORS.surface,
    borderTopWidth: 1,
    borderTopColor: COLORS.border,
  },
  input: {
    flex: 1,
    borderWidth: 1,
    borderColor: COLORS.border,
    borderRadius: 10,
    paddingHorizontal: 12,
    paddingVertical: 10,
    fontSize: 14,
    color: COLORS.text,
  },
  sendBtn: {
    backgroundColor: COLORS.primary,
    borderRadius: 10,
    paddingHorizontal: 16,
    justifyContent: 'center',
    alignItems: 'center',
  },
  cancelBtn: {
    flexDirection: 'row',
    gap: 6,
    backgroundColor: COLORS.danger,
    borderRadius: 10,
    paddingHorizontal: 12,
    justifyContent: 'center',
    alignItems: 'center',
  },
  sendText: { color: '#FFFFFF', fontWeight: '700', fontSize: 14 },
  disabled: { opacity: 0.45 },
});

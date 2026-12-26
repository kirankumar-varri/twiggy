import React, { memo, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  ActivityIndicator,
  Animated,
  AppState,
  Easing,
  FlatList,
  KeyboardAvoidingView,
  Platform,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  TextInput,
  View,
  type ViewStyle,
} from 'react-native';
import { useFocusEffect, useNavigation, useRouter } from 'expo-router';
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
import { useSpeech } from '../../src/hooks/useSpeech.ts';
import { useVoiceInput } from '../../src/hooks/useVoiceInput.ts';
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
  const navigation = useNavigation();
  const {
    isSpeaking,
    activeMessageId: speakingMessageId,
    speechError,
    speak,
    toggleSpeak,
    stop: stopSpeech,
  } = useSpeech('en-IN');
  const [autoRead, setAutoRead] = useState(false);
  const autoReadRef = useRef(false);
  autoReadRef.current = autoRead;
  const [messages, setMessages] = useState<ChatMessage[]>([WELCOME_MESSAGE]);
  const [streaming, setStreaming] = useState(false);
  const [activeAssistantId, setActiveAssistantId] = useState<string | null>(null);
  const [statusText, setStatusText] = useState<ChatStatusText>(CHAT_STATUS_TEXT.searching);
  const [error, setError] = useState<ErrorPresentation | null>(null);
  const abortRef = useRef<AbortController | null>(null);
  const sendingRef = useRef(false);
  const streamedTextRef = useRef('');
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

  useFocusEffect(
    useCallback(() => {
      return () => {
        stopSpeech();
      };
    }, [stopSpeech]),
  );

  const toggleAutoRead = useCallback(() => {
    setAutoRead((prev) => {
      const next = !prev;
      if (!next) {
        stopSpeech();
      }
      return next;
    });
  }, [stopSpeech]);

  useEffect(() => {
    navigation.setOptions({
      headerRight: () => (
        <Pressable
          style={({ pressed }) => [
            styles.headerVoiceBtn,
            autoRead && styles.headerVoiceBtnActive,
            pressed && styles.pressed,
          ]}
          onPress={toggleAutoRead}
          accessibilityRole="switch"
          accessibilityState={{ checked: autoRead }}
          accessibilityLabel={autoRead ? 'Disable auto-read replies' : 'Enable auto-read replies'}
          {...(Platform.OS === 'web'
            ? ({ title: autoRead ? 'Auto-read replies: On' : 'Auto-read replies: Off' } as object)
            : {})}
        >
          <AppIcon
            name={autoRead ? 'volume-high' : 'volume-mute-outline'}
            size={16}
            color={autoRead ? colors.textInverse : colors.text}
          />
          <Text style={[styles.headerVoiceText, autoRead && styles.headerVoiceTextActive]}>
            {autoRead ? 'Auto-read on' : 'Auto-read'}
          </Text>
        </Pressable>
      ),
    });
  }, [autoRead, colors.text, colors.textInverse, navigation, styles, toggleAutoRead]);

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
    stopSpeech();
    sessionIdRef.current = createChatSessionId();
    setError(null);
    setActiveAssistantId(null);
    setStatusText(CHAT_STATUS_TEXT.searching);
    setMessages([WELCOME_MESSAGE]);
  }, [stopSpeech]);

  const handleEvent = useCallback((assistantId: string, event: AgentStreamEvent) => {
    if (event.type === 'token') {
      const chunk = typeof event.data.text === 'string' ? event.data.text : '';
      if (!chunk) return;
      const safeChunk = toSafePlainText(chunk, 1000);
      streamedTextRef.current += safeChunk;
      setMessages((prev) =>
        prev.map((m) => (m.id === assistantId ? { ...m, text: m.text + safeChunk } : m)),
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
    streamedTextRef.current = '';
    const userId = `u_${Date.now()}`;
    const assistantId = `a_${Date.now() + 1}`;
    setStatusText(mapToolEventToStatusText());
    setMessages((prev) => [
      ...prev,
      { id: userId, role: 'user', text: trimmed },
      { id: assistantId, role: 'assistant', text: '' },
    ]);

    if (isMockMode) {
      const mockReply =
        'Local mock mode is active (EXPO_PUBLIC_USE_MOCK=true). Set EXPO_PUBLIC_API_URL to stream live responses. Meanwhile you can browse restaurants, edit your cart, and test checkout directly.';
      setMessages((prev) =>
        prev.map((m) =>
          m.id === assistantId
            ? {
                ...m,
                text: mockReply,
                card: { kind: 'cart_updated' },
              }
            : m,
        ),
      );
      if (autoReadRef.current) {
        speak(assistantId, mockReply);
      }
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
      if (!controller.signal.aborted && autoReadRef.current && streamedTextRef.current.trim()) {
        speak(assistantId, streamedTextRef.current);
      }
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
  }, [apiBaseUrl, handleEvent, isApiConfigured, isMockMode, signOut, speak, streaming, tokenStore]);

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
        isSpeakingThis={isSpeaking && speakingMessageId === item.id}
        statusText={statusText}
        colors={colors}
        styles={styles}
        onToggleSpeak={toggleSpeak}
        onOpenCart={handleOpenCart}
        onOpenCheckout={handleOpenCheckout}
        onOpenOrder={handleOpenOrder}
      />
    ),
    [
      activeAssistantId,
      colors,
      handleOpenCart,
      handleOpenCheckout,
      handleOpenOrder,
      isSpeaking,
      speakingMessageId,
      statusText,
      streaming,
      styles,
      toggleSpeak,
    ],
  );

  const listHeader = useMemo(() => {
    if (!needsAllergenProfile && !(!isApiConfigured && !isMockMode) && !error && !speechError) {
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

        {speechError ? (
          <View style={styles.voiceNoticeRow}>
            <AppIcon name="volume-mute-outline" size={14} color={colors.warningText} />
            <Text style={styles.voiceNoticeText}>{speechError}</Text>
          </View>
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
  }, [colors.warningText, error, isApiConfigured, isMockMode, needsAllergenProfile, router, speechError, styles.headerStack, styles.voiceNoticeRow, styles.voiceNoticeText]);

  const listExtraData = `${streaming ? `${activeAssistantId}:${statusText}` : ''}|${isSpeaking ? speakingMessageId ?? '' : ''}`;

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
        extraData={listExtraData}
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
  isSpeakingThis,
  statusText,
  colors,
  styles,
  onToggleSpeak,
  onOpenCart,
  onOpenCheckout,
  onOpenOrder,
}: {
  msg: ChatMessage;
  isActiveAssistant: boolean;
  isSpeakingThis: boolean;
  statusText: ChatStatusText;
  colors: ThemeColors;
  styles: ReturnType<typeof createStyles>;
  onToggleSpeak: (messageId: string, text: string) => void;
  onOpenCart: () => void;
  onOpenCheckout: () => void;
  onOpenOrder: (orderId: string) => void;
}) {
  const isUser = msg.role === 'user';
  const showSpeakBtn = !isUser && msg.text.length > 0 && !isActiveAssistant;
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

        {showSpeakBtn ? (
          <View style={styles.messageActions}>
            <Pressable
              style={({ pressed }) => [
                styles.speakBtn,
                isSpeakingThis && styles.speakBtnActive,
                pressed && styles.pressed,
              ]}
              onPress={() => onToggleSpeak(msg.id, msg.text)}
              accessibilityRole="button"
              accessibilityLabel={isSpeakingThis ? 'Stop reading message aloud' : 'Read message aloud'}
              {...(Platform.OS === 'web'
                ? ({ title: isSpeakingThis ? 'Stop speaking' : 'Read aloud' } as object)
                : {})}
            >
              <AppIcon
                name={isSpeakingThis ? 'stop-circle-outline' : 'volume-medium-outline'}
                size={14}
                color={isSpeakingThis ? colors.primaryText : colors.textMuted}
              />
              <Text style={[styles.speakBtnText, isSpeakingThis && styles.speakBtnTextActive]}>
                {isSpeakingThis ? 'Stop' : 'Listen'}
              </Text>
            </Pressable>
          </View>
        ) : null}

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
  const [unsupportedToast, setUnsupportedToast] = useState<string | null>(null);
  const pulse = useRef(new Animated.Value(0)).current;
  const isWeb = Platform.OS === 'web';

  const {
    supported: voiceSupported,
    isListening,
    error: voiceError,
    unsupportedReason,
    toggleListening,
    stopListening,
    clearError,
  } = useVoiceInput({
    language: 'en-IN',
    onTranscript: (text) => {
      setInput(text);
    },
  });

  useEffect(() => {
    if (streaming && isListening) {
      stopListening();
    }
  }, [isListening, stopListening, streaming]);

  useEffect(() => {
    if (isWeb || !isListening) {
      pulse.setValue(0);
      return;
    }
    const anim = Animated.loop(
      Animated.sequence([
        Animated.timing(pulse, {
          toValue: 1,
          duration: 580,
          easing: Easing.inOut(Easing.ease),
          useNativeDriver: true,
        }),
        Animated.timing(pulse, {
          toValue: 0,
          duration: 580,
          easing: Easing.inOut(Easing.ease),
          useNativeDriver: true,
        }),
      ]),
    );
    anim.start();
    return () => anim.stop();
  }, [isListening, isWeb, pulse]);

  const canSend = Boolean(input.trim()) && !streaming;

  const submit = () => {
    const trimmed = input.trim();
    if (!trimmed || streaming) return;
    if (isListening) {
      stopListening();
    }
    clearError();
    setInput('');
    onSend(trimmed);
  };

  const handleMicPress = () => {
    if (streaming) return;
    if (!voiceSupported) {
      setUnsupportedToast(
        unsupportedReason ?? 'Voice input is not supported in this browser.',
      );
      return;
    }
    setUnsupportedToast(null);
    toggleListening(input);
  };

  const bannerText = isListening
    ? 'Listening… speak your order and tap mic to stop.'
    : voiceError ?? unsupportedToast;

  const nativePulseStyle = !isWeb && isListening
    ? {
        transform: [
          {
            scale: pulse.interpolate({
              inputRange: [0, 1],
              outputRange: [1, 1.09],
            }),
          },
        ],
        opacity: pulse.interpolate({
          inputRange: [0, 1],
          outputRange: [1, 0.82],
        }),
      }
    : undefined;

  return (
    <View style={styles.composerWrap}>
      {bannerText ? (
        <View
          style={[
            styles.voiceStatusBar,
            isListening && styles.voiceStatusListening,
            !isListening && Boolean(voiceError || unsupportedToast) && styles.voiceStatusError,
          ]}
          accessibilityLiveRegion="polite"
        >
          <AppIcon
            name={isListening ? 'mic' : 'information-circle-outline'}
            size={14}
            color={isListening ? colors.dangerText : colors.warningText}
          />
          <Text
            style={[
              styles.voiceStatusText,
              isListening ? styles.voiceStatusTextListening : styles.voiceStatusTextWarning,
            ]}
          >
            {bannerText}
          </Text>
          {!isListening && (voiceError || unsupportedToast) ? (
            <Pressable
              onPress={() => {
                clearError();
                setUnsupportedToast(null);
              }}
              hitSlop={8}
              style={WEB_INTERACTIVE}
              accessibilityRole="button"
              accessibilityLabel="Dismiss voice message"
            >
              <AppIcon name="close" size={14} color={colors.textMuted} />
            </Pressable>
          ) : null}
        </View>
      ) : null}

      <View style={styles.composer}>
        <TextInput
          style={styles.input}
          value={input}
          onChangeText={(text) => {
            if (isListening) stopListening();
            setInput(text);
          }}
          placeholder={isListening ? 'Listening…' : 'Ask Genie for safe dishes or cart...'}
          placeholderTextColor={isListening ? colors.dangerText : colors.textMuted}
          editable={!streaming}
          returnKeyType="send"
          onSubmitEditing={submit}
        />

        <Animated.View style={[isWeb && isListening && styles.micPulseWeb, nativePulseStyle]}>
          <Pressable
            style={({ pressed }) => [
              styles.micBtn,
              isListening && styles.micBtnActive,
              (!voiceSupported || streaming) && styles.disabled,
              pressed && !streaming && styles.pressed,
            ]}
            onPress={handleMicPress}
            disabled={streaming}
            accessibilityRole="button"
            accessibilityState={{ busy: isListening, disabled: streaming || !voiceSupported }}
            accessibilityLabel={
              !voiceSupported
                ? 'Voice input unavailable in this browser'
                : isListening
                  ? 'Stop voice input'
                  : 'Start voice input'
            }
            {...(isWeb
              ? ({
                  title: !voiceSupported
                    ? unsupportedReason ?? 'Voice input unavailable'
                    : isListening
                      ? 'Listening — tap to stop'
                      : 'Speak your message (en-IN)',
                } as object)
              : {})}
          >
            <AppIcon
              name={!voiceSupported ? 'mic-off-outline' : isListening ? 'mic' : 'mic-outline'}
              size={18}
              color={isListening ? colors.textInverse : colors.text}
            />
          </Pressable>
        </Animated.View>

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
    </View>
  );
});

function createStyles(colors: ThemeColors) {
  return StyleSheet.create({
    container: { flex: 1, backgroundColor: colors.bg },
    messages: { flex: 1 },
    messagesContent: { padding: SPACE.lg, gap: SPACE.md, paddingBottom: SPACE.xl },
    headerStack: { gap: SPACE.md, marginBottom: SPACE.xs },
    headerVoiceBtn: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: 5,
      marginRight: SPACE.md,
      paddingHorizontal: 10,
      paddingVertical: 6,
      borderRadius: RADII.pill,
      borderWidth: 1,
      borderColor: colors.border,
      backgroundColor: colors.surfaceMuted,
      ...WEB_INTERACTIVE,
    },
    headerVoiceBtnActive: {
      backgroundColor: colors.primary,
      borderColor: colors.primary,
    },
    headerVoiceText: {
      fontSize: 11.5,
      fontWeight: '700',
      color: colors.text,
    },
    headerVoiceTextActive: {
      color: colors.textInverse,
    },
    voiceNoticeRow: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: 6,
      backgroundColor: colors.warningSoft,
      borderWidth: 1,
      borderColor: colors.warningBorder,
      borderRadius: RADII.sm,
      paddingHorizontal: SPACE.md,
      paddingVertical: SPACE.sm,
    },
    voiceNoticeText: {
      flex: 1,
      fontSize: 12,
      color: colors.warningText,
      fontWeight: '600',
    },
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
    messageActions: {
      flexDirection: 'row',
      alignItems: 'center',
      justifyContent: 'flex-start',
      marginTop: -2,
    },
    speakBtn: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: 4,
      paddingHorizontal: 8,
      paddingVertical: 4,
      borderRadius: RADII.pill,
      borderWidth: 1,
      borderColor: colors.border,
      backgroundColor: colors.surfaceMuted,
      ...WEB_INTERACTIVE,
    },
    speakBtnActive: {
      borderColor: colors.primaryBorder,
      backgroundColor: colors.primarySoft,
    },
    speakBtnText: {
      fontSize: 11.5,
      fontWeight: '600',
      color: colors.textMuted,
    },
    speakBtnTextActive: {
      color: colors.primaryText,
      fontWeight: '700',
    },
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
    composerWrap: {
      backgroundColor: colors.surface,
      borderTopWidth: 1,
      borderTopColor: colors.border,
    },
    voiceStatusBar: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: 6,
      paddingHorizontal: SPACE.md,
      paddingVertical: 6,
      borderBottomWidth: 1,
      borderBottomColor: colors.border,
    },
    voiceStatusListening: {
      backgroundColor: colors.dangerSoft,
    },
    voiceStatusError: {
      backgroundColor: colors.warningSoft,
    },
    voiceStatusText: {
      flex: 1,
      fontSize: 12,
      fontWeight: '600',
    },
    voiceStatusTextListening: {
      color: colors.dangerText,
    },
    voiceStatusTextWarning: {
      color: colors.warningText,
    },
    composer: {
      flexDirection: 'row',
      alignItems: 'center',
      padding: SPACE.sm + 2,
      gap: SPACE.sm,
      backgroundColor: colors.surface,
    },
    micBtn: {
      width: TOUCH_TARGET,
      height: TOUCH_TARGET,
      borderRadius: TOUCH_TARGET / 2,
      borderWidth: 1,
      borderColor: colors.borderStrong,
      backgroundColor: colors.surfaceMuted,
      justifyContent: 'center',
      alignItems: 'center',
      ...WEB_INTERACTIVE,
    },
    micBtnActive: {
      backgroundColor: colors.danger,
      borderColor: colors.danger,
    },
    micPulseWeb:
      Platform.OS === 'web'
        ? ({
            animationName: 'twiggyMicPulse',
            animationDuration: '1.15s',
            animationTimingFunction: 'ease-in-out',
            animationIterationCount: 'infinite',
            willChange: 'transform, opacity',
          } as unknown as ViewStyle)
        : {},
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

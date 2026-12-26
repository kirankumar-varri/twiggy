import { useCallback, useEffect, useRef, useState } from 'react';
import * as Speech from 'expo-speech';
import { stripMarkdownForSpeech } from '../domain/speechText.ts';

export interface UseSpeechResult {
  isSpeaking: boolean;
  activeMessageId: string | null;
  speechError: string | null;
  speak: (messageId: string, rawText: string) => void;
  toggleSpeak: (messageId: string, rawText: string) => void;
  stop: () => void;
}

const DEFAULT_SPEECH_LANG = 'en-IN';

export function useSpeech(language: string = DEFAULT_SPEECH_LANG): UseSpeechResult {
  const [isSpeaking, setIsSpeaking] = useState(false);
  const [activeMessageId, setActiveMessageId] = useState<string | null>(null);
  const [speechError, setSpeechError] = useState<string | null>(null);

  // Monotonic counter prevents stale onDone/onStopped callbacks from clearing
  // state after a newer message has already started speaking.
  const tokenRef = useRef(0);
  const mountedRef = useRef(true);
  const activeIdRef = useRef<string | null>(null);
  const speakingRef = useRef(false);

  const safeClearState = useCallback((expectedToken: number) => {
    if (!mountedRef.current || tokenRef.current !== expectedToken) return;
    speakingRef.current = false;
    activeIdRef.current = null;
    setIsSpeaking(false);
    setActiveMessageId(null);
  }, []);

  const stop = useCallback(() => {
    tokenRef.current += 1;
    speakingRef.current = false;
    activeIdRef.current = null;
    if (mountedRef.current) {
      setIsSpeaking(false);
      setActiveMessageId(null);
    }
    try {
      const maybePromise = Speech.stop() as unknown;
      if (maybePromise && typeof (maybePromise as Promise<void>).catch === 'function') {
        (maybePromise as Promise<void>).catch(() => undefined);
      }
    } catch {
      // Ignore stop failures on platforms without speech synthesis support.
    }
  }, []);

  const speak = useCallback(
    (messageId: string, rawText: string) => {
      const cleaned = stripMarkdownForSpeech(rawText);
      if (!cleaned) {
        stop();
        return;
      }

      // Stop any previous utterance first and issue a fresh token.
      tokenRef.current += 1;
      const myToken = tokenRef.current;

      try {
        const maybePromise = Speech.stop() as unknown;
        if (maybePromise && typeof (maybePromise as Promise<void>).catch === 'function') {
          (maybePromise as Promise<void>).catch(() => undefined);
        }
      } catch {
        // Proceed to speak attempt below.
      }

      speakingRef.current = true;
      activeIdRef.current = messageId;
      if (mountedRef.current) {
        setSpeechError(null);
        setActiveMessageId(messageId);
        setIsSpeaking(true);
      }

      try {
        Speech.speak(cleaned, {
          language,
          rate: 1.0,
          pitch: 1.0,
          onDone: () => safeClearState(myToken),
          onStopped: () => safeClearState(myToken),
          onError: () => {
            if (mountedRef.current && tokenRef.current === myToken) {
              setSpeechError('Voice playback is unavailable on this device.');
            }
            safeClearState(myToken);
          },
        });
      } catch {
        if (mountedRef.current && tokenRef.current === myToken) {
          setSpeechError('Voice playback is unavailable on this device.');
        }
        safeClearState(myToken);
      }
    },
    [language, safeClearState, stop],
  );

  const toggleSpeak = useCallback(
    (messageId: string, rawText: string) => {
      if (speakingRef.current && activeIdRef.current === messageId) {
        stop();
        return;
      }
      speak(messageId, rawText);
    },
    [speak, stop],
  );

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      tokenRef.current += 1;
      try {
        const maybePromise = Speech.stop() as unknown;
        if (maybePromise && typeof (maybePromise as Promise<void>).catch === 'function') {
          (maybePromise as Promise<void>).catch(() => undefined);
        }
      } catch {
        // Ignore cleanup errors.
      }
    };
  }, []);

  return {
    isSpeaking,
    activeMessageId,
    speechError,
    speak,
    toggleSpeak,
    stop,
  };
}

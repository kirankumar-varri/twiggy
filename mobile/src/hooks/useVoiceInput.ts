import { useCallback, useEffect, useRef, useState } from 'react';
import { Platform } from 'react-native';

interface WebSpeechAlternative {
  transcript: string;
}

interface WebSpeechResult {
  isFinal: boolean;
  length: number;
  [index: number]: WebSpeechAlternative | undefined;
}

interface WebSpeechResultList {
  length: number;
  [index: number]: WebSpeechResult | undefined;
}

interface WebSpeechRecognitionEvent {
  resultIndex: number;
  results: WebSpeechResultList;
}

interface WebSpeechRecognitionErrorEvent {
  error: string;
  message?: string;
}

interface WebSpeechRecognition {
  lang: string;
  continuous: boolean;
  interimResults: boolean;
  onstart: (() => void) | null;
  onresult: ((event: WebSpeechRecognitionEvent) => void) | null;
  onerror: ((event: WebSpeechRecognitionErrorEvent) => void) | null;
  onend: (() => void) | null;
  start: () => void;
  stop: () => void;
  abort: () => void;
}

type WebSpeechRecognitionCtor = new () => WebSpeechRecognition;

function getWebSpeechRecognitionCtor(): WebSpeechRecognitionCtor | null {
  if (Platform.OS !== 'web' || typeof window === 'undefined') return null;
  const win = window as unknown as {
    SpeechRecognition?: WebSpeechRecognitionCtor;
    webkitSpeechRecognition?: WebSpeechRecognitionCtor;
  };
  return win.SpeechRecognition ?? win.webkitSpeechRecognition ?? null;
}

function mapRecognitionError(code: string): string {
  switch (code) {
    case 'not-allowed':
    case 'service-not-allowed':
      return 'Microphone access was denied. Allow mic permission in browser settings and try again.';
    case 'no-speech':
      return 'No speech detected. Tap the mic and try speaking again.';
    case 'audio-capture':
      return 'No microphone was found on this device.';
    case 'network':
      return 'Voice input lost its network connection. Try again.';
    default:
      return 'Could not capture voice input. Please try again.';
  }
}

export interface UseVoiceInputOptions {
  language?: string;
  onTranscript: (text: string) => void;
}

export interface UseVoiceInputResult {
  supported: boolean;
  isListening: boolean;
  error: string | null;
  unsupportedReason: string | null;
  startListening: (baseText?: string) => void;
  stopListening: () => void;
  toggleListening: (baseText?: string) => void;
  clearError: () => void;
}

const WEB_UNSUPPORTED_MSG =
  'Voice input is not supported in this browser. Try Chrome, Edge, or Safari.';
const NATIVE_UNSUPPORTED_MSG =
  'Voice input on native builds requires expo-speech-recognition@1.1.1 in a dev/EAS build.';

export function useVoiceInput({
  language = 'en-IN',
  onTranscript,
}: UseVoiceInputOptions): UseVoiceInputResult {
  const [supported] = useState<boolean>(() => Boolean(getWebSpeechRecognitionCtor()));
  const [isListening, setIsListening] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const recognitionRef = useRef<WebSpeechRecognition | null>(null);
  const onTranscriptRef = useRef(onTranscript);
  const manualStopRef = useRef(false);
  const mountedRef = useRef(true);
  const listeningRef = useRef(false);
  const baseTextRef = useRef('');
  const finalSegmentsRef = useRef('');
  const heardAnySpeechRef = useRef(false);

  onTranscriptRef.current = onTranscript;

  const stopListening = useCallback(() => {
    manualStopRef.current = true;
    const rec = recognitionRef.current;
    recognitionRef.current = null;
    listeningRef.current = false;
    if (mountedRef.current) {
      setIsListening(false);
    }
    if (rec) {
      try {
        rec.stop();
      } catch {
        try {
          rec.abort();
        } catch {
          // Ignore teardown errors.
        }
      }
    }
  }, []);

  const startListening = useCallback(
    (baseText: string = '') => {
      const Ctor = getWebSpeechRecognitionCtor();
      if (!Ctor) {
        if (mountedRef.current) {
          setError(Platform.OS === 'web' ? WEB_UNSUPPORTED_MSG : NATIVE_UNSUPPORTED_MSG);
        }
        return;
      }

      if (listeningRef.current) {
        stopListening();
      }

      manualStopRef.current = false;
      baseTextRef.current = baseText.trimEnd();
      finalSegmentsRef.current = '';
      heardAnySpeechRef.current = false;
      if (mountedRef.current) {
        setError(null);
      }

      const rec = new Ctor();
      rec.lang = language;
      rec.continuous = true;
      rec.interimResults = true;

      rec.onstart = () => {
        if (!mountedRef.current || recognitionRef.current !== rec) return;
        listeningRef.current = true;
        setIsListening(true);
      };

      rec.onresult = (event: WebSpeechRecognitionEvent) => {
        if (!mountedRef.current || recognitionRef.current !== rec) return;
        let finalText = '';
        let interim = '';

        // Rebuild from index 0 to avoid duplicate final segments on Android Chrome.
        for (let i = 0; i < event.results.length; i += 1) {
          const result = event.results[i];
          const alt = result?.[0];
          if (!result || !alt) continue;
          const chunk = alt.transcript;
          if (!chunk) continue;
          if (result.isFinal) {
            finalText += ` ${chunk}`;
          } else {
            interim += ` ${chunk}`;
          }
        }

        finalSegmentsRef.current = finalText.replace(/\s+/g, ' ').trim();
        const spoken = `${finalSegmentsRef.current} ${interim}`.replace(/\s+/g, ' ').trim();
        if (spoken) {
          heardAnySpeechRef.current = true;
          const prefix = baseTextRef.current;
          const combined = prefix ? `${prefix} ${spoken}` : spoken;
          onTranscriptRef.current(combined);
        }
      };

      rec.onerror = (event: WebSpeechRecognitionErrorEvent) => {
        if (!mountedRef.current || recognitionRef.current !== rec) return;
        if (event.error === 'aborted' && manualStopRef.current) {
          return;
        }
        setError(mapRecognitionError(event.error));
      };

      rec.onend = () => {
        if (recognitionRef.current === rec) {
          recognitionRef.current = null;
        }
        listeningRef.current = false;
        if (!mountedRef.current) return;
        setIsListening(false);
        if (!manualStopRef.current && !heardAnySpeechRef.current) {
          setError((prev) => prev ?? 'No speech detected. Tap the mic and try speaking again.');
        }
      };

      recognitionRef.current = rec;
      try {
        rec.start();
      } catch {
        recognitionRef.current = null;
        listeningRef.current = false;
        if (mountedRef.current) {
          setIsListening(false);
          setError('Could not start microphone. Check browser permissions and try again.');
        }
      }
    },
    [language, stopListening],
  );

  const toggleListening = useCallback(
    (baseText: string = '') => {
      if (listeningRef.current) {
        stopListening();
      } else {
        startListening(baseText);
      }
    },
    [startListening, stopListening],
  );

  const clearError = useCallback(() => setError(null), []);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      manualStopRef.current = true;
      const rec = recognitionRef.current;
      recognitionRef.current = null;
      listeningRef.current = false;
      if (rec) {
        try {
          rec.abort();
        } catch {
          // Ignore unmount abort errors.
        }
      }
    };
  }, []);

  return {
    supported,
    isListening,
    error,
    unsupportedReason: supported
      ? null
      : Platform.OS === 'web'
        ? WEB_UNSUPPORTED_MSG
        : NATIVE_UNSUPPORTED_MSG,
    startListening,
    stopListening,
    toggleListening,
    clearError,
  };
}

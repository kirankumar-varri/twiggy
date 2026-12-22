/**
 * SSE streaming client for POST /agent/stream (ADR 0002).
 * Uses `expo/fetch` + `ReadableStream` + `TextDecoder({ stream: true })`.
 * Handles arbitrary chunk splits, multibyte UTF-8 across boundaries, `: ping` heartbeats,
 * AbortController cancellation, and app-foreground re-sync hooks.
 */

import type { ErrorCode } from '../graphql/types.ts';

export type AgentEventType =
  | 'token'
  | 'tool_call'
  | 'tool_result'
  | 'cart_updated'
  | 'approval_required'
  | 'order_tracking'
  | 'final'
  | 'error';

export interface AgentStreamEvent {
  type: AgentEventType;
  data: Record<string, unknown>;
  rawData: string;
}

export interface StreamFetchResponse {
  ok: boolean;
  status: number;
  text?(): Promise<string>;
  body: {
    getReader(): {
      read(): Promise<{ done: boolean; value?: Uint8Array }>;
      releaseLock?(): void;
    };
  } | null;
}

export function createChatSessionId(): string {
  const rand = Math.random().toString(36).slice(2, 10);
  return `chat_${Date.now()}_${rand}`;
}

export type StreamFetchFn = (
  url: string,
  init: {
    method: string;
    headers: Record<string, string>;
    body: string;
    signal?: AbortSignal;
  },
) => Promise<StreamFetchResponse>;

export interface StreamAgentChatParams {
  url: string;
  accessToken: string;
  message: string;
  sessionId?: string;
  signal?: AbortSignal;
  fetchImpl?: StreamFetchFn;
  onEvent: (event: AgentStreamEvent) => void;
  onUnauthorized?: () => Promise<void> | void;
}

function getExpoFetch(): StreamFetchFn {
  // eslint-disable-next-line @typescript-eslint/no-require-imports
  const expoFetch = require('expo/fetch') as { fetch: StreamFetchFn };
  return expoFetch.fetch;
}

/**
 * Incremental SSE frame parser compliant with WHATWG EventSource framing.
 * Silently ignores comment lines starting with ":" (e.g., ": ping").
 */
export class SSEParser {
  private readonly decoder = new TextDecoder('utf-8');
  private buffer = '';

  push(chunk: Uint8Array): AgentStreamEvent[] {
    this.buffer += this.decoder.decode(chunk, { stream: true });
    return this.drainFrames(false);
  }

  flush(): AgentStreamEvent[] {
    this.buffer += this.decoder.decode();
    return this.drainFrames(true);
  }

  private drainFrames(finalFlush: boolean): AgentStreamEvent[] {
    const events: AgentStreamEvent[] = [];
    // Normalize CRLF and bare CR to LF without losing incomplete trailing CR.
    let normalized = this.buffer.replace(/\r\n/g, '\n');
    if (finalFlush) {
      normalized = normalized.replace(/\r/g, '\n');
    } else if (normalized.endsWith('\r')) {
      this.buffer = normalized;
      return events;
    }

    const parts = normalized.split('\n\n');
    if (finalFlush) {
      this.buffer = '';
    } else {
      this.buffer = parts.pop() ?? '';
    }

    for (const frame of parts) {
      const parsed = this.parseFrame(frame);
      if (parsed) events.push(parsed);
    }
    return events;
  }

  private parseFrame(frame: string): AgentStreamEvent | null {
    if (!frame.trim()) return null;

    let eventType: string | null = null;
    const dataLines: string[] = [];

    for (const line of frame.split('\n')) {
      if (line.startsWith(':')) {
        // Keep-alive heartbeat or comment line (e.g., ": ping").
        continue;
      }
      const colonIdx = line.indexOf(':');
      const field = colonIdx === -1 ? line : line.slice(0, colonIdx);
      let value = colonIdx === -1 ? '' : line.slice(colonIdx + 1);
      if (value.startsWith(' ')) value = value.slice(1);

      if (field === 'event') {
        eventType = value.trim();
      } else if (field === 'data') {
        dataLines.push(value);
      }
    }

    if (dataLines.length === 0) return null;
    const rawData = dataLines.join('\n');
    let data: Record<string, unknown>;
    try {
      const parsed: unknown = JSON.parse(rawData);
      data = parsed && typeof parsed === 'object' && !Array.isArray(parsed)
        ? (parsed as Record<string, unknown>)
        : { value: parsed };
    } catch {
      data = { text: rawData };
    }

    const resolvedType = (eventType || 'token') as AgentEventType;
    return { type: resolvedType, data, rawData };
  }
}

export async function consumeSSEStream(
  body: NonNullable<StreamFetchResponse['body']>,
  onEvent: (event: AgentStreamEvent) => void,
  signal?: AbortSignal,
): Promise<void> {
  const reader = body.getReader();
  const parser = new SSEParser();
  try {
    while (true) {
      if (signal?.aborted) break;
      const { done, value } = await reader.read();
      if (signal?.aborted || done) break;
      if (value && value.byteLength > 0) {
        const events = parser.push(value);
        for (const event of events) {
          if (signal?.aborted) break;
          onEvent(event);
        }
      }
    }
    if (!signal?.aborted) {
      for (const event of parser.flush()) {
        onEvent(event);
      }
    }
  } finally {
    reader.releaseLock?.();
  }
}

export async function streamAgentChat(params: StreamAgentChatParams): Promise<void> {
  const fetchFn = params.fetchImpl ?? getExpoFetch();
  const sessionId = params.sessionId?.trim() || createChatSessionId();
  const response = await fetchFn(params.url, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Accept: 'text/event-stream',
      Authorization: `Bearer ${params.accessToken}`,
    },
    body: JSON.stringify({
      message: params.message,
      session_id: sessionId,
    }),
    signal: params.signal,
  });

  if (response.status === 401) {
    await params.onUnauthorized?.();
    const errorCode: ErrorCode = 'UNAUTHENTICATED';
    params.onEvent({
      type: 'error',
      data: { code: errorCode, message: 'Session expired. Please sign in again.' },
      rawData: JSON.stringify({ code: errorCode }),
    });
    return;
  }

  if (!response.ok || !response.body) {
    let detail = '';
    if (typeof response.text === 'function') {
      try {
        const rawText = (await response.text()).trim();
        if (rawText.length > 0 && rawText.length <= 240) {
          detail = rawText;
        }
      } catch {
        // Ignore error-body read failures.
      }
    }
    const errorCode: ErrorCode =
      response.status === 400
        ? 'VALIDATION_ERROR'
        : response.status === 429
          ? 'RATE_LIMITED'
          : 'INTERNAL';
    const message = detail ? `Chat stream failed (${response.status}): ${detail}` : `Chat stream failed (${response.status}).`;
    params.onEvent({
      type: 'error',
      data: { code: errorCode, message },
      rawData: JSON.stringify({ code: errorCode, status: response.status }),
    });
    return;
  }

  await consumeSSEStream(response.body, params.onEvent, params.signal);
}

/**
 * Coordinates re-syncing cart/order state when the mobile app returns from background
 * after iOS/Android suspends an active SSE stream (ADR 0002).
 */
export function createForegroundResyncController(onResync: () => Promise<void> | void) {
  let streamActive = false;
  let needsResync = false;

  return {
    setStreamActive(active: boolean) {
      streamActive = active;
    },
    async handleAppStateChange(nextState: string) {
      if (nextState === 'background' || nextState === 'inactive') {
        if (streamActive) {
          needsResync = true;
        }
        return;
      }
      if (nextState === 'active' && needsResync) {
        needsResync = false;
        await onResync();
      }
    },
  };
}

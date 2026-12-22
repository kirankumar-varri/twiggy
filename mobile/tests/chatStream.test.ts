import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import {
  SSEParser,
  consumeSSEStream,
  createForegroundResyncController,
  type AgentStreamEvent,
} from '../src/api/chatStream.ts';

function chunkBytes(input: string, chunkSize: number): Uint8Array[] {
  const bytes = new TextEncoder().encode(input);
  const chunks: Uint8Array[] = [];
  for (let i = 0; i < bytes.length; i += chunkSize) {
    chunks.push(bytes.slice(i, i + chunkSize));
  }
  return chunks;
}

describe('chatStream SSE parser (ADR 0002)', () => {
  it('handles arbitrary 1-byte chunk splits and multibyte UTF-8 characters', () => {
    const raw =
      ': ping\n\n' +
      'event: token\ndata: {"text":"नमस्ते! Total ₹299.00"}\n\n' +
      'event: tool_call\ndata: {"name":"search_restaurants","args":{"city":"Pune"}}\n\n' +
      ': keep-alive\n\n' +
      'event: tool_result\ndata: {"name":"search_restaurants","summary":"5 open"}\n\n' +
      'event: error\ndata: {"code":"ALLERGEN_CONFLICT","message":"Contains peanut"}\n\n' +
      'event: final\ndata: {"done":true}\n\n';

    const parser = new SSEParser();
    const events: AgentStreamEvent[] = [];
    for (const byteChunk of chunkBytes(raw, 1)) {
      events.push(...parser.push(byteChunk));
    }
    events.push(...parser.flush());

    assert.equal(events.length, 5);
    assert.equal(events[0]?.type, 'token');
    assert.equal(events[0]?.data.text, 'नमस्ते! Total ₹299.00');
    assert.equal(events[1]?.type, 'tool_call');
    assert.equal(events[1]?.data.name, 'search_restaurants');
    assert.equal(events[2]?.type, 'tool_result');
    assert.equal(events[3]?.type, 'error');
    assert.equal(events[3]?.data.code, 'ALLERGEN_CONFLICT');
    assert.equal(events[4]?.type, 'final');
    assert.equal(events[4]?.data.done, true);
  });

  it('ignores comment-only ping frames and normalizes CRLF line endings', async () => {
    const raw = ': ping\r\n\r\nevent: cart_updated\r\ndata: {"revision":4}\r\n\r\nevent: final\r\ndata: {"ok":true}\r\n\r\n';
    const chunks = chunkBytes(raw, 7);
    let idx = 0;

    const events: AgentStreamEvent[] = [];
    await consumeSSEStream(
      {
        getReader() {
          return {
            async read() {
              if (idx >= chunks.length) return { done: true };
              return { done: false, value: chunks[idx++] };
            },
          };
        },
      },
      (ev) => events.push(ev),
    );

    assert.equal(events.length, 2);
    assert.equal(events[0]?.type, 'cart_updated');
    assert.equal(events[0]?.data.revision, 4);
    assert.equal(events[1]?.type, 'final');
  });

  it('stops consuming when AbortController cancels the stream', async () => {
    const controller = new AbortController();
    const events: AgentStreamEvent[] = [];
    const chunks = [
      new TextEncoder().encode('event: token\ndata: {"text":"first"}\n\n'),
      new TextEncoder().encode('event: token\ndata: {"text":"second"}\n\n'),
    ];
    let idx = 0;

    await consumeSSEStream(
      {
        getReader() {
          return {
            async read() {
              if (idx >= chunks.length) return { done: true };
              const val = chunks[idx++];
              if (idx === 1) controller.abort();
              return { done: false, value: val };
            },
          };
        },
      },
      (ev) => events.push(ev),
      controller.signal,
    );

    assert.equal(events.length, 0);
  });

  it('triggers background re-sync only when a stream was active', async () => {
    let resyncCount = 0;
    const ctrl = createForegroundResyncController(() => {
      resyncCount += 1;
    });

    await ctrl.handleAppStateChange('background');
    await ctrl.handleAppStateChange('active');
    assert.equal(resyncCount, 0);

    ctrl.setStreamActive(true);
    await ctrl.handleAppStateChange('background');
    await ctrl.handleAppStateChange('active');
    assert.equal(resyncCount, 1);

    await ctrl.handleAppStateChange('active');
    assert.equal(resyncCount, 1);
  });

  it('parses inline order_tracking SSE frames', () => {
    const raw =
      'event: order_tracking\n' +
      'data: {"order_id":"ord_123","status":"PREPARING","eta_minutes":24,"cancellable":true}\n\n';
    const parser = new SSEParser();
    const events = [...parser.push(new TextEncoder().encode(raw)), ...parser.flush()];
    assert.equal(events.length, 1);
    assert.equal(events[0]?.type, 'order_tracking');
    assert.equal(events[0]?.data.order_id, 'ord_123');
    assert.equal(events[0]?.data.status, 'PREPARING');
    assert.equal(events[0]?.data.cancellable, true);
  });
});

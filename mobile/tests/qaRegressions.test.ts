import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { streamAgentChat, type AgentStreamEvent } from '../src/api/chatStream.ts';
import { OPERATIONS } from '../src/graphql/operations.ts';

function measureGraphQLComplexity(query: string): { maxDepth: number; complexity: number } {
  const keywords = new Set(['query', 'mutation', 'subscription', 'fragment', 'on', 'true', 'false', 'null']);
  const tokens: Array<{ kind: string; val: string }> = [];
  let i = 0;
  while (i < query.length) {
    const ch = query[i]!;
    if (/\s|,/.test(ch)) {
      i++;
      continue;
    }
    if (ch === '#') {
      while (i < query.length && query[i] !== '\n') i++;
      continue;
    }
    if (ch === '{' || ch === '}' || ch === '(' || ch === ')' || ch === ':') {
      tokens.push({ kind: ch, val: ch });
      i++;
      continue;
    }
    if (/[0-9-]/.test(ch)) {
      const s = i;
      i++;
      while (i < query.length && /[0-9.]/.test(query[i]!)) i++;
      tokens.push({ kind: 'num', val: query.slice(s, i) });
      continue;
    }
    if (/[A-Za-z_]/.test(ch)) {
      const s = i;
      i++;
      while (i < query.length && /[A-Za-z0-9_]/.test(query[i]!)) i++;
      tokens.push({ kind: 'id', val: query.slice(s, i) });
      continue;
    }
    i++;
  }
  let depth = 0;
  let maxDepth = 0;
  let complexity = 0;
  let inArgs = 0;
  for (const tok of tokens) {
    if (tok.kind === '{') {
      depth++;
      if (depth > maxDepth) maxDepth = depth;
    } else if (tok.kind === '}') {
      if (depth > 0) depth--;
    } else if (tok.kind === '(') {
      inArgs++;
    } else if (tok.kind === ')') {
      if (inArgs > 0) inArgs--;
    } else if (tok.kind === 'id' && inArgs === 0 && !keywords.has(tok.val) && depth > 0) {
      complexity += depth;
    }
  }
  return { maxDepth, complexity };
}

const mobileRoot = fileURLToPath(new URL('..', import.meta.url));

describe('QA regression checks (Bugs A, B, C)', () => {
  it('Bug A: streamAgentChat always sends a non-empty session_id in JSON body', async () => {
    let sentBody = '';
    const events: AgentStreamEvent[] = [];

    await streamAgentChat({
      url: 'https://api.example.invalid/agent/stream',
      accessToken: 'twg_ses_test_token',
      message: 'Suggest veg dinner under 300',
      // Intentionally omit sessionId to guard against regression.
      fetchImpl: async (_url, init) => {
        sentBody = init.body;
        return {
          ok: true,
          status: 200,
          body: {
            getReader() {
              let done = false;
              return {
                async read() {
                  if (done) return { done: true };
                  done = true;
                  return {
                    done: false,
                    value: new TextEncoder().encode('event: final\ndata: {"done":true}\n\n'),
                  };
                },
              };
            },
          },
        };
      },
      onEvent: (ev) => events.push(ev),
    });

    const parsed = JSON.parse(sentBody) as { session_id?: unknown; message?: unknown };
    assert.equal(typeof parsed.session_id, 'string');
    assert.ok((parsed.session_id as string).trim().length > 0, 'session_id must be non-empty');
    assert.equal(parsed.message, 'Suggest veg dinner under 300');
    assert.ok(events.some((e) => e.type === 'final'));
  });

  it('Bug A: chat screen passes sessionId, guards double-send, handles order_tracking, and clears empty error bubbles', () => {
    const chatSource = readFileSync(join(mobileRoot, 'app', '(tabs)', 'chat.tsx'), 'utf8');
    assert.match(chatSource, /sessionId\s*:/, 'chat.tsx must pass sessionId to streamAgentChat');
    assert.match(chatSource, /sendingRef/, 'chat.tsx must use a synchronous sendingRef to prevent double-send');
    assert.match(chatSource, /order_tracking/, 'chat.tsx must render inline order_tracking SSE events');
    assert.match(
      chatSource,
      /event\.type === 'error'[\s\S]{0,400}filter\(/,
      'chat.tsx must remove empty assistant placeholder bubbles when an error event arrives',
    );
  });

  it('Bug B: Browse search limit is within backend contract (1..10) and Cart refreshes on focus', () => {
    const browseSource = readFileSync(join(mobileRoot, 'app', '(tabs)', 'index.tsx'), 'utf8');
    const limitMatch = browseSource.match(/SEARCH_RESTAURANTS_LIMIT\s*=\s*(\d+)|limit:\s*(\d+)/);
    assert.ok(limitMatch, 'Browse screen must define a restaurant search limit');
    const limitVal = Number(limitMatch[1] ?? limitMatch[2]);
    assert.ok(limitVal >= 1 && limitVal <= 10, `SearchRestaurants limit must be 1..10, got ${limitVal}`);
    assert.doesNotMatch(browseSource, /limit:\s*40\b/, 'Browse screen must not send limit: 40');

    const cartSource = readFileSync(join(mobileRoot, 'app', '(tabs)', 'cart.tsx'), 'utf8');
    assert.match(cartSource, /useFocusEffect/, 'Cart screen must refresh via useFocusEffect when tab regains focus');
  });

  it('Bug C: @expo/vector-icons and expo-font are installed and all four tabs define tabBarIcon', () => {
    const pkg = JSON.parse(readFileSync(join(mobileRoot, 'package.json'), 'utf8')) as {
      dependencies?: Record<string, string>;
    };
    assert.ok(pkg.dependencies?.['@expo/vector-icons'], '@expo/vector-icons must be in mobile/package.json dependencies');
    assert.ok(pkg.dependencies?.['expo-font'], 'expo-font must be in mobile/package.json dependencies');

    const tabsLayout = readFileSync(join(mobileRoot, 'app', '(tabs)', '_layout.tsx'), 'utf8');
    assert.match(tabsLayout, /@expo\/vector-icons/, '_layout.tsx must import icons from @expo/vector-icons');
    const iconCount = (tabsLayout.match(/tabBarIcon\s*:/g) ?? []).length;
    assert.ok(iconCount >= 4, `Expected at least 4 tabBarIcon definitions, found ${iconCount}`);
  });

  it('Bug B: every GraphQL operation stays within backend depth (<=8) and complexity (<=100) limits', () => {
    const over: string[] = [];
    for (const [name, query] of Object.entries(OPERATIONS)) {
      const { maxDepth, complexity } = measureGraphQLComplexity(query);
      if (maxDepth > 8 || complexity > 100) {
        over.push(`${name} (depth=${maxDepth}, complexity=${complexity})`);
      }
    }
    assert.deepEqual(over, [], `GraphQL operations exceed backend guard limits: ${over.join(', ')}`);
  });
});

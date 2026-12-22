import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { CHAT_STATUS_TEXT, mapToolEventToStatusText } from '../src/domain/chatStatus.ts';
import {
  COLORS,
  DARK_COLORS,
  LIGHT_COLORS,
  getThemeColors,
  getThemeScheme,
} from '../src/theme/colors.ts';
import { MockGraphQLServer } from '../src/api/mockServer.ts';
import type { User } from '../src/graphql/types.ts';

const mobileRoot = fileURLToPath(new URL('..', import.meta.url));
const COLOR_VALUE_RE = /^(#[0-9A-Fa-f]{6}|#[0-9A-Fa-f]{3}|rgba?\(\s*\d{1,3}\s*,\s*\d{1,3}\s*,\s*\d{1,3}(?:\s*,\s*(?:0|1|0?\.\d+))?\s*\))$/;
const RAW_TOOL_NAMES = [
  'search_restaurants',
  'get_menu',
  'add_to_cart',
  'view_cart',
  'preview_order',
  'approval_required',
  'order_tracking',
  'track_order',
];
const PREMATURE_CLAIM_RE = /\b(safe|added|placed|done|confirmed|ordered|complete[d]?)\b/i;

describe('Plain-language chat status mapping', () => {
  it('returns the exact 6 plain-language food phrases for each backend step', () => {
    assert.equal(mapToolEventToStatusText(), 'Looking around nearby kitchens');
    assert.equal(mapToolEventToStatusText('tool_call', 'search_restaurants'), 'Looking around nearby kitchens');
    assert.equal(mapToolEventToStatusText('tool_call', 'get_menu'), 'Reading the menu');
    assert.equal(mapToolEventToStatusText('tool_call', 'add_to_cart'), 'Checking for your allergens');
    assert.equal(mapToolEventToStatusText('tool_call', 'view_cart'), 'Checking for your allergens');
    assert.equal(mapToolEventToStatusText('tool_call', 'preview_order'), 'Adding up your bill');
    assert.equal(mapToolEventToStatusText('approval_required'), 'Waiting for your OK');
    assert.equal(mapToolEventToStatusText('tool_call', 'approval_required'), 'Waiting for your OK');
    assert.equal(mapToolEventToStatusText('order_tracking'), 'Following your order');
    assert.equal(mapToolEventToStatusText('tool_call', 'order_tracking'), 'Following your order');
    assert.equal(mapToolEventToStatusText('tool_call', 'track_order'), 'Following your order');
  });

  it('never leaks raw tool names, JSON characters, or premature success claims', () => {
    const cases: Array<[string | undefined, string | undefined]> = [
      [undefined, undefined],
      ['tool_call', 'search_restaurants'],
      ['tool_call', 'get_menu'],
      ['tool_call', 'add_to_cart'],
      ['tool_call', 'view_cart'],
      ['tool_call', 'preview_order'],
      ['approval_required', undefined],
      ['order_tracking', undefined],
      ['tool_call', 'track_order'],
      ['tool_call', 'unknown_internal_tool'],
    ];

    for (const [eventType, toolName] of cases) {
      const label = mapToolEventToStatusText(eventType, toolName);
      for (const rawName of RAW_TOOL_NAMES) {
        assert.equal(label.includes(rawName), false, `Status leaked raw tool name "${rawName}": ${label}`);
      }
      assert.equal(/[{}[\]":]/.test(label), false, `Status leaked JSON-like punctuation: ${label}`);
      assert.equal(
        PREMATURE_CLAIM_RE.test(label),
        false,
        `Status must not claim safe/added/placed/done prematurely: ${label}`,
      );
    }

    assert.equal(Object.keys(CHAT_STATUS_TEXT).length, 6);
  });
});

describe('Theme palette and dark mode support', () => {
  it('defines identical keys and valid color strings for LIGHT_COLORS and DARK_COLORS', () => {
    const lightKeys = Object.keys(LIGHT_COLORS).sort();
    const darkKeys = Object.keys(DARK_COLORS).sort();
    assert.deepEqual(darkKeys, lightKeys);
    assert.deepEqual(COLORS, LIGHT_COLORS);

    for (const key of lightKeys) {
      const lightVal = LIGHT_COLORS[key as keyof typeof LIGHT_COLORS];
      const darkVal = DARK_COLORS[key as keyof typeof DARK_COLORS];
      assert.match(lightVal, COLOR_VALUE_RE, `Invalid light color for ${key}: ${lightVal}`);
      assert.match(darkVal, COLOR_VALUE_RE, `Invalid dark color for ${key}: ${darkVal}`);
    }

    assert.notEqual(LIGHT_COLORS.bg, DARK_COLORS.bg);
    assert.notEqual(LIGHT_COLORS.surface, DARK_COLORS.surface);
    assert.notEqual(LIGHT_COLORS.text, DARK_COLORS.text);
    assert.equal(getThemeScheme('dark'), 'dark');
    assert.equal(getThemeScheme('light'), 'light');
    assert.equal(getThemeScheme(null), 'light');
    assert.equal(getThemeColors('dark'), DARK_COLORS);
    assert.equal(getThemeColors('light'), LIGHT_COLORS);
    assert.equal(getThemeColors(undefined), LIGHT_COLORS);
  });

  it('enables automatic userInterfaceStyle in app.json while preserving Android security/build config', () => {
    const appJson = JSON.parse(readFileSync(join(mobileRoot, 'app.json'), 'utf8')) as {
      expo: {
        userInterfaceStyle?: string;
        plugins?: unknown[];
      };
    };
    assert.equal(appJson.expo.userInterfaceStyle, 'automatic');
    const buildPropsEntry = (appJson.expo.plugins ?? []).find(
      (p) => Array.isArray(p) && p[0] === 'expo-build-properties',
    ) as [string, { android?: Record<string, unknown> }] | undefined;
    assert.ok(buildPropsEntry, 'expo-build-properties plugin must remain configured');
    const android = buildPropsEntry[1].android ?? {};
    assert.equal(android.kotlinVersion, '1.9.25');
    assert.equal(android.enableProguardInReleaseBuilds, true);
    assert.equal(android.enableShrinkResourcesInReleaseBuilds, true);
    assert.equal(android.usesCleartextTraffic, false);
    assert.deepEqual(android.buildArchs, ['arm64-v8a']);
    assert.match(String(android.extraProguardRules ?? ''), /expo\.modules\.font\.\*\*/);
  });
});

describe('Chat trace removal and allergen onboarding UX', () => {
  it('chat screen replaces raw tool traces with ShimmerStatusLine', () => {
    const chatSource = readFileSync(join(mobileRoot, 'app', '(tabs)', 'chat.tsx'), 'utf8');
    assert.doesNotMatch(chatSource, /\btraceBox\b/, 'chat.tsx must not render traceBox');
    assert.doesNotMatch(chatSource, /\bargs:\s*\{/, 'chat.tsx must not render raw args');
    assert.doesNotMatch(chatSource, /result:\s*\{/, 'chat.tsx must not render raw results');
    assert.doesNotMatch(chatSource, /search_restaurants/, 'chat.tsx must not expose raw search_restaurants trace');
    assert.match(chatSource, /ShimmerStatusLine/, 'chat.tsx must render ShimmerStatusLine');
    assert.match(chatSource, /mapToolEventToStatusText/, 'chat.tsx must use mapToolEventToStatusText');
    assert.match(chatSource, /AllergenPromptCard/, 'chat.tsx must show AllergenPromptCard when incomplete');
  });

  it('profile screen includes "No known allergies" choice and allergenProfileCompleted warning', () => {
    const profileSource = readFileSync(join(mobileRoot, 'app', 'profile.tsx'), 'utf8');
    assert.match(profileSource, /No known allergies/);
    assert.match(profileSource, /allergenProfileCompleted/);
    assert.match(profileSource, /allergens:\s*explicitAllergens/);
  });

  it('browse, menu, cart, and chat screens surface the allergen onboarding prompt', () => {
    for (const rel of [
      ['app', '(tabs)', 'index.tsx'],
      ['app', 'restaurant', '[id].tsx'],
      ['app', '(tabs)', 'cart.tsx'],
      ['app', '(tabs)', 'chat.tsx'],
    ]) {
      const src = readFileSync(join(mobileRoot, ...rel), 'utf8');
      assert.match(src, /allergenProfileCompleted\s*===\s*false/, `${rel.join('/')} must check allergenProfileCompleted === false`);
      assert.match(src, /AllergenPromptCard/, `${rel.join('/')} must render AllergenPromptCard`);
    }
  });

  it('mockServer tracks allergenProfileCompleted and marks it true on explicit empty allergens', async () => {
    const mock = new MockGraphQLServer();
    const initial = await mock.execute<{ me: User }>('Me');
    assert.equal(initial.me.allergenProfileCompleted, true);

    const updated = await mock.execute<{ updateProfile: User }>('UpdateProfile', {
      input: { allergens: [] },
    });
    assert.deepEqual(updated.updateProfile.allergens, []);
    assert.equal(updated.updateProfile.allergenProfileCompleted, true);
  });
});

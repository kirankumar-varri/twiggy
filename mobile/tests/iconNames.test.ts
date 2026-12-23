import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { existsSync, readdirSync, readFileSync } from 'node:fs';
import { join, relative } from 'node:path';
import { fileURLToPath } from 'node:url';

const mobileRoot = fileURLToPath(new URL('..', import.meta.url));
const glyphMapPath = join(
  mobileRoot,
  'node_modules',
  '@expo',
  'vector-icons',
  'build',
  'vendor',
  'react-native-vector-icons',
  'glyphmaps',
  'Ionicons.json',
);

function collectSourceFiles(dir: string): string[] {
  if (!existsSync(dir)) return [];
  const results: string[] = [];
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const full = join(dir, entry.name);
    if (entry.isDirectory()) {
      results.push(...collectSourceFiles(full));
    } else if (/\.(ts|tsx)$/.test(entry.name)) {
      results.push(full);
    }
  }
  return results;
}

function extractIconNames(source: string): string[] {
  const names: string[] = [];

  // 1. Direct string props: name="foo" / name='foo' / icon="foo" / icon='foo' on JSX tags
  const directPropRe = /<(?:Ionicons|AppIcon|TabIconPill|AppButton)\b[\s\S]*?\/>/g;
  const tagMatches = source.match(directPropRe) ?? [];
  for (const tag of tagMatches) {
    for (const m of tag.matchAll(/\b(?:name|icon)\s*=\s*(?:"([^"]+)"|'([^']+)')/g)) {
      const val = m[1] ?? m[2];
      if (val) names.push(val);
    }
    // 2. Conditional expressions: name={cond ? 'a' : 'b'} or icon={cond ? 'a' : 'b'}
    for (const m of tag.matchAll(/\b(?:name|icon)\s*=\s*\{[^}]*\?\s*['"]([^'"]+)['"]\s*:\s*['"]([^'"]+)['"]\s*\}/g)) {
      if (m[1]) names.push(m[1]);
      if (m[2]) names.push(m[2]);
    }
  }

  // 3. Fallback glyph map entries inside AppIcon.tsx
  const fallbackBlock = source.match(/FALLBACK_GLYPHS[^=]*=\s*\{([\s\S]*?)\};/);
  if (fallbackBlock?.[1]) {
    for (const m of fallbackBlock[1].matchAll(/(?:'([^']+)'|"([^"]+)"|\b([a-z][a-z0-9-]*))\s*:/g)) {
      const key = m[1] ?? m[2] ?? m[3];
      if (key) names.push(key);
    }
  }

  return names;
}

describe('Ionicons glyphMap and font preloading invariants', () => {
  it('every icon name used across app/ and src/ exists in the installed Ionicons glyphMap', () => {
    assert.ok(existsSync(glyphMapPath), `Missing Ionicons glyphMap at ${glyphMapPath}`);
    const glyphMap = JSON.parse(readFileSync(glyphMapPath, 'utf8')) as Record<string, number>;

    const files = [
      ...collectSourceFiles(join(mobileRoot, 'app')),
      ...collectSourceFiles(join(mobileRoot, 'src')),
    ];
    assert.ok(files.length > 0, 'Expected source files under app/ and src/');

    const checked = new Set<string>();
    const missing: Array<{ file: string; icon: string }> = [];

    for (const file of files) {
      const src = readFileSync(file, 'utf8');
      for (const iconName of extractIconNames(src)) {
        checked.add(iconName);
        if (!(iconName in glyphMap)) {
          missing.push({ file: relative(mobileRoot, file), icon: iconName });
        }
      }
    }

    assert.ok(checked.size >= 15, `Expected to scan >=15 unique icon names, found ${checked.size}`);
    assert.deepEqual(
      missing,
      [],
      `Invalid Ionicons name(s) found: ${missing.map((m) => `${m.icon} (${m.file})`).join(', ')}`,
    );
  });

  it('app/_layout.tsx preloads Ionicons.font safely and app.json keeps expo-font + expo-asset', () => {
    const rootLayout = readFileSync(join(mobileRoot, 'app', '_layout.tsx'), 'utf8');
    assert.match(rootLayout, /IconFontProvider/, 'app/_layout.tsx must mount IconFontProvider');
    assert.match(rootLayout, /SafeAreaProvider/, 'app/_layout.tsx must mount SafeAreaProvider');

    const iconCtx = readFileSync(join(mobileRoot, 'src', 'context', 'IconFontContext.tsx'), 'utf8');
    assert.match(iconCtx, /useFonts\s*\(\s*Ionicons\.font\s*\)/, 'IconFontContext must preload Ionicons.font via useFonts');
    assert.match(iconCtx, /FONT_LOAD_TIMEOUT_MS/, 'IconFontContext must guard font loading with a timeout');

    const tabsLayout = readFileSync(join(mobileRoot, 'app', '(tabs)', '_layout.tsx'), 'utf8');
    assert.match(tabsLayout, /useSafeAreaInsets/, 'Tabs layout must use useSafeAreaInsets for Android nav bars');
    assert.match(tabsLayout, /tabBarBadge/, 'Tabs layout must display a live cart tabBarBadge');

    const appJson = JSON.parse(readFileSync(join(mobileRoot, 'app.json'), 'utf8')) as {
      expo: { plugins?: unknown[] };
    };
    const fontPlugin = (appJson.expo.plugins ?? []).find(
      (p) => Array.isArray(p) && p[0] === 'expo-font',
    ) as [string, { fonts?: string[] }] | undefined;
    assert.ok(fontPlugin, 'app.json must configure expo-font plugin with fonts array');
    assert.ok(
      fontPlugin[1].fonts?.some((f) => f.endsWith('Ionicons.ttf')),
      'expo-font plugin must embed Ionicons.ttf',
    );

    const buildProps = (appJson.expo.plugins ?? []).find(
      (p) => Array.isArray(p) && p[0] === 'expo-build-properties',
    ) as [string, { android?: { extraProguardRules?: string } }] | undefined;
    const proguard = buildProps?.[1].android?.extraProguardRules ?? '';
    assert.match(proguard, /expo\.modules\.font\.\*\*/, 'ProGuard must keep expo.modules.font.**');
    assert.match(proguard, /expo\.modules\.asset\.\*\*/, 'ProGuard must keep expo.modules.asset.**');
  });
});

import React, { type ComponentProps } from 'react';
import { StyleSheet, Text, View, type StyleProp, type TextStyle } from 'react-native';
import { Ionicons } from '@expo/vector-icons';
import { useIconFontStatus } from '../context/IconFontContext.tsx';

export type IoniconName = ComponentProps<typeof Ionicons>['name'];

/**
 * Monochrome Unicode fallbacks used only if Ionicons fails to load or times out
 * on a degraded Android runtime. Normal renders always use @expo/vector-icons Ionicons.
 */
const FALLBACK_GLYPHS: Partial<Record<IoniconName, string>> = {
  restaurant: '◈',
  'restaurant-outline': '◇',
  'chatbubble-ellipses': '◉',
  'chatbubble-ellipses-outline': '○',
  cart: '▤',
  'cart-outline': '▢',
  settings: '⚙',
  'settings-outline': '⚙',
  'search-outline': '⌕',
  'close-circle': '✕',
  close: '✕',
  'person-circle-outline': '◯',
  'shield-outline': '◇',
  'shield-checkmark-outline': '✓',
  'shield-checkmark': '✓',
  'warning-outline': '!',
  'alert-circle-outline': '!',
  'checkmark-circle': '✓',
  'checkmark-circle-outline': '✓',
  'checkmark': '✓',
  'ellipse-outline': '○',
  'radio-button-on': '◉',
  'time-outline': '◷',
  'chevron-forward': '›',
  'chevron-down': '▾',
  'add-circle-outline': '+',
  add: '+',
  remove: '−',
  send: '➤',
  'bicycle-outline': '→',
  'receipt-outline': '▤',
  'sparkles-outline': '✦',
  sparkles: '✦',
  'star': '★',
  'leaf-outline': '♣',
  'flame-outline': '▲',
  'location-outline': '◎',
  'copy-outline': '❐',
  'trash-outline': '✕',
  'refresh-outline': '↻',
  'lock-closed-outline': '◈',
  'wallet-outline': '▭',
  'log-out-outline': '↪',
  'key-outline': '⚷',
  'eye-outline': '◉',
  'eye-off-outline': '○',
  'information-circle-outline': 'i',
};

export function AppIcon({
  name,
  size = 22,
  color,
  style,
}: {
  name: IoniconName;
  size?: number;
  color: string;
  style?: StyleProp<TextStyle>;
}) {
  const { loaded, error, timedOut } = useIconFontStatus();

  if (loaded && !error) {
    return <Ionicons name={name} size={size} color={color} style={style} />;
  }

  // If still loading inside the brief startup window, keep layout space steady.
  // If font loading errored or timed out, render a crisp monochrome fallback glyph.
  const glyph = FALLBACK_GLYPHS[name] ?? '•';
  return (
    <View
      style={[styles.fallbackWrap, { width: size, height: size }]}
      accessibilityElementsHidden
      importantForAccessibility="no"
    >
      {error || timedOut ? (
        <Text
          style={[
            styles.fallbackText,
            { color, fontSize: Math.max(12, Math.round(size * 0.82)), lineHeight: size },
            style,
          ]}
          allowFontScaling={false}
        >
          {glyph}
        </Text>
      ) : null}
    </View>
  );
}

const styles = StyleSheet.create({
  fallbackWrap: {
    alignItems: 'center',
    justifyContent: 'center',
  },
  fallbackText: {
    fontWeight: '700',
    textAlign: 'center',
  },
});

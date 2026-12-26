/**
 * Design system tokens for Twiggy Genie Mobile (UI v2).
 * Built on a 4/8px spacing grid and accessible typography scale.
 */

import { Platform, type TextStyle, type ViewStyle } from 'react-native';

export const SPACE = {
  xs: 4,
  sm: 8,
  md: 12,
  lg: 16,
  xl: 20,
  xxl: 24,
  xxxl: 32,
} as const;

export const RADII = {
  xs: 6,
  sm: 8,
  md: 12,
  lg: 16,
  xl: 20,
  pill: 999,
} as const;

export const TOUCH_TARGET = 44;

export const TYPOGRAPHY: Record<string, TextStyle> = {
  display: { fontSize: 28, lineHeight: 34, fontWeight: '800', letterSpacing: -0.5 },
  title: { fontSize: 22, lineHeight: 28, fontWeight: '800', letterSpacing: -0.3 },
  heading: { fontSize: 18, lineHeight: 24, fontWeight: '700', letterSpacing: -0.2 },
  subheading: { fontSize: 16, lineHeight: 22, fontWeight: '700' },
  body: { fontSize: 14, lineHeight: 20, fontWeight: '400' },
  bodyStrong: { fontSize: 14, lineHeight: 20, fontWeight: '600' },
  label: { fontSize: 13, lineHeight: 18, fontWeight: '600' },
  caption: { fontSize: 12, lineHeight: 16, fontWeight: '500' },
  micro: { fontSize: 11, lineHeight: 14, fontWeight: '700', letterSpacing: 0.2 },
};

/**
 * Shared web-only interactive style hint (pointer cursor, crisp 140ms GPU transitions,
 * no 300ms tap delay, and no accidental text highlight on buttons/chips).
 */
export const WEB_INTERACTIVE: ViewStyle =
  Platform.OS === 'web'
    ? ({
        cursor: 'pointer',
        userSelect: 'none',
        touchAction: 'manipulation',
        transitionProperty: 'opacity, transform, background-color, border-color, box-shadow',
        transitionDuration: '140ms',
        transitionTimingFunction: 'cubic-bezier(0.2, 0, 0, 1)',
      } as unknown as ViewStyle)
    : {};

export const SHADOWS: Record<'card' | 'tabBar' | 'floating', ViewStyle> = {
  card: Platform.select<ViewStyle>({
    ios: {
      shadowColor: '#1C1917',
      shadowOffset: { width: 0, height: 2 },
      shadowOpacity: 0.06,
      shadowRadius: 8,
    },
    android: { elevation: 2 },
    web: {
      boxShadow: '0 1px 3px rgba(28, 25, 23, 0.06), 0 1px 2px rgba(28, 25, 23, 0.04)',
    } as unknown as ViewStyle,
    default: {},
  }),
  tabBar: Platform.select<ViewStyle>({
    ios: {
      shadowColor: '#1C1917',
      shadowOffset: { width: 0, height: -2 },
      shadowOpacity: 0.08,
      shadowRadius: 10,
    },
    android: { elevation: 8 },
    web: {
      boxShadow: '0 -1px 6px rgba(28, 25, 23, 0.06)',
    } as unknown as ViewStyle,
    default: {},
  }),
  floating: Platform.select<ViewStyle>({
    ios: {
      shadowColor: '#1C1917',
      shadowOffset: { width: 0, height: 4 },
      shadowOpacity: 0.14,
      shadowRadius: 12,
    },
    android: { elevation: 6 },
    web: {
      boxShadow: '0 4px 12px rgba(28, 25, 23, 0.12)',
    } as unknown as ViewStyle,
    default: {},
  }),
};

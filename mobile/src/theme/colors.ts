export type ThemeScheme = 'light' | 'dark';

export interface ThemeColors {
  bg: string;
  surface: string;
  surfaceMuted: string;
  surfaceElevated: string;
  border: string;
  borderStrong: string;
  text: string;
  textMuted: string;
  textInverse: string;
  primary: string;
  primaryPressed: string;
  primarySoft: string;
  primaryBorder: string;
  primaryText: string;
  success: string;
  successSoft: string;
  successBorder: string;
  successText: string;
  warning: string;
  warningSoft: string;
  warningBorder: string;
  warningText: string;
  danger: string;
  dangerSoft: string;
  dangerBorder: string;
  dangerText: string;
  info: string;
  infoSoft: string;
  infoBorder: string;
  infoText: string;
  veg: string;
  vegSoft: string;
  vegBorder: string;
  vegText: string;
  nonVeg: string;
  nonVegSoft: string;
  nonVegBorder: string;
  nonVegText: string;
  jain: string;
  jainSoft: string;
  jainBorder: string;
  jainText: string;
  egg: string;
  eggSoft: string;
  eggBorder: string;
  eggText: string;
  ratingBg: string;
  ratingText: string;
  budgetSafe: string;
  budgetWarning: string;
  budgetOver: string;
  tabBarBg: string;
  tabBarBorder: string;
  tabBarActiveBg: string;
  tabBarInactive: string;
  tabBarBadgeBg: string;
  tabBarBadgeText: string;
  backdrop: string;
  shimmerBase: string;
  shimmerHighlight: string;
}

/** Warm neutral light mode with deep saffron/coral-orange primary accent (WCAG AA+). */
export const LIGHT_COLORS: ThemeColors = {
  bg: '#FAF7F2',
  surface: '#FFFFFF',
  surfaceMuted: '#F3EFE8',
  surfaceElevated: '#FFFFFF',
  border: '#E5DFD5',
  borderStrong: '#CFC7BA',
  text: '#1C1815',
  textMuted: '#5C544C',
  textInverse: '#FFFFFF',
  primary: '#C2410C',
  primaryPressed: '#9A3412',
  primarySoft: '#FFF2EB',
  primaryBorder: '#FDBA8C',
  primaryText: '#B53B09',
  success: '#15803D',
  successSoft: '#ECFDF3',
  successBorder: '#86EFAC',
  successText: '#146C34',
  warning: '#B45309',
  warningSoft: '#FFF8E8',
  warningBorder: '#F59E0B',
  warningText: '#92400E',
  danger: '#B91C1C',
  dangerSoft: '#FEF2F2',
  dangerBorder: '#F5B5B5',
  dangerText: '#991B1B',
  info: '#1D4ED8',
  infoSoft: '#EFF6FF',
  infoBorder: '#BFDBFE',
  infoText: '#1E40AF',
  veg: '#15803D',
  vegSoft: '#ECFDF3',
  vegBorder: '#86EFAC',
  vegText: '#146C34',
  nonVeg: '#9A2A1D',
  nonVegSoft: '#FDF2F0',
  nonVegBorder: '#E5A9A2',
  nonVegText: '#872216',
  jain: '#0F766E',
  jainSoft: '#ECFEFB',
  jainBorder: '#5EEAD4',
  jainText: '#0D5E58',
  egg: '#A16207',
  eggSoft: '#FEF9E7',
  eggBorder: '#FCD34D',
  eggText: '#854D0E',
  ratingBg: '#166534',
  ratingText: '#FFFFFF',
  budgetSafe: '#15803D',
  budgetWarning: '#B45309',
  budgetOver: '#B91C1C',
  tabBarBg: '#FFFFFF',
  tabBarBorder: '#E5DFD5',
  tabBarActiveBg: '#FFF2EB',
  tabBarInactive: '#665E55',
  tabBarBadgeBg: '#C2410C',
  tabBarBadgeText: '#FFFFFF',
  backdrop: 'rgba(28, 24, 21, 0.54)',
  shimmerBase: '#E9E2D7',
  shimmerHighlight: '#F9F6F1',
};

/** True layered charcoal dark mode (never flat pure black) with high-contrast text and accents. */
export const DARK_COLORS: ThemeColors = {
  bg: '#141312',
  surface: '#1E1C1A',
  surfaceMuted: '#282522',
  surfaceElevated: '#322E2A',
  border: '#38332E',
  borderStrong: '#4D463F',
  text: '#F6F2EC',
  textMuted: '#B8AFA5',
  textInverse: '#FFFFFF',
  primary: '#D44D12',
  primaryPressed: '#AE3D0C',
  primarySoft: '#351C11',
  primaryBorder: '#8A3410',
  primaryText: '#FB9B4E',
  success: '#16A34A',
  successSoft: '#13281B',
  successBorder: '#1E6B3A',
  successText: '#6EE79A',
  warning: '#C2640A',
  warningSoft: '#2E210F',
  warningBorder: '#9A5110',
  warningText: '#FCD364',
  danger: '#DC2626',
  dangerSoft: '#321616',
  dangerBorder: '#8B2020',
  dangerText: '#FCA5A5',
  info: '#2563EB',
  infoSoft: '#15243C',
  infoBorder: '#244A8C',
  infoText: '#93C5FD',
  veg: '#22C55E',
  vegSoft: '#13281B',
  vegBorder: '#1E6B3A',
  vegText: '#6EE79A',
  nonVeg: '#E0604E',
  nonVegSoft: '#311A16',
  nonVegBorder: '#7D3226',
  nonVegText: '#F8A99D',
  jain: '#2DD4BF',
  jainSoft: '#112A27',
  jainBorder: '#1E6B62',
  jainText: '#5EEAD4',
  egg: '#F5B82E',
  eggSoft: '#2D2410',
  eggBorder: '#8A6614',
  eggText: '#FCD364',
  ratingBg: '#166534',
  ratingText: '#F0FDF4',
  budgetSafe: '#22C55E',
  budgetWarning: '#F59E0B',
  budgetOver: '#EF4444',
  tabBarBg: '#1C1A18',
  tabBarBorder: '#38332E',
  tabBarActiveBg: '#351C11',
  tabBarInactive: '#B8AFA5',
  tabBarBadgeBg: '#EA580C',
  tabBarBadgeText: '#FFFFFF',
  backdrop: 'rgba(10, 9, 8, 0.76)',
  shimmerBase: '#2C2824',
  shimmerHighlight: '#423C36',
};

export const SPACING = {
  xs: 4,
  sm: 8,
  md: 12,
  lg: 14,
  xl: 18,
  xxl: 24,
} as const;

export const RADIUS = {
  sm: 8,
  md: 10,
  lg: 12,
  xl: 16,
  pill: 999,
} as const;

/** Default light palette exported for backwards compatibility. */
export const COLORS = LIGHT_COLORS;

export function getThemeScheme(scheme: string | null | undefined): ThemeScheme {
  return scheme === 'dark' ? 'dark' : 'light';
}

export function getThemeColors(scheme: string | null | undefined): ThemeColors {
  return getThemeScheme(scheme) === 'dark' ? DARK_COLORS : LIGHT_COLORS;
}

export function useThemeScheme(): ThemeScheme {
  // eslint-disable-next-line @typescript-eslint/no-require-imports
  const { useColorScheme } = require('react-native') as {
    useColorScheme: () => 'light' | 'dark' | null | undefined;
  };
  return getThemeScheme(useColorScheme());
}

export function useThemeColors(): ThemeColors {
  return getThemeColors(useThemeScheme());
}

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
  backdrop: string;
  shimmerBase: string;
  shimmerHighlight: string;
}

export const LIGHT_COLORS: ThemeColors = {
  bg: '#F8F7F4',
  surface: '#FFFFFF',
  surfaceMuted: '#F1EFE9',
  surfaceElevated: '#FFFFFF',
  border: '#E2DED5',
  borderStrong: '#CFC9BD',
  text: '#1C1917',
  textMuted: '#5F5952',
  textInverse: '#FFFFFF',
  primary: '#C2410C',
  primaryPressed: '#9A3412',
  primarySoft: '#FFF1EB',
  primaryBorder: '#FDBA74',
  primaryText: '#C2410C',
  success: '#15803D',
  successSoft: '#EDFDF3',
  successBorder: '#BBF7D0',
  successText: '#15803D',
  warning: '#B45309',
  warningSoft: '#FFF7E6',
  warningBorder: '#F59E0B',
  warningText: '#9A4A06',
  danger: '#B91C1C',
  dangerSoft: '#FEF2F2',
  dangerBorder: '#F3CACA',
  dangerText: '#B91C1C',
  info: '#1D4ED8',
  infoSoft: '#EFF6FF',
  infoBorder: '#BFDBFE',
  infoText: '#1D4ED8',
  backdrop: 'rgba(28, 25, 23, 0.52)',
  shimmerBase: '#E7E3DA',
  shimmerHighlight: '#F7F5F0',
};

export const DARK_COLORS: ThemeColors = {
  bg: '#121110',
  surface: '#1C1A18',
  surfaceMuted: '#262320',
  surfaceElevated: '#2D2925',
  border: '#35302B',
  borderStrong: '#4A433C',
  text: '#F5F2EC',
  textMuted: '#B0A89E',
  textInverse: '#FFFFFF',
  primary: '#C94912',
  primaryPressed: '#A3380C',
  primarySoft: '#331B11',
  primaryBorder: '#7C2D12',
  primaryText: '#FB923C',
  success: '#15803D',
  successSoft: '#12261B',
  successBorder: '#166534',
  successText: '#4ADE80',
  warning: '#B45309',
  warningSoft: '#2B2010',
  warningBorder: '#92400E',
  warningText: '#FBBF24',
  danger: '#C82828',
  dangerSoft: '#2E1616',
  dangerBorder: '#7F1D1D',
  dangerText: '#F87171',
  info: '#2563EB',
  infoSoft: '#142238',
  infoBorder: '#1E3A8A',
  infoText: '#60A5FA',
  backdrop: 'rgba(0, 0, 0, 0.72)',
  shimmerBase: '#2A2622',
  shimmerHighlight: '#3E3832',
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

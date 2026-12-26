import React, { memo, useMemo } from 'react';
import {
  ActivityIndicator,
  Pressable,
  StyleSheet,
  Text,
  type StyleProp,
  type ViewStyle,
} from 'react-native';
import { AppIcon, type IoniconName } from './AppIcon.tsx';
import { useThemeColors, type ThemeColors } from '../theme/colors.ts';
import { RADII, SPACE, TOUCH_TARGET, WEB_INTERACTIVE } from '../theme/tokens.ts';

export type AppButtonVariant = 'primary' | 'secondary' | 'danger' | 'ghost';
export type AppButtonSize = 'sm' | 'md' | 'lg';

export interface AppButtonProps {
  label: string;
  onPress: () => void;
  variant?: AppButtonVariant;
  size?: AppButtonSize;
  icon?: IoniconName;
  iconPosition?: 'left' | 'right';
  loading?: boolean;
  disabled?: boolean;
  fullWidth?: boolean;
  accessibilityLabel?: string;
  style?: StyleProp<ViewStyle>;
}

/**
 * Shared themed button component ensuring consistent typography, touch targets (44-48px),
 * pressed/disabled/loading states, and strong WCAG contrast across light & dark modes.
 */
export const AppButton = memo(function AppButton({
  label,
  onPress,
  variant = 'primary',
  size = 'md',
  icon,
  iconPosition = 'left',
  loading = false,
  disabled = false,
  fullWidth = false,
  accessibilityLabel,
  style,
}: AppButtonProps) {
  const colors = useThemeColors();
  const styles = useMemo(() => createStyles(colors), [colors]);
  const isDisabled = disabled || loading;

  const fgColor = getForegroundColor(colors, variant);
  const iconSize = size === 'sm' ? 15 : size === 'lg' ? 18 : 16;

  return (
    <Pressable
      onPress={onPress}
      disabled={isDisabled}
      accessibilityRole="button"
      accessibilityLabel={accessibilityLabel ?? label}
      accessibilityState={{ disabled: isDisabled, busy: loading }}
      hitSlop={size === 'sm' ? 4 : undefined}
      style={(state) => {
        const hovered = (state as { hovered?: boolean }).hovered;
        return [
          styles.base,
          styles[`size_${size}`],
          styles[`variant_${variant}`],
          fullWidth && styles.fullWidth,
          isDisabled && styles.disabled,
          hovered && !isDisabled && styles[`hovered_${variant}`],
          state.pressed && !isDisabled && styles[`pressed_${variant}`],
          state.pressed && !isDisabled && styles.pressedScale,
          style,
        ];
      }}
    >
      {loading ? (
        <ActivityIndicator size="small" color={fgColor} />
      ) : (
        <>
          {icon && iconPosition === 'left' ? <AppIcon name={icon} size={iconSize} color={fgColor} /> : null}
          <Text
            style={[
              styles.label,
              size === 'sm' && styles.labelSm,
              size === 'lg' && styles.labelLg,
              { color: fgColor },
            ]}
            numberOfLines={1}
          >
            {label}
          </Text>
          {icon && iconPosition === 'right' ? <AppIcon name={icon} size={iconSize} color={fgColor} /> : null}
        </>
      )}
    </Pressable>
  );
});

function getForegroundColor(colors: ThemeColors, variant: AppButtonVariant): string {
  switch (variant) {
    case 'primary':
      return colors.textInverse;
    case 'danger':
      return colors.textInverse;
    case 'secondary':
      return colors.text;
    case 'ghost':
      return colors.primaryText;
  }
}

function createStyles(colors: ThemeColors) {
  return StyleSheet.create({
    base: {
      flexDirection: 'row',
      alignItems: 'center',
      justifyContent: 'center',
      gap: SPACE.xs + 2,
      borderRadius: RADII.md,
      borderWidth: 1,
      ...WEB_INTERACTIVE,
    },
    fullWidth: {
      width: '100%',
    },
    size_sm: {
      minHeight: 36,
      paddingHorizontal: SPACE.md,
      paddingVertical: 6,
      borderRadius: RADII.sm,
    },
    size_md: {
      minHeight: TOUCH_TARGET,
      paddingHorizontal: SPACE.lg,
      paddingVertical: 10,
      borderRadius: RADII.md,
    },
    size_lg: {
      minHeight: 48,
      paddingHorizontal: SPACE.xl,
      paddingVertical: 12,
      borderRadius: RADII.md,
    },
    variant_primary: {
      backgroundColor: colors.primary,
      borderColor: colors.primary,
    },
    variant_secondary: {
      backgroundColor: colors.surfaceMuted,
      borderColor: colors.borderStrong,
    },
    variant_danger: {
      backgroundColor: colors.danger,
      borderColor: colors.danger,
    },
    variant_ghost: {
      backgroundColor: 'transparent',
      borderColor: 'transparent',
    },
    hovered_primary: {
      opacity: 0.92,
    },
    hovered_secondary: {
      backgroundColor: colors.border,
    },
    hovered_danger: {
      opacity: 0.92,
    },
    hovered_ghost: {
      backgroundColor: colors.primarySoft,
    },
    pressedScale: {
      transform: [{ scale: 0.985 }],
    },
    pressed_primary: {
      backgroundColor: colors.primaryPressed,
      borderColor: colors.primaryPressed,
    },
    pressed_secondary: {
      opacity: 0.82,
    },
    pressed_danger: {
      opacity: 0.84,
    },
    pressed_ghost: {
      backgroundColor: colors.primarySoft,
    },
    disabled: {
      opacity: 0.48,
    },
    label: {
      fontSize: 14,
      fontWeight: '700',
    },
    labelSm: {
      fontSize: 12.5,
    },
    labelLg: {
      fontSize: 15,
    },
  });
}

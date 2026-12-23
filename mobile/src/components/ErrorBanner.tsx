import React, { useMemo } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { AppButton } from './AppButton.tsx';
import { AppIcon } from './AppIcon.tsx';
import { useThemeColors, type ThemeColors } from '../theme/colors.ts';
import { RADII, SPACE, TYPOGRAPHY } from '../theme/tokens.ts';
import type { ErrorPresentation } from '../errors/errorMap.ts';

export function ErrorBanner({
  error,
  onAction,
  onDismiss,
}: {
  error: ErrorPresentation;
  onAction?: () => void;
  onDismiss?: () => void;
}) {
  const colors = useThemeColors();
  const styles = useMemo(() => createStyles(colors), [colors]);

  return (
    <View style={styles.banner} accessibilityRole="alert">
      <View style={styles.bannerHeader}>
        <View style={styles.titleRow}>
          <AppIcon name="alert-circle-outline" size={17} color={colors.dangerText} />
          <Text style={styles.bannerTitle}>{error.title}</Text>
        </View>
        {onDismiss ? (
          <AppButton
            label="Dismiss"
            variant="ghost"
            size="sm"
            onPress={onDismiss}
            style={styles.dismissBtn}
          />
        ) : null}
      </View>
      <Text style={styles.bannerMessage}>{error.message}</Text>
      {onAction ? (
        <View style={styles.actionWrap}>
          <AppButton
            label={error.recoveryAction}
            variant="danger"
            size="sm"
            onPress={onAction}
          />
        </View>
      ) : (
        <Text style={styles.hint}>{error.recoveryAction}</Text>
      )}
    </View>
  );
}

function createStyles(colors: ThemeColors) {
  return StyleSheet.create({
    banner: {
      backgroundColor: colors.dangerSoft,
      borderColor: colors.dangerBorder,
      borderWidth: 1,
      borderRadius: RADII.lg,
      padding: SPACE.md,
      gap: 6,
    },
    bannerHeader: {
      flexDirection: 'row',
      justifyContent: 'space-between',
      alignItems: 'center',
      gap: SPACE.sm,
    },
    titleRow: {
      flex: 1,
      flexDirection: 'row',
      alignItems: 'center',
      gap: 6,
    },
    bannerTitle: {
      ...TYPOGRAPHY.bodyStrong,
      color: colors.dangerText,
      flexShrink: 1,
    },
    dismissBtn: {
      minHeight: 30,
      paddingHorizontal: 8,
      paddingVertical: 4,
    },
    bannerMessage: {
      fontSize: 13,
      lineHeight: 18,
      color: colors.text,
    },
    actionWrap: {
      alignSelf: 'flex-start',
      marginTop: 4,
    },
    hint: {
      ...TYPOGRAPHY.caption,
      color: colors.textMuted,
    },
  });
}

import React, { useMemo } from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';
import { Ionicons } from '@expo/vector-icons';
import { RADIUS, SPACING, useThemeColors, type ThemeColors } from '../theme/colors.ts';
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
          <Ionicons name="alert-circle-outline" size={16} color={colors.dangerText} />
          <Text style={styles.bannerTitle}>{error.title}</Text>
        </View>
        {onDismiss ? (
          <Pressable
            onPress={onDismiss}
            hitSlop={8}
            style={({ pressed }) => [styles.dismissBtn, pressed && styles.pressed]}
          >
            <Text style={styles.dismiss}>Dismiss</Text>
          </Pressable>
        ) : null}
      </View>
      <Text style={styles.bannerMessage}>{error.message}</Text>
      {onAction ? (
        <Pressable
          onPress={onAction}
          style={({ pressed }) => [styles.actionBtn, pressed && styles.pressed]}
        >
          <Text style={styles.actionText}>{error.recoveryAction}</Text>
        </Pressable>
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
      borderRadius: RADIUS.lg,
      padding: SPACING.md,
      gap: 6,
    },
    bannerHeader: {
      flexDirection: 'row',
      justifyContent: 'space-between',
      alignItems: 'center',
      gap: SPACING.sm,
    },
    titleRow: {
      flex: 1,
      flexDirection: 'row',
      alignItems: 'center',
      gap: 6,
    },
    bannerTitle: {
      color: colors.dangerText,
      fontWeight: '700',
      fontSize: 14,
      flexShrink: 1,
    },
    dismissBtn: {
      paddingHorizontal: 8,
      paddingVertical: 4,
      borderRadius: RADIUS.sm,
      backgroundColor: colors.surface,
      borderWidth: 1,
      borderColor: colors.dangerBorder,
    },
    dismiss: {
      color: colors.textMuted,
      fontSize: 12,
      fontWeight: '600',
    },
    bannerMessage: {
      color: colors.text,
      fontSize: 13,
      lineHeight: 18,
    },
    actionBtn: {
      alignSelf: 'flex-start',
      marginTop: 4,
      paddingHorizontal: 12,
      paddingVertical: 7,
      borderRadius: RADIUS.sm,
      backgroundColor: colors.danger,
    },
    actionText: {
      color: colors.textInverse,
      fontSize: 12,
      fontWeight: '700',
    },
    hint: {
      color: colors.textMuted,
      fontSize: 12,
    },
    pressed: {
      opacity: 0.82,
    },
  });
}

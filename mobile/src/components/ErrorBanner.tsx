import React from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';
import { COLORS } from '../theme/colors.ts';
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
  return (
    <View style={styles.banner} accessibilityRole="alert">
      <View style={styles.bannerHeader}>
        <Text style={styles.bannerTitle}>{error.title}</Text>
        {onDismiss ? (
          <Pressable onPress={onDismiss} hitSlop={8}>
            <Text style={styles.dismiss}>Dismiss</Text>
          </Pressable>
        ) : null}
      </View>
      <Text style={styles.bannerMessage}>{error.message}</Text>
      {onAction ? (
        <Pressable onPress={onAction} style={styles.actionBtn}>
          <Text style={styles.actionText}>{error.recoveryAction}</Text>
        </Pressable>
      ) : (
        <Text style={styles.hint}>{error.recoveryAction}</Text>
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  banner: {
    backgroundColor: COLORS.dangerSoft,
    borderColor: COLORS.danger,
    borderWidth: 1,
    borderRadius: 10,
    padding: 12,
    marginBottom: 12,
    gap: 6,
  },
  bannerHeader: {
    flexDirection: 'row',
    justifyContent: 'space-between',
    alignItems: 'center',
  },
  bannerTitle: {
    color: COLORS.danger,
    fontWeight: '700',
    fontSize: 14,
  },
  dismiss: {
    color: COLORS.textMuted,
    fontSize: 12,
    fontWeight: '600',
  },
  bannerMessage: {
    color: COLORS.text,
    fontSize: 13,
    lineHeight: 18,
  },
  actionBtn: {
    alignSelf: 'flex-start',
    marginTop: 4,
    paddingHorizontal: 10,
    paddingVertical: 6,
    borderRadius: 6,
    backgroundColor: COLORS.danger,
  },
  actionText: {
    color: '#FFFFFF',
    fontSize: 12,
    fontWeight: '600',
  },
  hint: {
    color: COLORS.textMuted,
    fontSize: 12,
  },
});

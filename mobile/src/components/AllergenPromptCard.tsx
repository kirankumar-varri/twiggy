import React, { useMemo } from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';
import { Ionicons } from '@expo/vector-icons';
import { RADIUS, SPACING, useThemeColors, type ThemeColors } from '../theme/colors.ts';

export function AllergenPromptCard({ onPress }: { onPress: () => void }) {
  const colors = useThemeColors();
  const styles = useMemo(() => createStyles(colors), [colors]);

  return (
    <View style={styles.card} accessibilityRole="alert">
      <View style={styles.header}>
        <View style={styles.iconWrap}>
          <Ionicons name="warning-outline" size={18} color={colors.warningText} />
        </View>
        <View style={styles.copy}>
          <Text style={styles.title}>Confirm your allergen profile</Text>
          <Text style={styles.body}>
            Pick your allergens or tap “No known allergies” before ordering. You can still browse menus normally.
          </Text>
        </View>
      </View>
      <Pressable
        style={({ pressed }) => [styles.cta, pressed && styles.ctaPressed]}
        onPress={onPress}
        accessibilityRole="button"
      >
        <Ionicons name="shield-checkmark-outline" size={15} color={colors.textInverse} />
        <Text style={styles.ctaText}>Set allergen profile</Text>
      </Pressable>
    </View>
  );
}

function createStyles(colors: ThemeColors) {
  return StyleSheet.create({
    card: {
      backgroundColor: colors.warningSoft,
      borderColor: colors.warningBorder,
      borderWidth: 1,
      borderRadius: RADIUS.lg,
      padding: SPACING.md,
      gap: SPACING.sm + 2,
    },
    header: {
      flexDirection: 'row',
      alignItems: 'flex-start',
      gap: SPACING.sm + 2,
    },
    iconWrap: {
      width: 30,
      height: 30,
      borderRadius: RADIUS.pill,
      backgroundColor: colors.surface,
      borderWidth: 1,
      borderColor: colors.warningBorder,
      alignItems: 'center',
      justifyContent: 'center',
    },
    copy: {
      flex: 1,
      gap: 2,
    },
    title: {
      fontSize: 14,
      fontWeight: '700',
      color: colors.warningText,
    },
    body: {
      fontSize: 12.5,
      lineHeight: 18,
      color: colors.text,
    },
    cta: {
      alignSelf: 'flex-start',
      flexDirection: 'row',
      alignItems: 'center',
      gap: 6,
      backgroundColor: colors.warning,
      borderRadius: RADIUS.sm,
      paddingHorizontal: 14,
      paddingVertical: 9,
    },
    ctaPressed: {
      opacity: 0.85,
    },
    ctaText: {
      color: colors.textInverse,
      fontSize: 13,
      fontWeight: '700',
    },
  });
}

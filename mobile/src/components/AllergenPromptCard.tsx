import React, { useMemo } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { AppButton } from './AppButton.tsx';
import { AppIcon } from './AppIcon.tsx';
import { useThemeColors, type ThemeColors } from '../theme/colors.ts';
import { RADII, SPACE, TYPOGRAPHY } from '../theme/tokens.ts';

export function AllergenPromptCard({ onPress }: { onPress: () => void }) {
  const colors = useThemeColors();
  const styles = useMemo(() => createStyles(colors), [colors]);

  return (
    <View style={styles.card} accessibilityRole="alert">
      <View style={styles.header}>
        <View style={styles.iconWrap}>
          <AppIcon name="warning-outline" size={18} color={colors.warningText} />
        </View>
        <View style={styles.copy}>
          <Text style={styles.title}>Confirm your allergen profile</Text>
          <Text style={styles.body}>
            Pick your allergens or tap “No known allergies” before ordering. You can still browse menus normally.
          </Text>
        </View>
      </View>
      <View style={styles.ctaWrap}>
        <AppButton
          label="Set allergen profile"
          icon="shield-checkmark-outline"
          size="sm"
          onPress={onPress}
          style={styles.cta}
        />
      </View>
    </View>
  );
}

function createStyles(colors: ThemeColors) {
  return StyleSheet.create({
    card: {
      backgroundColor: colors.warningSoft,
      borderColor: colors.warningBorder,
      borderWidth: 1,
      borderRadius: RADII.lg,
      padding: SPACE.md,
      gap: SPACE.sm + 2,
    },
    header: {
      flexDirection: 'row',
      alignItems: 'flex-start',
      gap: SPACE.sm + 2,
    },
    iconWrap: {
      width: 32,
      height: 32,
      borderRadius: RADII.pill,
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
      ...TYPOGRAPHY.bodyStrong,
      color: colors.warningText,
    },
    body: {
      fontSize: 12.5,
      lineHeight: 18,
      color: colors.text,
    },
    ctaWrap: {
      alignSelf: 'flex-start',
    },
    cta: {
      backgroundColor: colors.warning,
      borderColor: colors.warning,
    },
  });
}

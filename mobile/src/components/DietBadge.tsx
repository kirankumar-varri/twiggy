import React, { useMemo } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { useThemeColors, type ThemeColors } from '../theme/colors.ts';
import { RADII } from '../theme/tokens.ts';

/**
 * Standard Indian food-delivery diet indicator (square frame + dot/triangle)
 * with optional Jain emerald badge.
 */
export function DietBadge({
  vegType,
  jainFriendly = false,
}: {
  vegType: string;
  jainFriendly?: boolean;
}) {
  const colors = useThemeColors();
  const styles = useMemo(() => createStyles(colors), [colors]);
  const normalized = vegType.toUpperCase();

  const isVeg = normalized === 'VEG' || normalized === 'JAIN';
  const isEgg = normalized === 'EGG';
  const tone = isVeg ? colors.veg : isEgg ? colors.egg : colors.nonVeg;
  const soft = isVeg ? colors.vegSoft : isEgg ? colors.eggSoft : colors.nonVegSoft;
  const border = isVeg ? colors.vegBorder : isEgg ? colors.eggBorder : colors.nonVegBorder;
  const textColor = isVeg ? colors.vegText : isEgg ? colors.eggText : colors.nonVegText;
  const label = isVeg ? 'Veg' : isEgg ? 'Egg' : 'Non-veg';

  return (
    <View style={styles.row}>
      <View
        style={[styles.pill, { backgroundColor: soft, borderColor: border }]}
        accessibilityLabel={`${label} dish`}
      >
        <View style={[styles.markBox, { borderColor: tone }]}>
          <View style={[styles.markDot, { backgroundColor: tone }]} />
        </View>
        <Text style={[styles.pillText, { color: textColor }]}>{label}</Text>
      </View>

      {jainFriendly ? (
        <View
          style={[
            styles.pill,
            { backgroundColor: colors.jainSoft, borderColor: colors.jainBorder },
          ]}
          accessibilityLabel="Jain friendly"
        >
          <Text style={[styles.pillText, { color: colors.jainText }]}>Jain</Text>
        </View>
      ) : null}
    </View>
  );
}

/**
 * Computes a deterministic 2-letter restaurant monogram for card placeholders
 * when no restaurant image URL is present in the GraphQL contract.
 */
export function getRestaurantMonogram(name: string): string {
  const parts = name
    .trim()
    .split(/\s+/)
    .filter((w) => w.length > 0);
  if (parts.length === 0) return 'TG';
  if (parts.length === 1) return (parts[0] ?? 'TG').slice(0, 2).toUpperCase();
  return `${(parts[0] ?? '')[0] ?? ''}${(parts[1] ?? '')[0] ?? ''}`.toUpperCase();
}

function createStyles(_colors: ThemeColors) {
  return StyleSheet.create({
    row: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: 6,
      flexWrap: 'wrap',
    },
    pill: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: 4,
      paddingHorizontal: 6,
      paddingVertical: 2,
      borderRadius: RADII.xs,
      borderWidth: 1,
    },
    markBox: {
      width: 11,
      height: 11,
      borderRadius: 2,
      borderWidth: 1.4,
      alignItems: 'center',
      justifyContent: 'center',
    },
    markDot: {
      width: 5,
      height: 5,
      borderRadius: 2.5,
    },
    pillText: {
      fontSize: 10.5,
      fontWeight: '700',
    },
  });
}

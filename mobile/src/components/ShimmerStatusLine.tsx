import React, { useEffect, useMemo, useRef } from 'react';
import { Animated, Easing, StyleSheet, View } from 'react-native';
import { AppIcon } from './AppIcon.tsx';
import { useThemeColors, type ThemeColors } from '../theme/colors.ts';
import { RADII, SPACE } from '../theme/tokens.ts';

/**
 * Single warm plain-language shimmering status line shown while an assistant
 * step is in progress. Uses React Native's built-in Animated API only.
 */
export function ShimmerStatusLine({ label }: { label: string }) {
  const colors = useThemeColors();
  const styles = useMemo(() => createStyles(colors), [colors]);
  const pulse = useRef(new Animated.Value(0)).current;
  const sweep = useRef(new Animated.Value(0)).current;

  useEffect(() => {
    const pulseAnim = Animated.loop(
      Animated.sequence([
        Animated.timing(pulse, {
          toValue: 1,
          duration: 850,
          easing: Easing.inOut(Easing.ease),
          useNativeDriver: true,
        }),
        Animated.timing(pulse, {
          toValue: 0,
          duration: 850,
          easing: Easing.inOut(Easing.ease),
          useNativeDriver: true,
        }),
      ]),
    );

    const sweepAnim = Animated.loop(
      Animated.timing(sweep, {
        toValue: 1,
        duration: 1450,
        easing: Easing.inOut(Easing.ease),
        useNativeDriver: true,
      }),
    );

    pulseAnim.start();
    sweepAnim.start();

    return () => {
      pulseAnim.stop();
      sweepAnim.stop();
    };
  }, [pulse, sweep]);

  const textOpacity = pulse.interpolate({
    inputRange: [0, 1],
    outputRange: [0.58, 1],
  });

  const barTranslateX = sweep.interpolate({
    inputRange: [0, 1],
    outputRange: [-110, 220],
  });

  return (
    <View style={styles.container} accessibilityRole="text" accessibilityLiveRegion="polite">
      <View style={styles.labelRow}>
        <Animated.View style={{ opacity: textOpacity }}>
          <AppIcon name="sparkles-outline" size={14} color={colors.primaryText} />
        </Animated.View>
        <Animated.Text style={[styles.label, { opacity: textOpacity }]}>{label}…</Animated.Text>
      </View>
      <View style={styles.track}>
        <Animated.View style={[styles.highlight, { transform: [{ translateX: barTranslateX }] }]} />
      </View>
    </View>
  );
}

function createStyles(colors: ThemeColors) {
  return StyleSheet.create({
    container: {
      gap: 6,
      paddingVertical: 2,
    },
    labelRow: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: SPACE.xs + 2,
    },
    label: {
      fontSize: 13,
      fontWeight: '600',
      color: colors.primaryText,
      letterSpacing: 0.1,
    },
    track: {
      height: 4,
      width: 196,
      borderRadius: RADII.pill,
      backgroundColor: colors.shimmerBase,
      overflow: 'hidden',
    },
    highlight: {
      width: 96,
      height: '100%',
      borderRadius: RADII.pill,
      backgroundColor: colors.shimmerHighlight,
      opacity: 0.95,
    },
  });
}

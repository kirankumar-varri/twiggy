import React, { useEffect, useMemo, useState } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { RADIUS, SPACING, useThemeColors, type ThemeColors } from '../theme/colors.ts';

/**
 * Wraps sensitive one-time secret displays (e.g., PAT reveal) with screenshot prevention
 * when `expo-screen-capture` is installed in the Expo runtime (SEC-18).
 */
export function ScreenshotSafeView({
  active,
  children,
}: {
  active: boolean;
  children: React.ReactNode;
}) {
  const colors = useThemeColors();
  const styles = useMemo(() => createStyles(colors), [colors]);
  const [protectedActive, setProtectedActive] = useState(false);

  useEffect(() => {
    if (!active) {
      setProtectedActive(false);
      return;
    }

    let cancelled = false;
    let screenCapture: {
      preventScreenCaptureAsync?: (key?: string) => Promise<void>;
      allowScreenCaptureAsync?: (key?: string) => Promise<void>;
    } | null = null;

    try {
      // eslint-disable-next-line @typescript-eslint/no-require-imports
      screenCapture = require('expo-screen-capture');
      if (screenCapture?.preventScreenCaptureAsync) {
        screenCapture
          .preventScreenCaptureAsync('pat-reveal')
          .then(() => {
            if (!cancelled) setProtectedActive(true);
          })
          .catch(() => {
            if (!cancelled) setProtectedActive(false);
          });
      }
    } catch {
      setProtectedActive(false);
    }

    return () => {
      cancelled = true;
      screenCapture?.allowScreenCaptureAsync?.('pat-reveal').catch(() => undefined);
    };
  }, [active]);

  return (
    <View style={styles.container}>
      <Text style={styles.badge}>
        {protectedActive
          ? 'Screenshots blocked while this token is visible'
          : 'Hide this screen before sharing or capturing screenshots'}
      </Text>
      {children}
    </View>
  );
}

function createStyles(colors: ThemeColors) {
  return StyleSheet.create({
    container: {
      borderWidth: 1,
      borderColor: colors.warningBorder,
      backgroundColor: colors.warningSoft,
      borderRadius: RADIUS.md,
      padding: SPACING.md,
      gap: SPACING.sm,
    },
    badge: {
      fontSize: 12,
      fontWeight: '600',
      color: colors.warningText,
    },
  });
}

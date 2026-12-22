import React, { useMemo } from 'react';
import { Pressable, ScrollView, StyleSheet, Text, View } from 'react-native';
import { redactErrorText } from '../security/startupSafety.ts';
import { RADIUS, SPACING, useThemeColors, type ThemeColors } from '../theme/colors.ts';

interface BoundaryProps {
  children: React.ReactNode;
}

interface BoundaryState {
  error: Error | null;
}

export class StartupErrorBoundary extends React.Component<BoundaryProps, BoundaryState> {
  override state: BoundaryState = { error: null };

  static getDerivedStateFromError(error: Error): BoundaryState {
    return { error };
  }

  override componentDidCatch(_error: Error): void {
    // Error is displayed directly in the fallback UI without logging tokens or PII.
  }

  private readonly handleRetry = () => {
    this.setState({ error: null });
  };

  override render() {
    if (!this.state.error) {
      return this.props.children;
    }
    return (
      <StartupErrorView
        title="Unable to start Twiggy Genie"
        message={redactErrorText(this.state.error.message || this.state.error.name || 'Unexpected startup error')}
        onRetry={this.handleRetry}
      />
    );
  }
}

export function StartupErrorView({
  title,
  message,
  onRetry,
  onSecondaryAction,
  secondaryLabel,
}: {
  title: string;
  message: string;
  onRetry: () => void;
  onSecondaryAction?: () => void;
  secondaryLabel?: string;
}) {
  const colors = useThemeColors();
  const styles = useMemo(() => createStyles(colors), [colors]);

  return (
    <View style={styles.root}>
      <ScrollView contentContainerStyle={styles.cardWrap}>
        <View style={styles.card} accessibilityRole="alert">
          <Text style={styles.brand}>Twiggy Genie</Text>
          <Text style={styles.title}>{title}</Text>
          <Text style={styles.message}>{redactErrorText(message)}</Text>
          <Pressable
            style={({ pressed }) => [styles.primaryBtn, pressed && styles.pressed]}
            onPress={onRetry}
          >
            <Text style={styles.primaryBtnText}>Retry</Text>
          </Pressable>
          {onSecondaryAction && secondaryLabel ? (
            <Pressable
              style={({ pressed }) => [styles.secondaryBtn, pressed && styles.pressed]}
              onPress={onSecondaryAction}
            >
              <Text style={styles.secondaryBtnText}>{secondaryLabel}</Text>
            </Pressable>
          ) : null}
        </View>
      </ScrollView>
    </View>
  );
}

function createStyles(colors: ThemeColors) {
  return StyleSheet.create({
    root: {
      flex: 1,
      backgroundColor: colors.bg,
    },
    cardWrap: {
      flexGrow: 1,
      justifyContent: 'center',
      padding: SPACING.xl + 2,
    },
    card: {
      backgroundColor: colors.surface,
      borderRadius: RADIUS.xl,
      borderWidth: 1,
      borderColor: colors.dangerBorder,
      padding: SPACING.xxl - 2,
      gap: SPACING.md,
    },
    brand: {
      fontSize: 22,
      fontWeight: '800',
      color: colors.primaryText,
    },
    title: {
      fontSize: 18,
      fontWeight: '700',
      color: colors.dangerText,
    },
    message: {
      fontSize: 14,
      lineHeight: 20,
      color: colors.text,
    },
    primaryBtn: {
      backgroundColor: colors.primary,
      borderRadius: RADIUS.md,
      paddingVertical: 13,
      alignItems: 'center',
      marginTop: 4,
    },
    primaryBtnText: {
      color: colors.textInverse,
      fontSize: 15,
      fontWeight: '700',
    },
    secondaryBtn: {
      backgroundColor: colors.surfaceMuted,
      borderWidth: 1,
      borderColor: colors.border,
      borderRadius: RADIUS.md,
      paddingVertical: 12,
      alignItems: 'center',
    },
    secondaryBtnText: {
      color: colors.text,
      fontSize: 14,
      fontWeight: '600',
    },
    pressed: {
      opacity: 0.85,
    },
  });
}

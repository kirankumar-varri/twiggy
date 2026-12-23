import React, { useMemo } from 'react';
import { ScrollView, StyleSheet, Text, View } from 'react-native';
import { AppButton } from './AppButton.tsx';
import { AppIcon } from './AppIcon.tsx';
import { redactErrorText } from '../security/startupSafety.ts';
import { useThemeColors, type ThemeColors } from '../theme/colors.ts';
import { RADII, SPACE, TYPOGRAPHY } from '../theme/tokens.ts';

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
          <View style={styles.iconCircle}>
            <AppIcon name="alert-circle-outline" size={28} color={colors.dangerText} />
          </View>
          <Text style={styles.brand}>Twiggy Genie</Text>
          <Text style={styles.title}>{title}</Text>
          <Text style={styles.message}>{redactErrorText(message)}</Text>
          <View style={styles.actions}>
            <AppButton
              label="Retry"
              icon="refresh-outline"
              size="lg"
              onPress={onRetry}
              fullWidth
            />
            {onSecondaryAction && secondaryLabel ? (
              <AppButton
                label={secondaryLabel}
                variant="secondary"
                size="md"
                onPress={onSecondaryAction}
                fullWidth
              />
            ) : null}
          </View>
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
      padding: SPACE.xl,
    },
    card: {
      backgroundColor: colors.surface,
      borderRadius: RADII.xl,
      borderWidth: 1,
      borderColor: colors.dangerBorder,
      padding: SPACE.xxl,
      gap: SPACE.md,
    },
    iconCircle: {
      width: 48,
      height: 48,
      borderRadius: 24,
      backgroundColor: colors.dangerSoft,
      borderWidth: 1,
      borderColor: colors.dangerBorder,
      alignItems: 'center',
      justifyContent: 'center',
    },
    brand: {
      ...TYPOGRAPHY.title,
      color: colors.primaryText,
    },
    title: {
      ...TYPOGRAPHY.heading,
      color: colors.dangerText,
    },
    message: {
      ...TYPOGRAPHY.body,
      color: colors.text,
    },
    actions: {
      gap: SPACE.sm,
      marginTop: SPACE.xs,
    },
  });
}

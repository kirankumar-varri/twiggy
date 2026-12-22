import React from 'react';
import { Pressable, ScrollView, StyleSheet, Text, View } from 'react-native';
import { redactErrorText } from '../security/startupSafety.ts';
import { COLORS } from '../theme/colors.ts';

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
  return (
    <View style={styles.root}>
      <ScrollView contentContainerStyle={styles.cardWrap}>
        <View style={styles.card} accessibilityRole="alert">
          <Text style={styles.brand}>Twiggy Genie</Text>
          <Text style={styles.title}>{title}</Text>
          <Text style={styles.message}>{redactErrorText(message)}</Text>
          <Pressable style={styles.primaryBtn} onPress={onRetry}>
            <Text style={styles.primaryBtnText}>Retry</Text>
          </Pressable>
          {onSecondaryAction && secondaryLabel ? (
            <Pressable style={styles.secondaryBtn} onPress={onSecondaryAction}>
              <Text style={styles.secondaryBtnText}>{secondaryLabel}</Text>
            </Pressable>
          ) : null}
        </View>
      </ScrollView>
    </View>
  );
}

const styles = StyleSheet.create({
  root: {
    flex: 1,
    backgroundColor: COLORS.bg,
  },
  cardWrap: {
    flexGrow: 1,
    justifyContent: 'center',
    padding: 20,
  },
  card: {
    backgroundColor: COLORS.surface,
    borderRadius: 16,
    borderWidth: 1,
    borderColor: COLORS.danger,
    padding: 22,
    gap: 12,
  },
  brand: {
    fontSize: 22,
    fontWeight: '800',
    color: COLORS.primary,
  },
  title: {
    fontSize: 18,
    fontWeight: '700',
    color: COLORS.danger,
  },
  message: {
    fontSize: 14,
    lineHeight: 20,
    color: COLORS.text,
  },
  primaryBtn: {
    backgroundColor: COLORS.primary,
    borderRadius: 10,
    paddingVertical: 13,
    alignItems: 'center',
    marginTop: 4,
  },
  primaryBtnText: {
    color: '#FFFFFF',
    fontSize: 15,
    fontWeight: '700',
  },
  secondaryBtn: {
    backgroundColor: COLORS.surfaceMuted,
    borderRadius: 10,
    paddingVertical: 12,
    alignItems: 'center',
  },
  secondaryBtnText: {
    color: COLORS.text,
    fontSize: 14,
    fontWeight: '600',
  },
});

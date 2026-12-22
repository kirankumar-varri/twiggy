import React, { useEffect, useMemo, useState } from 'react';
import {
  ActivityIndicator,
  Modal,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  View,
} from 'react-native';
import {
  acknowledgeHighValue,
  canSubmitApproval,
  getRemainingExpiryMs,
  tickExpiry,
  type ApprovalState,
} from '../domain/approvalLogic.ts';
import { formatCountdown, formatEtaBasis, formatPaise } from '../domain/format.ts';
import { getErrorPresentation } from '../errors/errorMap.ts';
import { RADIUS, SPACING, useThemeColors, type ThemeColors } from '../theme/colors.ts';

export function ApprovalSheet({
  visible,
  state,
  onStateChange,
  onApproveAndPlace,
  onRefreshPreview,
  onClose,
}: {
  visible: boolean;
  state: ApprovalState;
  onStateChange: (next: ApprovalState) => void;
  onApproveAndPlace: () => Promise<void>;
  onRefreshPreview: () => Promise<void>;
  onClose: () => void;
}) {
  const colors = useThemeColors();
  const styles = useMemo(() => createStyles(colors), [colors]);
  const [nowMs, setNowMs] = useState(() => Date.now());

  useEffect(() => {
    if (!visible || !state.preview) return;
    const timer = setInterval(() => {
      const current = Date.now();
      setNowMs(current);
      const ticked = tickExpiry(state, current);
      if (ticked.phase !== state.phase) {
        onStateChange(ticked);
      }
    }, 1000);
    return () => clearInterval(timer);
  }, [visible, state, onStateChange]);

  const preview = state.preview;
  if (!preview) return null;

  const remainingMs = getRemainingExpiryMs(preview, nowMs);
  const expired = state.phase === 'expired' || remainingMs <= 0;
  const cartChanged = state.phase === 'cart_changed';
  const submittable = canSubmitApproval(state, nowMs);
  const needsHighValueStep = state.highValueRequired && !state.highValueAcknowledged;
  const errorView = state.errorCode ? getErrorPresentation(state.errorCode, state.errorMessage ?? undefined) : null;

  return (
    <Modal visible={visible} animationType="slide" transparent onRequestClose={onClose}>
      <View style={styles.backdrop}>
        <View style={styles.sheet}>
          <View style={styles.header}>
            <Text style={styles.title}>Confirm Your Order</Text>
            <View style={[styles.timerPill, expired && styles.timerExpired]}>
              <Text style={[styles.timerText, expired && styles.timerExpiredText]}>
                {expired ? 'Expired' : `Expires in ${formatCountdown(remainingMs)}`}
              </Text>
            </View>
          </View>

          <ScrollView style={styles.body} contentContainerStyle={styles.bodyContent}>
            <Text style={styles.restaurant}>{preview.restaurantName}</Text>
            <Text style={styles.meta}>
              Deliver to: {preview.addressLabel}  |  ETA {preview.etaMinutes} min ({formatEtaBasis(preview.etaBasis)})
            </Text>
            <Text style={styles.meta}>Cart rev #{preview.cartRevision}</Text>

            <View style={styles.divider} />

            {preview.items.map((item) => (
              <View key={item.dishId} style={styles.row}>
                <Text style={styles.itemName}>
                  {item.quantity} x {item.name}
                </Text>
                <Text style={styles.amount}>{formatPaise(item.lineTotalPaise)}</Text>
              </View>
            ))}

            <View style={styles.divider} />

            <View style={styles.row}>
              <Text style={styles.muted}>Items subtotal</Text>
              <Text style={styles.amount}>{formatPaise(preview.pricing.itemsSubtotalPaise)}</Text>
            </View>
            <View style={styles.row}>
              <Text style={styles.muted}>Packaging fee</Text>
              <Text style={styles.amount}>{formatPaise(preview.pricing.packagingFeePaise)}</Text>
            </View>
            <View style={styles.row}>
              <Text style={styles.muted}>Delivery fee</Text>
              <Text style={styles.amount}>{formatPaise(preview.pricing.deliveryFeePaise)}</Text>
            </View>
            <View style={styles.row}>
              <Text style={styles.muted}>GST (5%)</Text>
              <Text style={styles.amount}>{formatPaise(preview.pricing.taxPaise)}</Text>
            </View>
            <View style={styles.row}>
              <Text style={styles.totalLabel}>Payable total</Text>
              <Text style={styles.totalValue}>{formatPaise(preview.pricing.payableTotalPaise)}</Text>
            </View>

            {state.highValueRequired ? (
              <View style={styles.highValueBox}>
                <Text style={styles.highValueTitle}>High-value order check (above ₹2,000)</Text>
                <Text style={styles.highValueBody}>
                  This order totals {formatPaise(preview.pricing.payableTotalPaise)}. Confirm this extra step to enable placement.
                </Text>
                <Pressable
                  disabled={expired || cartChanged || state.inFlight}
                  onPress={() => onStateChange(acknowledgeHighValue(state, Date.now()))}
                  style={({ pressed }) => [
                    styles.ackBtn,
                    state.highValueAcknowledged && styles.ackBtnDone,
                    (expired || cartChanged) && styles.disabled,
                    pressed && styles.pressed,
                  ]}
                >
                  <Text style={styles.ackBtnText}>
                    {state.highValueAcknowledged
                      ? 'High-value order acknowledged'
                      : 'I acknowledge this order is over ₹2,000'}
                  </Text>
                </Pressable>
              </View>
            ) : null}

            {errorView ? (
              <View style={styles.errorBox}>
                <Text style={styles.errorTitle}>{errorView.title}</Text>
                <Text style={styles.errorText}>{errorView.message}</Text>
              </View>
            ) : null}
          </ScrollView>

          <View style={styles.footer}>
            {expired || cartChanged ? (
              <Pressable
                style={({ pressed }) => [styles.primaryBtn, pressed && styles.pressed]}
                onPress={onRefreshPreview}
              >
                <Text style={styles.primaryBtnText}>Refresh Preview</Text>
              </Pressable>
            ) : (
              <Pressable
                style={({ pressed }) => [
                  styles.primaryBtn,
                  (!submittable || state.inFlight) && styles.disabled,
                  pressed && submittable && !state.inFlight && styles.pressed,
                ]}
                disabled={!submittable || state.inFlight}
                onPress={onApproveAndPlace}
              >
                {state.inFlight ? (
                  <ActivityIndicator color={colors.textInverse} />
                ) : (
                  <Text style={styles.primaryBtnText}>
                    {needsHighValueStep
                      ? 'Complete High-Value Check Above'
                      : `Approve & Place ${formatPaise(preview.pricing.payableTotalPaise)}`}
                  </Text>
                )}
              </Pressable>
            )}

            <Pressable
              style={({ pressed }) => [styles.secondaryBtn, pressed && styles.pressed]}
              onPress={onClose}
              disabled={state.inFlight}
            >
              <Text style={styles.secondaryBtnText}>Cancel</Text>
            </Pressable>
          </View>
        </View>
      </View>
    </Modal>
  );
}

function createStyles(colors: ThemeColors) {
  return StyleSheet.create({
    backdrop: {
      flex: 1,
      backgroundColor: colors.backdrop,
      justifyContent: 'flex-end',
    },
    sheet: {
      backgroundColor: colors.surface,
      borderTopLeftRadius: 20,
      borderTopRightRadius: 20,
      borderTopWidth: 1,
      borderColor: colors.border,
      maxHeight: '88%',
      paddingBottom: SPACING.xl + 2,
    },
    header: {
      flexDirection: 'row',
      justifyContent: 'space-between',
      alignItems: 'center',
      padding: SPACING.xl - 2,
      borderBottomWidth: 1,
      borderBottomColor: colors.border,
    },
    title: {
      fontSize: 18,
      fontWeight: '700',
      color: colors.text,
    },
    timerPill: {
      backgroundColor: colors.infoSoft,
      borderWidth: 1,
      borderColor: colors.infoBorder,
      paddingHorizontal: 10,
      paddingVertical: 4,
      borderRadius: RADIUS.pill,
    },
    timerExpired: {
      backgroundColor: colors.dangerSoft,
      borderColor: colors.dangerBorder,
    },
    timerText: {
      fontSize: 12,
      fontWeight: '600',
      color: colors.infoText,
    },
    timerExpiredText: {
      color: colors.dangerText,
    },
    body: {
      maxHeight: 420,
    },
    bodyContent: {
      padding: SPACING.xl - 2,
      gap: SPACING.sm,
    },
    restaurant: {
      fontSize: 16,
      fontWeight: '700',
      color: colors.text,
    },
    meta: {
      fontSize: 13,
      color: colors.textMuted,
    },
    divider: {
      height: 1,
      backgroundColor: colors.border,
      marginVertical: 6,
    },
    row: {
      flexDirection: 'row',
      justifyContent: 'space-between',
      alignItems: 'center',
    },
    itemName: {
      fontSize: 14,
      color: colors.text,
      flex: 1,
      paddingRight: 12,
    },
    muted: {
      fontSize: 13,
      color: colors.textMuted,
    },
    amount: {
      fontSize: 14,
      color: colors.text,
      fontVariant: ['tabular-nums'],
    },
    totalLabel: {
      fontSize: 15,
      fontWeight: '700',
      color: colors.text,
    },
    totalValue: {
      fontSize: 16,
      fontWeight: '700',
      color: colors.primaryText,
      fontVariant: ['tabular-nums'],
    },
    highValueBox: {
      marginTop: 10,
      backgroundColor: colors.warningSoft,
      borderColor: colors.warningBorder,
      borderWidth: 1,
      borderRadius: RADIUS.md,
      padding: SPACING.md,
      gap: SPACING.sm,
    },
    highValueTitle: {
      fontSize: 14,
      fontWeight: '700',
      color: colors.warningText,
    },
    highValueBody: {
      fontSize: 13,
      color: colors.text,
      lineHeight: 18,
    },
    ackBtn: {
      backgroundColor: colors.warning,
      borderRadius: RADIUS.sm,
      paddingVertical: 10,
      alignItems: 'center',
    },
    ackBtnDone: {
      backgroundColor: colors.success,
    },
    ackBtnText: {
      color: colors.textInverse,
      fontWeight: '700',
      fontSize: 13,
    },
    errorBox: {
      marginTop: 8,
      backgroundColor: colors.dangerSoft,
      borderColor: colors.dangerBorder,
      borderWidth: 1,
      borderRadius: RADIUS.sm,
      padding: 10,
      gap: 4,
    },
    errorTitle: {
      color: colors.dangerText,
      fontWeight: '700',
      fontSize: 13,
    },
    errorText: {
      color: colors.text,
      fontSize: 13,
    },
    footer: {
      paddingHorizontal: SPACING.xl - 2,
      paddingTop: SPACING.md,
      gap: SPACING.sm,
    },
    primaryBtn: {
      backgroundColor: colors.primary,
      borderRadius: RADIUS.md,
      paddingVertical: 14,
      alignItems: 'center',
    },
    primaryBtnText: {
      color: colors.textInverse,
      fontWeight: '700',
      fontSize: 15,
    },
    secondaryBtn: {
      borderRadius: RADIUS.md,
      paddingVertical: 11,
      alignItems: 'center',
      backgroundColor: colors.surfaceMuted,
      borderWidth: 1,
      borderColor: colors.border,
    },
    secondaryBtnText: {
      color: colors.text,
      fontWeight: '600',
      fontSize: 14,
    },
    pressed: {
      opacity: 0.85,
    },
    disabled: {
      opacity: 0.45,
    },
  });
}

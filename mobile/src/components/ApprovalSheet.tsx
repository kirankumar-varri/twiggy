import React, { useEffect, useMemo, useState } from 'react';
import { Modal, ScrollView, StyleSheet, Text, View } from 'react-native';
import {
  acknowledgeHighValue,
  canSubmitApproval,
  getRemainingExpiryMs,
  tickExpiry,
  type ApprovalState,
} from '../domain/approvalLogic.ts';
import { formatCountdown, formatEtaBasis, formatPaise } from '../domain/format.ts';
import { getErrorPresentation } from '../errors/errorMap.ts';
import { AppButton } from './AppButton.tsx';
import { AppIcon } from './AppIcon.tsx';
import { useThemeColors, type ThemeColors } from '../theme/colors.ts';
import { RADII, SPACE, TYPOGRAPHY } from '../theme/tokens.ts';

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
          <View style={styles.grabber} />
          <View style={styles.header}>
            <View style={styles.titleRow}>
              <AppIcon name="shield-checkmark-outline" size={20} color={colors.primaryText} />
              <Text style={styles.title}>Confirm Your Order</Text>
            </View>
            <View style={[styles.timerPill, expired && styles.timerExpired]}>
              <AppIcon
                name="time-outline"
                size={13}
                color={expired ? colors.dangerText : colors.infoText}
              />
              <Text style={[styles.timerText, expired && styles.timerExpiredText]}>
                {expired ? 'Expired' : formatCountdown(remainingMs)}
              </Text>
            </View>
          </View>

          <ScrollView style={styles.body} contentContainerStyle={styles.bodyContent}>
            <View style={styles.metaCard}>
              <Text style={styles.restaurant}>{preview.restaurantName}</Text>
              <Text style={styles.meta}>
                Deliver to: {preview.addressLabel}  •  ETA {preview.etaMinutes} min ({formatEtaBasis(preview.etaBasis)})
              </Text>
              <Text style={styles.meta}>Cart revision #{preview.cartRevision}</Text>
            </View>

            <View style={styles.itemsCard}>
              {preview.items.map((item) => (
                <View key={item.dishId} style={styles.row}>
                  <Text style={styles.itemName}>
                    {item.quantity} × {item.name}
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

              <View style={styles.divider} />

              <View style={styles.row}>
                <Text style={styles.totalLabel}>Payable total</Text>
                <Text style={styles.totalValue}>{formatPaise(preview.pricing.payableTotalPaise)}</Text>
              </View>
            </View>

            {state.highValueRequired ? (
              <View style={styles.highValueBox}>
                <View style={styles.highValueHeader}>
                  <AppIcon name="warning-outline" size={16} color={colors.warningText} />
                  <Text style={styles.highValueTitle}>High-value order check (above ₹2,000)</Text>
                </View>
                <Text style={styles.highValueBody}>
                  This order totals {formatPaise(preview.pricing.payableTotalPaise)}. Confirm this extra step to enable placement.
                </Text>
                <AppButton
                  label={
                    state.highValueAcknowledged
                      ? 'High-value order acknowledged'
                      : 'I acknowledge this order is over ₹2,000'
                  }
                  icon={state.highValueAcknowledged ? 'checkmark-circle' : 'shield-checkmark-outline'}
                  size="sm"
                  disabled={expired || cartChanged || state.inFlight}
                  onPress={() => onStateChange(acknowledgeHighValue(state, Date.now()))}
                  style={[
                    styles.ackBtn,
                    state.highValueAcknowledged && styles.ackBtnDone,
                  ]}
                  fullWidth
                />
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
              <AppButton
                label="Refresh Preview"
                icon="refresh-outline"
                size="lg"
                onPress={onRefreshPreview}
                fullWidth
              />
            ) : (
              <AppButton
                label={
                  needsHighValueStep
                    ? 'Complete High-Value Check Above'
                    : `Approve & Place ${formatPaise(preview.pricing.payableTotalPaise)}`
                }
                icon={needsHighValueStep ? 'lock-closed-outline' : 'checkmark-circle-outline'}
                size="lg"
                loading={state.inFlight}
                disabled={!submittable || state.inFlight}
                onPress={onApproveAndPlace}
                fullWidth
              />
            )}

            <AppButton
              label="Cancel"
              variant="secondary"
              size="md"
              onPress={onClose}
              disabled={state.inFlight}
              fullWidth
            />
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
      borderTopLeftRadius: RADII.xl,
      borderTopRightRadius: RADII.xl,
      borderTopWidth: 1,
      borderColor: colors.border,
      maxHeight: '90%',
      paddingBottom: SPACE.xl,
    },
    grabber: {
      alignSelf: 'center',
      width: 40,
      height: 4,
      borderRadius: 2,
      backgroundColor: colors.borderStrong,
      marginTop: SPACE.sm,
    },
    header: {
      flexDirection: 'row',
      justifyContent: 'space-between',
      alignItems: 'center',
      paddingHorizontal: SPACE.lg,
      paddingVertical: SPACE.md,
      borderBottomWidth: 1,
      borderBottomColor: colors.border,
    },
    titleRow: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: SPACE.sm,
    },
    title: {
      ...TYPOGRAPHY.heading,
      color: colors.text,
    },
    timerPill: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: 4,
      backgroundColor: colors.infoSoft,
      borderWidth: 1,
      borderColor: colors.infoBorder,
      paddingHorizontal: 10,
      paddingVertical: 4,
      borderRadius: RADII.pill,
    },
    timerExpired: {
      backgroundColor: colors.dangerSoft,
      borderColor: colors.dangerBorder,
    },
    timerText: {
      fontSize: 12,
      fontWeight: '700',
      color: colors.infoText,
      fontVariant: ['tabular-nums'],
    },
    timerExpiredText: {
      color: colors.dangerText,
    },
    body: {
      maxHeight: 420,
    },
    bodyContent: {
      padding: SPACE.lg,
      gap: SPACE.md,
    },
    metaCard: {
      backgroundColor: colors.surfaceMuted,
      borderWidth: 1,
      borderColor: colors.border,
      borderRadius: RADII.md,
      padding: SPACE.md,
      gap: 3,
    },
    restaurant: {
      ...TYPOGRAPHY.subheading,
      color: colors.text,
    },
    meta: {
      ...TYPOGRAPHY.caption,
      color: colors.textMuted,
    },
    itemsCard: {
      backgroundColor: colors.surfaceMuted,
      borderWidth: 1,
      borderColor: colors.border,
      borderRadius: RADII.md,
      padding: SPACE.md,
      gap: 6,
    },
    divider: {
      height: 1,
      backgroundColor: colors.border,
      marginVertical: 4,
    },
    row: {
      flexDirection: 'row',
      justifyContent: 'space-between',
      alignItems: 'center',
    },
    itemName: {
      ...TYPOGRAPHY.body,
      color: colors.text,
      flex: 1,
      paddingRight: 12,
    },
    muted: {
      fontSize: 13,
      color: colors.textMuted,
    },
    amount: {
      ...TYPOGRAPHY.bodyStrong,
      color: colors.text,
      fontVariant: ['tabular-nums'],
    },
    totalLabel: {
      fontSize: 15,
      fontWeight: '700',
      color: colors.text,
    },
    totalValue: {
      fontSize: 17,
      fontWeight: '800',
      color: colors.primaryText,
      fontVariant: ['tabular-nums'],
    },
    highValueBox: {
      backgroundColor: colors.warningSoft,
      borderColor: colors.warningBorder,
      borderWidth: 1,
      borderRadius: RADII.md,
      padding: SPACE.md,
      gap: SPACE.sm,
    },
    highValueHeader: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: 6,
    },
    highValueTitle: {
      ...TYPOGRAPHY.bodyStrong,
      color: colors.warningText,
      flex: 1,
    },
    highValueBody: {
      fontSize: 13,
      color: colors.text,
      lineHeight: 18,
    },
    ackBtn: {
      backgroundColor: colors.warning,
      borderColor: colors.warning,
    },
    ackBtnDone: {
      backgroundColor: colors.success,
      borderColor: colors.success,
    },
    errorBox: {
      backgroundColor: colors.dangerSoft,
      borderColor: colors.dangerBorder,
      borderWidth: 1,
      borderRadius: RADII.sm,
      padding: SPACE.md - 2,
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
      paddingHorizontal: SPACE.lg,
      paddingTop: SPACE.md,
      gap: SPACE.sm,
      borderTopWidth: 1,
      borderTopColor: colors.border,
    },
  });
}

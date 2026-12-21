import React, { useEffect, useState } from 'react';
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
import { COLORS } from '../theme/colors.ts';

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
                  style={[
                    styles.ackBtn,
                    state.highValueAcknowledged && styles.ackBtnDone,
                    (expired || cartChanged) && styles.disabled,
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
              <Pressable style={styles.primaryBtn} onPress={onRefreshPreview}>
                <Text style={styles.primaryBtnText}>Refresh Preview</Text>
              </Pressable>
            ) : (
              <Pressable
                style={[styles.primaryBtn, (!submittable || state.inFlight) && styles.disabled]}
                disabled={!submittable || state.inFlight}
                onPress={onApproveAndPlace}
              >
                {state.inFlight ? (
                  <ActivityIndicator color="#FFFFFF" />
                ) : (
                  <Text style={styles.primaryBtnText}>
                    {needsHighValueStep
                      ? 'Complete High-Value Check Above'
                      : `Approve & Place ${formatPaise(preview.pricing.payableTotalPaise)}`}
                  </Text>
                )}
              </Pressable>
            )}

            <Pressable style={styles.secondaryBtn} onPress={onClose} disabled={state.inFlight}>
              <Text style={styles.secondaryBtnText}>Cancel</Text>
            </Pressable>
          </View>
        </View>
      </View>
    </Modal>
  );
}

const styles = StyleSheet.create({
  backdrop: {
    flex: 1,
    backgroundColor: 'rgba(28, 25, 23, 0.5)',
    justifyContent: 'flex-end',
  },
  sheet: {
    backgroundColor: COLORS.surface,
    borderTopLeftRadius: 20,
    borderTopRightRadius: 20,
    maxHeight: '88%',
    paddingBottom: 20,
  },
  header: {
    flexDirection: 'row',
    justifyContent: 'space-between',
    alignItems: 'center',
    padding: 16,
    borderBottomWidth: 1,
    borderBottomColor: COLORS.border,
  },
  title: {
    fontSize: 18,
    fontWeight: '700',
    color: COLORS.text,
  },
  timerPill: {
    backgroundColor: COLORS.infoSoft,
    paddingHorizontal: 10,
    paddingVertical: 4,
    borderRadius: 999,
  },
  timerExpired: {
    backgroundColor: COLORS.dangerSoft,
  },
  timerText: {
    fontSize: 12,
    fontWeight: '600',
    color: COLORS.info,
  },
  timerExpiredText: {
    color: COLORS.danger,
  },
  body: {
    maxHeight: 420,
  },
  bodyContent: {
    padding: 16,
    gap: 8,
  },
  restaurant: {
    fontSize: 16,
    fontWeight: '700',
    color: COLORS.text,
  },
  meta: {
    fontSize: 13,
    color: COLORS.textMuted,
  },
  divider: {
    height: 1,
    backgroundColor: COLORS.border,
    marginVertical: 6,
  },
  row: {
    flexDirection: 'row',
    justifyContent: 'space-between',
    alignItems: 'center',
  },
  itemName: {
    fontSize: 14,
    color: COLORS.text,
    flex: 1,
    paddingRight: 12,
  },
  muted: {
    fontSize: 13,
    color: COLORS.textMuted,
  },
  amount: {
    fontSize: 14,
    color: COLORS.text,
    fontVariant: ['tabular-nums'],
  },
  totalLabel: {
    fontSize: 15,
    fontWeight: '700',
    color: COLORS.text,
  },
  totalValue: {
    fontSize: 16,
    fontWeight: '700',
    color: COLORS.primary,
    fontVariant: ['tabular-nums'],
  },
  highValueBox: {
    marginTop: 10,
    backgroundColor: COLORS.warningSoft,
    borderColor: COLORS.warning,
    borderWidth: 1,
    borderRadius: 10,
    padding: 12,
    gap: 8,
  },
  highValueTitle: {
    fontSize: 14,
    fontWeight: '700',
    color: COLORS.warning,
  },
  highValueBody: {
    fontSize: 13,
    color: COLORS.text,
    lineHeight: 18,
  },
  ackBtn: {
    backgroundColor: COLORS.warning,
    borderRadius: 8,
    paddingVertical: 10,
    alignItems: 'center',
  },
  ackBtnDone: {
    backgroundColor: COLORS.success,
  },
  ackBtnText: {
    color: '#FFFFFF',
    fontWeight: '700',
    fontSize: 13,
  },
  errorBox: {
    marginTop: 8,
    backgroundColor: COLORS.dangerSoft,
    borderColor: COLORS.danger,
    borderWidth: 1,
    borderRadius: 8,
    padding: 10,
    gap: 4,
  },
  errorTitle: {
    color: COLORS.danger,
    fontWeight: '700',
    fontSize: 13,
  },
  errorText: {
    color: COLORS.text,
    fontSize: 13,
  },
  footer: {
    paddingHorizontal: 16,
    paddingTop: 12,
    gap: 8,
  },
  primaryBtn: {
    backgroundColor: COLORS.primary,
    borderRadius: 10,
    paddingVertical: 14,
    alignItems: 'center',
  },
  primaryBtnText: {
    color: '#FFFFFF',
    fontWeight: '700',
    fontSize: 15,
  },
  secondaryBtn: {
    borderRadius: 10,
    paddingVertical: 11,
    alignItems: 'center',
    backgroundColor: COLORS.surfaceMuted,
  },
  secondaryBtnText: {
    color: COLORS.text,
    fontWeight: '600',
    fontSize: 14,
  },
  disabled: {
    opacity: 0.45,
  },
});

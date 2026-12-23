import React, { useCallback, useEffect, useMemo, useState } from 'react';
import {
  ActivityIndicator,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  View,
} from 'react-native';
import { useRouter } from 'expo-router';
import { useApp } from '../src/context/AppContext.tsx';
import { AppButton } from '../src/components/AppButton.tsx';
import { AppIcon } from '../src/components/AppIcon.tsx';
import { ApprovalSheet } from '../src/components/ApprovalSheet.tsx';
import { ErrorBanner } from '../src/components/ErrorBanner.tsx';
import {
  beginApprovalSubmit,
  completeWithOrder,
  createInitialApprovalState,
  failApprovalSubmit,
  loadPreview,
  type ApprovalState,
} from '../src/domain/approvalLogic.ts';
import { formatEtaBasis, formatPaise } from '../src/domain/format.ts';
import {
  getApiNotConfiguredPresentation,
  getErrorPresentation,
  getOfflineErrorPresentation,
  type ErrorPresentation,
} from '../src/errors/errorMap.ts';
import type {
  Address,
  ApproveOrderResult,
  PlaceOrderResult,
  PreviewOrderResult,
} from '../src/graphql/types.ts';
import { GraphQLClientError } from '../src/api/graphqlClient.ts';
import { useThemeColors, type ThemeColors } from '../src/theme/colors.ts';
import { RADII, SHADOWS, SPACE, TYPOGRAPHY } from '../src/theme/tokens.ts';

export default function CheckoutScreen() {
  const { client, refreshCart } = useApp();
  const colors = useThemeColors();
  const styles = useMemo(() => createStyles(colors), [colors]);
  const router = useRouter();
  const [addresses, setAddresses] = useState<Address[]>([]);
  const [selectedAddressId, setSelectedAddressId] = useState<string | null>(null);
  const [approvalState, setApprovalState] = useState<ApprovalState>(createInitialApprovalState);
  const [sheetVisible, setSheetVisible] = useState(false);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<ErrorPresentation | null>(null);

  const fetchAddressesAndPreview = useCallback(
    async (addressIdOverride?: string | null) => {
      setLoading(true);
      setError(null);
      try {
        const addrData = await client.request<{ addresses: Address[] }>('Addresses');
        setAddresses(addrData.addresses);
        const chosenId =
          addressIdOverride ??
          selectedAddressId ??
          addrData.addresses.find((a) => a.isDefault)?.id ??
          addrData.addresses[0]?.id ??
          null;
        setSelectedAddressId(chosenId);

        const previewData = await client.request<{ previewOrder: PreviewOrderResult }>('PreviewOrder', {
          addressId: chosenId,
        });
        const result = previewData.previewOrder;
        if (result.__typename === 'PolicyViolation') {
          setApprovalState(createInitialApprovalState());
          setSheetVisible(false);
          setError(getErrorPresentation(result.code, result.message));
          return;
        }
        setApprovalState(loadPreview(result, Date.now()));
      } catch (err) {
        if (err instanceof GraphQLClientError) {
          if (err.kind === 'unconfigured') {
            setError(getApiNotConfiguredPresentation());
          } else if (err.kind === 'offline') {
            setError(getOfflineErrorPresentation('write', 'You are offline. Checkout preview requires a live connection.'));
          } else {
            setError(getErrorPresentation(err.code, err.message));
          }
        } else {
          setError(getErrorPresentation('INTERNAL'));
        }
      } finally {
        setLoading(false);
      }
    },
    [client, selectedAddressId],
  );

  useEffect(() => {
    fetchAddressesAndPreview();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const handleApproveAndPlace = async () => {
    const attempt = beginApprovalSubmit(approvalState, Date.now());
    setApprovalState(attempt.state);
    if (!attempt.accepted || !attempt.state.preview) {
      return;
    }

    const preview = attempt.state.preview;
    const ackHighValue = attempt.state.highValueRequired ? attempt.state.highValueAcknowledged : false;

    try {
      const approveData = await client.request<{ approveOrder: ApproveOrderResult }>('ApproveOrder', {
        confirmationId: preview.confirmationId,
        acknowledgeHighValue: ackHighValue,
      });
      const approveResult = approveData.approveOrder;
      if (approveResult.__typename === 'DomainError') {
        setApprovalState(failApprovalSubmit(attempt.state, approveResult.code, approveResult.message));
        return;
      }

      const placeData = await client.request<{ placeOrder: PlaceOrderResult }>('PlaceOrder', {
        confirmationId: approveResult.confirmationId,
        acknowledgeHighValue: ackHighValue,
      });
      const placeResult = placeData.placeOrder;
      if (placeResult.__typename === 'PolicyViolation') {
        setApprovalState(failApprovalSubmit(attempt.state, placeResult.code, placeResult.message));
        return;
      }

      const completed = completeWithOrder(attempt.state, placeResult);
      setApprovalState(completed);
      if (completed.phase === 'ordered' && completed.order) {
        setSheetVisible(false);
        await refreshCart();
        router.replace({ pathname: '/orders/[id]', params: { id: completed.order.id } });
      }
    } catch (err) {
      if (err instanceof GraphQLClientError) {
        const message =
          err.kind === 'unconfigured'
            ? getApiNotConfiguredPresentation().message
            : err.kind === 'offline'
              ? 'You are offline. Placing an order requires a live connection.'
              : err.message;
        setApprovalState(failApprovalSubmit(attempt.state, err.code, message));
      } else {
        setApprovalState(failApprovalSubmit(attempt.state, 'INTERNAL', 'Could not place order. Please try again.'));
      }
    }
  };

  if (loading && !approvalState.preview) {
    return (
      <View style={styles.center}>
        <ActivityIndicator size="large" color={colors.primaryText} />
        <Text style={styles.loadingText}>Adding up your bill…</Text>
      </View>
    );
  }

  const preview = approvalState.preview;

  return (
    <ScrollView style={styles.container} contentContainerStyle={styles.content}>
      {error ? (
        <ErrorBanner
          error={error}
          onAction={error.recoveryRoute ? () => router.push(error.recoveryRoute!) : () => fetchAddressesAndPreview()}
          onDismiss={() => setError(null)}
        />
      ) : null}

      <View style={styles.card}>
        <View style={styles.sectionHeader}>
          <View style={styles.stepNum}>
            <Text style={styles.stepNumText}>1</Text>
          </View>
          <Text style={styles.cardTitle}>Delivery Address</Text>
        </View>
        {addresses.length === 0 ? (
          <AppButton
            label="Add a delivery address in Profile"
            variant="secondary"
            icon="location-outline"
            onPress={() => router.push('/profile')}
            fullWidth
          />
        ) : (
          addresses.map((addr) => {
            const selected = selectedAddressId === addr.id;
            return (
              <Pressable
                key={addr.id}
                style={({ pressed }) => [
                  styles.addrOption,
                  selected && styles.addrSelected,
                  pressed && styles.pressed,
                ]}
                onPress={() => fetchAddressesAndPreview(addr.id)}
                accessibilityRole="radio"
                accessibilityState={{ checked: selected }}
              >
                <AppIcon
                  name={selected ? 'radio-button-on' : 'ellipse-outline'}
                  size={20}
                  color={selected ? colors.primaryText : colors.textMuted}
                />
                <View style={styles.flex}>
                  <Text style={styles.addrLabel}>
                    {addr.label}
                    {addr.isDefault ? ' • Default' : ''}
                  </Text>
                  <Text style={styles.meta}>
                    {addr.line1}, {addr.city}
                  </Text>
                </View>
              </Pressable>
            );
          })
        )}
      </View>

      {preview ? (
        <>
          <View style={styles.card}>
            <View style={styles.sectionHeader}>
              <View style={styles.stepNum}>
                <Text style={styles.stepNumText}>2</Text>
              </View>
              <Text style={styles.cardTitle}>Order Preview</Text>
            </View>
            <Text style={styles.restaurant}>{preview.restaurantName}</Text>
            <View style={styles.etaRow}>
              <AppIcon name="time-outline" size={14} color={colors.primaryText} />
              <Text style={styles.meta}>
                ETA {preview.etaMinutes} min ({formatEtaBasis(preview.etaBasis)}) • Cart rev #{preview.cartRevision}
              </Text>
            </View>
            <View style={styles.divider} />
            {preview.items.map((item) => (
              <View key={item.dishId} style={styles.row}>
                <Text style={styles.itemText}>
                  {item.quantity} × {item.name}
                </Text>
                <Text style={styles.amount}>{formatPaise(item.lineTotalPaise)}</Text>
              </View>
            ))}
            <View style={styles.divider} />
            <View style={styles.row}>
              <Text style={styles.muted}>Subtotal</Text>
              <Text style={styles.amount}>{formatPaise(preview.pricing.itemsSubtotalPaise)}</Text>
            </View>
            <View style={styles.row}>
              <Text style={styles.muted}>Packaging & Delivery</Text>
              <Text style={styles.amount}>
                {formatPaise(preview.pricing.packagingFeePaise + preview.pricing.deliveryFeePaise)}
              </Text>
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

          <View style={styles.approvalCallout}>
            <View style={styles.calloutHeader}>
              <View style={styles.calloutIconWrap}>
                <AppIcon name="shield-checkmark-outline" size={20} color={colors.primaryText} />
              </View>
              <View style={styles.flex}>
                <Text style={styles.calloutTitle}>Explicit approval required</Text>
                <Text style={styles.calloutBody}>
                  No order is placed until you confirm inside the approval sheet below.
                </Text>
              </View>
            </View>

            {approvalState.highValueRequired ? (
              <View style={styles.highValueNote}>
                <AppIcon name="warning-outline" size={16} color={colors.warningText} />
                <Text style={styles.highValueText}>
                  Order is strictly above ₹2,000. A second explicit confirmation step is required in the approval sheet.
                </Text>
              </View>
            ) : null}

            <AppButton
              label={`Review & Approve ${formatPaise(preview.pricing.payableTotalPaise)}`}
              icon="shield-checkmark-outline"
              size="lg"
              onPress={() => setSheetVisible(true)}
              fullWidth
            />
          </View>
        </>
      ) : null}

      <ApprovalSheet
        visible={sheetVisible}
        state={approvalState}
        onStateChange={setApprovalState}
        onApproveAndPlace={handleApproveAndPlace}
        onRefreshPreview={() => fetchAddressesAndPreview(selectedAddressId)}
        onClose={() => setSheetVisible(false)}
      />
    </ScrollView>
  );
}

function createStyles(colors: ThemeColors) {
  return StyleSheet.create({
    container: { flex: 1, backgroundColor: colors.bg },
    content: { padding: SPACE.lg, gap: SPACE.md, paddingBottom: SPACE.xxl },
    flex: { flex: 1 },
    center: { flex: 1, justifyContent: 'center', alignItems: 'center', backgroundColor: colors.bg, gap: SPACE.sm },
    loadingText: { ...TYPOGRAPHY.body, color: colors.textMuted },
    card: {
      backgroundColor: colors.surface,
      borderRadius: RADII.lg,
      borderWidth: 1,
      borderColor: colors.border,
      padding: SPACE.lg,
      gap: SPACE.sm,
      ...SHADOWS.card,
    },
    sectionHeader: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: SPACE.sm,
      marginBottom: 2,
    },
    stepNum: {
      width: 24,
      height: 24,
      borderRadius: 12,
      backgroundColor: colors.primarySoft,
      borderWidth: 1,
      borderColor: colors.primaryBorder,
      alignItems: 'center',
      justifyContent: 'center',
    },
    stepNumText: { fontSize: 12, fontWeight: '800', color: colors.primaryText },
    cardTitle: { ...TYPOGRAPHY.subheading, color: colors.text },
    restaurant: { fontSize: 15.5, fontWeight: '700', color: colors.text },
    etaRow: { flexDirection: 'row', alignItems: 'center', gap: 5 },
    meta: { fontSize: 12, color: colors.textMuted, flexShrink: 1 },
    muted: { fontSize: 13, color: colors.textMuted },
    addrOption: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: SPACE.md - 2,
      borderWidth: 1,
      borderColor: colors.border,
      backgroundColor: colors.surfaceMuted,
      borderRadius: RADII.md,
      padding: SPACE.md,
    },
    addrSelected: { borderColor: colors.primary, backgroundColor: colors.primarySoft },
    addrLabel: { fontSize: 14, fontWeight: '700', color: colors.text },
    divider: { height: 1, backgroundColor: colors.border, marginVertical: 4 },
    row: { flexDirection: 'row', justifyContent: 'space-between', alignItems: 'center' },
    itemText: { fontSize: 14, color: colors.text, flex: 1, paddingRight: 8 },
    amount: { fontSize: 14, color: colors.text, fontVariant: ['tabular-nums'] },
    totalLabel: { fontSize: 15, fontWeight: '700', color: colors.text },
    totalValue: { fontSize: 17, fontWeight: '800', color: colors.primaryText, fontVariant: ['tabular-nums'] },
    approvalCallout: {
      backgroundColor: colors.primarySoft,
      borderWidth: 1,
      borderColor: colors.primaryBorder,
      borderRadius: RADII.lg,
      padding: SPACE.lg,
      gap: SPACE.md,
    },
    calloutHeader: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: SPACE.md,
    },
    calloutIconWrap: {
      width: 40,
      height: 40,
      borderRadius: 20,
      backgroundColor: colors.surface,
      borderWidth: 1,
      borderColor: colors.primaryBorder,
      alignItems: 'center',
      justifyContent: 'center',
    },
    calloutTitle: { ...TYPOGRAPHY.bodyStrong, color: colors.primaryText },
    calloutBody: { fontSize: 12.5, color: colors.text, lineHeight: 17, marginTop: 1 },
    highValueNote: {
      flexDirection: 'row',
      alignItems: 'flex-start',
      gap: SPACE.sm,
      backgroundColor: colors.warningSoft,
      borderWidth: 1,
      borderColor: colors.warningBorder,
      padding: SPACE.md - 2,
      borderRadius: RADII.sm,
    },
    highValueText: {
      flex: 1,
      fontSize: 12,
      color: colors.warningText,
      fontWeight: '600',
      lineHeight: 17,
    },
    pressed: { opacity: 0.85 },
  });
}

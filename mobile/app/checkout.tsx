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
import { RADIUS, SPACING, useThemeColors, type ThemeColors } from '../src/theme/colors.ts';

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
        <Text style={styles.cardTitle}>Delivery Address</Text>
        {addresses.length === 0 ? (
          <Pressable
            style={({ pressed }) => [styles.emptyAddrBtn, pressed && styles.pressed]}
            onPress={() => router.push('/profile')}
          >
            <Text style={styles.linkText}>Add a delivery address in Profile</Text>
          </Pressable>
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
              >
                <Text style={styles.addrLabel}>{addr.label}</Text>
                <Text style={styles.meta}>
                  {addr.line1}, {addr.city}
                </Text>
              </Pressable>
            );
          })
        )}
      </View>

      {preview ? (
        <View style={styles.card}>
          <Text style={styles.cardTitle}>Order Preview</Text>
          <Text style={styles.restaurant}>{preview.restaurantName}</Text>
          <Text style={styles.meta}>
            ETA {preview.etaMinutes} min ({formatEtaBasis(preview.etaBasis)})  •  Cart rev #{preview.cartRevision}
          </Text>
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
            <Text style={styles.totalLabel}>Payable total</Text>
            <Text style={styles.totalValue}>{formatPaise(preview.pricing.payableTotalPaise)}</Text>
          </View>
          {approvalState.highValueRequired ? (
            <Text style={styles.highValueNote}>
              Order is strictly above ₹2,000. A second explicit confirmation step is required in the approval sheet.
            </Text>
          ) : null}

          <Pressable
            style={({ pressed }) => [styles.primaryBtn, pressed && styles.pressed]}
            onPress={() => setSheetVisible(true)}
          >
            <Text style={styles.primaryBtnText}>Review & Approve Order</Text>
          </Pressable>
        </View>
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
    content: { padding: SPACING.lg, gap: SPACING.md, paddingBottom: SPACING.xxl },
    center: { flex: 1, justifyContent: 'center', alignItems: 'center', backgroundColor: colors.bg, gap: SPACING.sm },
    loadingText: { fontSize: 14, color: colors.textMuted },
    card: {
      backgroundColor: colors.surface,
      borderRadius: RADIUS.lg,
      borderWidth: 1,
      borderColor: colors.border,
      padding: SPACING.lg,
      gap: SPACING.sm,
    },
    cardTitle: { fontSize: 16, fontWeight: '700', color: colors.text },
    restaurant: { fontSize: 15, fontWeight: '700', color: colors.text },
    meta: { fontSize: 12, color: colors.textMuted },
    emptyAddrBtn: {
      backgroundColor: colors.primarySoft,
      borderWidth: 1,
      borderColor: colors.primaryBorder,
      borderRadius: RADIUS.sm,
      padding: 12,
      alignItems: 'center',
    },
    linkText: { fontSize: 13, fontWeight: '700', color: colors.primaryText },
    addrOption: {
      borderWidth: 1,
      borderColor: colors.border,
      backgroundColor: colors.surfaceMuted,
      borderRadius: RADIUS.sm,
      padding: 11,
      gap: 2,
    },
    addrSelected: { borderColor: colors.primary, backgroundColor: colors.primarySoft },
    addrLabel: { fontSize: 14, fontWeight: '700', color: colors.text },
    divider: { height: 1, backgroundColor: colors.border, marginVertical: 4 },
    row: { flexDirection: 'row', justifyContent: 'space-between', alignItems: 'center' },
    itemText: { fontSize: 14, color: colors.text, flex: 1, paddingRight: 8 },
    amount: { fontSize: 14, color: colors.text, fontVariant: ['tabular-nums'] },
    totalLabel: { fontSize: 15, fontWeight: '700', color: colors.text },
    totalValue: { fontSize: 16, fontWeight: '800', color: colors.primaryText, fontVariant: ['tabular-nums'] },
    highValueNote: {
      fontSize: 12,
      color: colors.warningText,
      backgroundColor: colors.warningSoft,
      borderWidth: 1,
      borderColor: colors.warningBorder,
      padding: 9,
      borderRadius: RADIUS.sm,
      fontWeight: '600',
    },
    primaryBtn: {
      backgroundColor: colors.primary,
      borderRadius: RADIUS.md,
      paddingVertical: 14,
      alignItems: 'center',
      marginTop: 6,
    },
    primaryBtnText: { color: colors.textInverse, fontWeight: '700', fontSize: 15 },
    pressed: { opacity: 0.85 },
  });
}

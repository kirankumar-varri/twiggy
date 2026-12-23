import React, { useCallback, useEffect, useMemo, useState } from 'react';
import {
  ActivityIndicator,
  RefreshControl,
  ScrollView,
  StyleSheet,
  Text,
  View,
} from 'react-native';
import { useLocalSearchParams } from 'expo-router';
import { useApp } from '../../src/context/AppContext.tsx';
import { AppButton } from '../../src/components/AppButton.tsx';
import { AppIcon } from '../../src/components/AppIcon.tsx';
import { ErrorBanner } from '../../src/components/ErrorBanner.tsx';
import { formatEtaBasis, formatOrderStatus, formatPaise } from '../../src/domain/format.ts';
import {
  getApiNotConfiguredPresentation,
  getErrorPresentation,
  getOfflineErrorPresentation,
  type ErrorPresentation,
} from '../../src/errors/errorMap.ts';
import type { CancelOrderResult, Order, OrderStatus } from '../../src/graphql/types.ts';
import { GraphQLClientError } from '../../src/api/graphqlClient.ts';
import { useThemeColors, type ThemeColors } from '../../src/theme/colors.ts';
import { RADII, SHADOWS, SPACE, TYPOGRAPHY } from '../../src/theme/tokens.ts';

const TIMELINE_STEPS: OrderStatus[] = ['PLACED', 'ACCEPTED', 'PREPARING', 'OUT_FOR_DELIVERY', 'DELIVERED'];

export default function OrderDetailScreen() {
  const { id } = useLocalSearchParams<{ id: string }>();
  const { client, cache } = useApp();
  const colors = useThemeColors();
  const styles = useMemo(() => createStyles(colors), [colors]);
  const [order, setOrder] = useState<Order | null>(null);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [cancelling, setCancelling] = useState(false);
  const [error, setError] = useState<ErrorPresentation | null>(null);

  const loadOrder = useCallback(
    async (isRefresh = false) => {
      if (!id) return;
      if (isRefresh) setRefreshing(true);
      else setLoading(true);
      setError(null);
      const cachedOrders = await cache.getLastOrders().catch(() => null);
      const cachedOrder = cachedOrders?.find((o) => o.id === id) ?? null;
      if (cachedOrder && !isRefresh) {
        setOrder(cachedOrder);
      }
      try {
        const data = await client.request<{ order: Order | null }>('Order', { id });
        setOrder(data.order);
        if (data.order) {
          const merged = [data.order, ...(cachedOrders ?? []).filter((o) => o.id !== data.order!.id)].slice(0, 20);
          await cache.saveLastOrders(merged).catch(() => undefined);
        }
      } catch (err) {
        if (err instanceof GraphQLClientError) {
          if (err.kind === 'unconfigured') {
            setError(getApiNotConfiguredPresentation());
          } else if (err.kind === 'offline') {
            const detail = cachedOrder
              ? 'Offline. Showing last cached order status; cancelling requires a live connection.'
              : 'Offline. Connect to the internet to load order status.';
            setError(getOfflineErrorPresentation('read', detail));
          } else {
            setError(getErrorPresentation(err.code, err.message));
          }
        } else {
          setError(getErrorPresentation('INTERNAL'));
        }
      } finally {
        setLoading(false);
        setRefreshing(false);
      }
    },
    [client, cache, id],
  );

  useEffect(() => {
    loadOrder();
  }, [loadOrder]);

  const handleCancel = async () => {
    if (!order || !order.cancellable) return;
    setCancelling(true);
    setError(null);
    try {
      const data = await client.request<{ cancelOrder: CancelOrderResult }>('CancelOrder', {
        orderId: order.id,
      });
      const result = data.cancelOrder;
      if (result.__typename === 'DomainError') {
        setError(getErrorPresentation(result.code, result.message));
      } else {
        setOrder(result);
      }
    } catch (err) {
      if (err instanceof GraphQLClientError) {
        if (err.kind === 'unconfigured') {
          setError(getApiNotConfiguredPresentation());
        } else if (err.kind === 'offline') {
          setError(getOfflineErrorPresentation('write', 'You are offline. Cancelling an order requires a live connection.'));
        } else {
          setError(getErrorPresentation(err.code, err.message));
        }
      } else {
        setError(getErrorPresentation('INTERNAL'));
      }
    } finally {
      setCancelling(false);
    }
  };

  if (loading && !order) {
    return (
      <View style={styles.center}>
        <ActivityIndicator size="large" color={colors.primaryText} />
        <Text style={styles.loadingText}>Following your order…</Text>
      </View>
    );
  }

  if (!order) {
    return (
      <View style={styles.center}>
        <AppIcon name="receipt-outline" size={34} color={colors.textMuted} />
        <Text style={styles.meta}>Order not found.</Text>
        <AppButton label="Retry" variant="secondary" size="sm" icon="refresh-outline" onPress={() => loadOrder()} />
      </View>
    );
  }

  const currentIdx = TIMELINE_STEPS.indexOf(order.status);
  const isCancelled = order.status === 'CANCELLED';
  const isDelivered = order.status === 'DELIVERED';

  return (
    <ScrollView
      style={styles.container}
      contentContainerStyle={styles.content}
      refreshControl={
        <RefreshControl
          refreshing={refreshing}
          onRefresh={() => loadOrder(true)}
          tintColor={colors.primaryText}
          colors={[colors.primary]}
        />
      }
    >
      {error ? <ErrorBanner error={error} onDismiss={() => setError(null)} /> : null}

      <View style={[styles.card, isCancelled && styles.cancelledCard, isDelivered && styles.deliveredCard]}>
        <View style={styles.heroRow}>
          <View
            style={[
              styles.statusIconWrap,
              isCancelled ? styles.statusIconDanger : isDelivered ? styles.statusIconSuccess : styles.statusIconActive,
            ]}
          >
            <AppIcon
              name={isCancelled ? 'close-circle' : isDelivered ? 'checkmark-circle' : 'bicycle-outline'}
              size={24}
              color={isCancelled ? colors.dangerText : isDelivered ? colors.successText : colors.primaryText}
            />
          </View>
          <View style={styles.flex}>
            <Text style={styles.restaurant}>{order.restaurantName}</Text>
            <Text
              style={[
                styles.status,
                isCancelled && { color: colors.dangerText },
                isDelivered && { color: colors.successText },
              ]}
            >
              {formatOrderStatus(order.status)}
            </Text>
          </View>
        </View>
        <View style={styles.etaRow}>
          <AppIcon name="time-outline" size={14} color={colors.textMuted} />
          <Text style={styles.meta}>
            ETA {order.etaMinutes} min ({formatEtaBasis(order.etaBasis)})
          </Text>
        </View>
        {order.replayed ? (
          <View style={styles.replayPill}>
            <AppIcon name="information-circle-outline" size={13} color={colors.infoText} />
            <Text style={styles.replayNotice}>Replayed confirmation (no duplicate order created)</Text>
          </View>
        ) : null}
      </View>

      <View style={styles.card}>
        <Text style={styles.sectionTitle}>Order Timeline</Text>
        {isCancelled ? (
          <View style={styles.cancelledBanner}>
            <AppIcon name="close-circle" size={18} color={colors.dangerText} />
            <Text style={styles.cancelledText}>Order Cancelled</Text>
          </View>
        ) : (
          <View style={styles.timeline}>
            {TIMELINE_STEPS.map((step, idx) => {
              const done = currentIdx >= idx;
              const isCurrent = currentIdx === idx;
              const isLast = idx === TIMELINE_STEPS.length - 1;
              return (
                <View key={step} style={styles.stepBlock}>
                  <View style={styles.stepRail}>
                    <View style={[styles.dot, done && styles.dotDone, isCurrent && styles.dotCurrent]}>
                      {done ? <AppIcon name="checkmark" size={11} color={colors.textInverse} /> : null}
                    </View>
                    {!isLast ? (
                      <View style={[styles.connector, currentIdx > idx && styles.connectorDone]} />
                    ) : null}
                  </View>
                  <Text style={[styles.stepText, done && styles.stepTextDone]}>
                    {formatOrderStatus(step)}
                  </Text>
                </View>
              );
            })}
          </View>
        )}
      </View>

      <View style={styles.card}>
        <Text style={styles.sectionTitle}>Items & Total</Text>
        {order.items.map((item) => (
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
          <Text style={styles.totalValue}>{formatPaise(order.pricing.payableTotalPaise)}</Text>
        </View>
      </View>

      {order.cancellable === true ? (
        <AppButton
          label="Cancel Order"
          variant="danger"
          size="lg"
          icon="close-circle"
          loading={cancelling}
          onPress={handleCancel}
          fullWidth
        />
      ) : null}
    </ScrollView>
  );
}

function createStyles(colors: ThemeColors) {
  return StyleSheet.create({
    container: { flex: 1, backgroundColor: colors.bg },
    content: { padding: SPACE.lg, gap: SPACE.md, paddingBottom: SPACE.xxl },
    flex: { flex: 1 },
    center: {
      flex: 1,
      justifyContent: 'center',
      alignItems: 'center',
      padding: SPACE.xxl,
      backgroundColor: colors.bg,
      gap: SPACE.md,
    },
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
    cancelledCard: { borderColor: colors.dangerBorder, backgroundColor: colors.dangerSoft },
    deliveredCard: { borderColor: colors.successBorder, backgroundColor: colors.successSoft },
    heroRow: { flexDirection: 'row', alignItems: 'center', gap: SPACE.md },
    statusIconWrap: {
      width: 48,
      height: 48,
      borderRadius: 24,
      borderWidth: 1,
      alignItems: 'center',
      justifyContent: 'center',
    },
    statusIconActive: { backgroundColor: colors.primarySoft, borderColor: colors.primaryBorder },
    statusIconSuccess: { backgroundColor: colors.surface, borderColor: colors.successBorder },
    statusIconDanger: { backgroundColor: colors.surface, borderColor: colors.dangerBorder },
    restaurant: { ...TYPOGRAPHY.heading, color: colors.text },
    status: { fontSize: 15, fontWeight: '700', color: colors.primaryText },
    etaRow: { flexDirection: 'row', alignItems: 'center', gap: 5 },
    meta: { fontSize: 13, color: colors.textMuted },
    replayPill: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: 6,
      backgroundColor: colors.infoSoft,
      borderWidth: 1,
      borderColor: colors.infoBorder,
      borderRadius: RADII.sm,
      paddingHorizontal: 10,
      paddingVertical: 6,
    },
    replayNotice: { fontSize: 12, color: colors.infoText, fontWeight: '600', flexShrink: 1 },
    sectionTitle: { fontSize: 15, fontWeight: '700', color: colors.text },
    cancelledBanner: { flexDirection: 'row', alignItems: 'center', gap: SPACE.sm },
    cancelledText: { fontSize: 14, fontWeight: '700', color: colors.dangerText },
    timeline: { marginTop: 4 },
    stepBlock: { flexDirection: 'row', alignItems: 'flex-start', gap: SPACE.md },
    stepRail: { alignItems: 'center', width: 22 },
    dot: {
      width: 20,
      height: 20,
      borderRadius: 10,
      backgroundColor: colors.surfaceMuted,
      borderWidth: 2,
      borderColor: colors.borderStrong,
      alignItems: 'center',
      justifyContent: 'center',
    },
    dotDone: { backgroundColor: colors.success, borderColor: colors.success },
    dotCurrent: { backgroundColor: colors.primary, borderColor: colors.primary },
    connector: { width: 2, height: 22, backgroundColor: colors.borderStrong },
    connectorDone: { backgroundColor: colors.success },
    stepText: { fontSize: 14, color: colors.textMuted, paddingTop: 1, paddingBottom: 14 },
    stepTextDone: { color: colors.text, fontWeight: '700' },
    row: { flexDirection: 'row', justifyContent: 'space-between', alignItems: 'center' },
    itemText: { fontSize: 14, color: colors.text, flex: 1, paddingRight: 8 },
    amount: { fontSize: 14, color: colors.text, fontVariant: ['tabular-nums'] },
    divider: { height: 1, backgroundColor: colors.border, marginVertical: 4 },
    totalLabel: { fontSize: 15, fontWeight: '700', color: colors.text },
    totalValue: { fontSize: 17, fontWeight: '800', color: colors.primaryText, fontVariant: ['tabular-nums'] },
  });
}

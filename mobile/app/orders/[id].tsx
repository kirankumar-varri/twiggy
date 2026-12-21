import React, { useCallback, useEffect, useState } from 'react';
import {
  ActivityIndicator,
  Pressable,
  RefreshControl,
  ScrollView,
  StyleSheet,
  Text,
  View,
} from 'react-native';
import { useLocalSearchParams } from 'expo-router';
import { useApp } from '../../src/context/AppContext.tsx';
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
import { COLORS } from '../../src/theme/colors.ts';

const TIMELINE_STEPS: OrderStatus[] = ['PLACED', 'ACCEPTED', 'PREPARING', 'OUT_FOR_DELIVERY', 'DELIVERED'];

export default function OrderDetailScreen() {
  const { id } = useLocalSearchParams<{ id: string }>();
  const { client, cache } = useApp();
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
        <ActivityIndicator size="large" color={COLORS.primary} />
      </View>
    );
  }

  if (!order) {
    return (
      <View style={styles.center}>
        <Text style={styles.meta}>Order not found.</Text>
      </View>
    );
  }

  const currentIdx = TIMELINE_STEPS.indexOf(order.status);

  return (
    <ScrollView
      style={styles.container}
      contentContainerStyle={styles.content}
      refreshControl={<RefreshControl refreshing={refreshing} onRefresh={() => loadOrder(true)} />}
    >
      {error ? <ErrorBanner error={error} onDismiss={() => setError(null)} /> : null}

      <View style={styles.card}>
        <Text style={styles.restaurant}>{order.restaurantName}</Text>
        <Text style={styles.status}>Status: {formatOrderStatus(order.status)}</Text>
        <Text style={styles.meta}>
          ETA {order.etaMinutes} min ({formatEtaBasis(order.etaBasis)})
        </Text>
        {order.replayed ? <Text style={styles.replayNotice}>Replayed confirmation (no duplicate order created)</Text> : null}
      </View>

      <View style={styles.card}>
        <Text style={styles.sectionTitle}>Order Timeline</Text>
        {order.status === 'CANCELLED' ? (
          <Text style={styles.cancelledText}>Order Cancelled</Text>
        ) : (
          TIMELINE_STEPS.map((step, idx) => {
            const done = currentIdx >= idx;
            return (
              <View key={step} style={styles.stepRow}>
                <View style={[styles.dot, done && styles.dotDone]} />
                <Text style={[styles.stepText, done && styles.stepTextDone]}>{formatOrderStatus(step)}</Text>
              </View>
            );
          })
        )}
      </View>

      <View style={styles.card}>
        <Text style={styles.sectionTitle}>Items & Total</Text>
        {order.items.map((item) => (
          <View key={item.dishId} style={styles.row}>
            <Text style={styles.itemText}>
              {item.quantity} x {item.name}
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
        <Pressable
          style={[styles.cancelBtn, cancelling && styles.disabled]}
          disabled={cancelling}
          onPress={handleCancel}
        >
          {cancelling ? <ActivityIndicator color="#FFFFFF" /> : <Text style={styles.cancelBtnText}>Cancel Order</Text>}
        </Pressable>
      ) : null}
    </ScrollView>
  );
}

const styles = StyleSheet.create({
  container: { flex: 1, backgroundColor: COLORS.bg },
  content: { padding: 14, gap: 12 },
  center: { flex: 1, justifyContent: 'center', alignItems: 'center', padding: 24 },
  card: {
    backgroundColor: COLORS.surface,
    borderRadius: 12,
    borderWidth: 1,
    borderColor: COLORS.border,
    padding: 14,
    gap: 8,
  },
  restaurant: { fontSize: 18, fontWeight: '800', color: COLORS.text },
  status: { fontSize: 15, fontWeight: '700', color: COLORS.primary },
  meta: { fontSize: 13, color: COLORS.textMuted },
  replayNotice: { fontSize: 12, color: COLORS.info, fontWeight: '600' },
  sectionTitle: { fontSize: 15, fontWeight: '700', color: COLORS.text },
  cancelledText: { fontSize: 14, fontWeight: '700', color: COLORS.danger },
  stepRow: { flexDirection: 'row', alignItems: 'center', gap: 10 },
  dot: { width: 10, height: 10, borderRadius: 5, backgroundColor: COLORS.border },
  dotDone: { backgroundColor: COLORS.success },
  stepText: { fontSize: 14, color: COLORS.textMuted },
  stepTextDone: { color: COLORS.text, fontWeight: '700' },
  row: { flexDirection: 'row', justifyContent: 'space-between', alignItems: 'center' },
  itemText: { fontSize: 14, color: COLORS.text, flex: 1, paddingRight: 8 },
  amount: { fontSize: 14, color: COLORS.text },
  divider: { height: 1, backgroundColor: COLORS.border, marginVertical: 4 },
  totalLabel: { fontSize: 15, fontWeight: '700', color: COLORS.text },
  totalValue: { fontSize: 16, fontWeight: '800', color: COLORS.primary },
  cancelBtn: { backgroundColor: COLORS.danger, borderRadius: 10, paddingVertical: 14, alignItems: 'center' },
  cancelBtnText: { color: '#FFFFFF', fontWeight: '700', fontSize: 15 },
  disabled: { opacity: 0.6 },
});

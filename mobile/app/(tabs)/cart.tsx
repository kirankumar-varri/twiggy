import React, { useCallback, useState } from 'react';
import {
  ActivityIndicator,
  Pressable,
  RefreshControl,
  ScrollView,
  StyleSheet,
  Text,
  View,
} from 'react-native';
import { useFocusEffect, useRouter } from 'expo-router';
import { useApp } from '../../src/context/AppContext.tsx';
import { ErrorBanner } from '../../src/components/ErrorBanner.tsx';
import { formatPaise } from '../../src/domain/format.ts';
import {
  getApiNotConfiguredPresentation,
  getErrorPresentation,
  getOfflineErrorPresentation,
  type ErrorPresentation,
} from '../../src/errors/errorMap.ts';
import type { Cart, UpdateCartItemResult } from '../../src/graphql/types.ts';
import { GraphQLClientError } from '../../src/api/graphqlClient.ts';
import { COLORS } from '../../src/theme/colors.ts';

export default function CartScreen() {
  const { client, cart, refreshCart, setCartState } = useApp();
  const router = useRouter();
  const [busyDishId, setBusyDishId] = useState<string | null>(null);
  const [refreshing, setRefreshing] = useState(false);
  const [error, setError] = useState<ErrorPresentation | null>(null);

  const handleRefresh = useCallback(async () => {
    setRefreshing(true);
    await refreshCart();
    setRefreshing(false);
  }, [refreshCart]);

  useFocusEffect(
    useCallback(() => {
      refreshCart();
    }, [refreshCart]),
  );

  const updateQty = async (dishId: string, nextQty: number) => {
    setBusyDishId(dishId);
    setError(null);
    try {
      const data = await client.request<{ updateCartItem: UpdateCartItemResult }>('UpdateCartItem', {
        dishId,
        quantity: nextQty,
      });
      const result = data.updateCartItem;
      if (result.__typename === 'PolicyViolation') {
        setError(getErrorPresentation(result.code, result.message));
      } else {
        setCartState(result);
      }
    } catch (err) {
      if (err instanceof GraphQLClientError) {
        if (err.kind === 'unconfigured') {
          setError(getApiNotConfiguredPresentation());
        } else if (err.kind === 'offline') {
          setError(getOfflineErrorPresentation('write', 'You are offline. Updating your cart requires a live connection.'));
        } else {
          setError(getErrorPresentation(err.code, err.message));
        }
      } else {
        setError(getErrorPresentation('INTERNAL'));
      }
    } finally {
      setBusyDishId(null);
    }
  };

  const clearCart = async () => {
    setError(null);
    try {
      const data = await client.request<{ clearCart: Cart }>('ClearCart');
      setCartState(data.clearCart);
    } catch (err) {
      if (err instanceof GraphQLClientError) {
        if (err.kind === 'unconfigured') {
          setError(getApiNotConfiguredPresentation());
        } else if (err.kind === 'offline') {
          setError(getOfflineErrorPresentation('write', 'You are offline. Clearing your cart requires a live connection.'));
        } else {
          setError(getErrorPresentation(err.code, err.message));
        }
      } else {
        setError(getErrorPresentation('INTERNAL'));
      }
    }
  };

  const hasItems = Boolean(cart && cart.items.length > 0);
  const hasUnsafe = Boolean(cart?.items.some((item) => !item.safe));
  const blocked = !hasItems || !cart?.restaurantOpen || hasUnsafe;

  return (
    <ScrollView
      style={styles.container}
      contentContainerStyle={styles.content}
      refreshControl={<RefreshControl refreshing={refreshing} onRefresh={handleRefresh} />}
    >
      {error ? (
        <ErrorBanner
          error={error}
          onAction={error.recoveryRoute ? () => router.push(error.recoveryRoute!) : undefined}
          onDismiss={() => setError(null)}
        />
      ) : null}

      {!hasItems ? (
        <View style={styles.emptyBox}>
          <Text style={styles.emptyTitle}>Your cart is empty</Text>
          <Text style={styles.emptySubtitle}>Browse restaurants directly or ask Genie to suggest safe meals.</Text>
          <Pressable style={styles.primaryBtn} onPress={() => router.push('/(tabs)')}>
            <Text style={styles.primaryBtnText}>Browse restaurants</Text>
          </Pressable>
        </View>
      ) : (
        <>
          <View style={styles.card}>
            <View style={styles.headerRow}>
              <Text style={styles.restaurant}>{cart!.restaurantName ?? 'Selected Restaurant'}</Text>
              <Text style={styles.rev}>Rev #{cart!.revision}</Text>
            </View>
            {!cart!.restaurantOpen ? (
              <Text style={styles.flagDanger}>This restaurant is closed. Orders cannot be placed.</Text>
            ) : null}
            {hasUnsafe ? (
              <Text style={styles.flagDanger}>One or more items conflict with your saved safety rules.</Text>
            ) : null}
          </View>

          <View style={styles.card}>
            {cart!.items.map((item) => (
              <View key={item.dishId} style={styles.itemRow}>
                <View style={styles.itemInfo}>
                  <Text style={styles.itemName}>{item.name}</Text>
                  <Text style={styles.itemMeta}>{formatPaise(item.unitPricePaise)} each</Text>
                  {!item.safe ? (
                    <Text style={styles.flagDanger}>Unsafe: {item.unsafeReasons.join('; ')}</Text>
                  ) : null}
                </View>

                <View style={styles.qtyControls}>
                  <Pressable
                    style={styles.qtyBtn}
                    disabled={busyDishId === item.dishId}
                    onPress={() => updateQty(item.dishId, item.quantity - 1)}
                  >
                    <Text style={styles.qtyBtnText}>-</Text>
                  </Pressable>
                  {busyDishId === item.dishId ? (
                    <ActivityIndicator size="small" color={COLORS.primary} />
                  ) : (
                    <Text style={styles.qtyValue}>{item.quantity}</Text>
                  )}
                  <Pressable
                    style={styles.qtyBtn}
                    disabled={busyDishId === item.dishId}
                    onPress={() => updateQty(item.dishId, item.quantity + 1)}
                  >
                    <Text style={styles.qtyBtnText}>+</Text>
                  </Pressable>
                </View>

                <Text style={styles.lineTotal}>{formatPaise(item.lineTotalPaise)}</Text>
              </View>
            ))}
          </View>

          <View style={styles.card}>
            <Text style={styles.sectionTitle}>Server-computed price breakdown</Text>
            <View style={styles.row}>
              <Text style={styles.muted}>Items subtotal</Text>
              <Text style={styles.amount}>{formatPaise(cart!.pricing.itemsSubtotalPaise)}</Text>
            </View>
            <View style={styles.row}>
              <Text style={styles.muted}>Packaging fee</Text>
              <Text style={styles.amount}>{formatPaise(cart!.pricing.packagingFeePaise)}</Text>
            </View>
            <View style={styles.row}>
              <Text style={styles.muted}>Delivery fee</Text>
              <Text style={styles.amount}>{formatPaise(cart!.pricing.deliveryFeePaise)}</Text>
            </View>
            <View style={styles.row}>
              <Text style={styles.muted}>GST (5%)</Text>
              <Text style={styles.amount}>{formatPaise(cart!.pricing.taxPaise)}</Text>
            </View>
            <View style={styles.divider} />
            <View style={styles.row}>
              <Text style={styles.totalLabel}>Payable total</Text>
              <Text style={styles.totalValue}>{formatPaise(cart!.pricing.payableTotalPaise)}</Text>
            </View>
          </View>

          <Pressable
            style={[styles.primaryBtn, blocked && styles.disabled]}
            disabled={blocked}
            onPress={() => router.push('/checkout')}
          >
            <Text style={styles.primaryBtnText}>Proceed to Checkout</Text>
          </Pressable>

          <Pressable style={styles.clearBtn} onPress={clearCart}>
            <Text style={styles.clearBtnText}>Clear cart</Text>
          </Pressable>
        </>
      )}
    </ScrollView>
  );
}

const styles = StyleSheet.create({
  container: { flex: 1, backgroundColor: COLORS.bg },
  content: { padding: 14, gap: 12 },
  card: {
    backgroundColor: COLORS.surface,
    borderRadius: 12,
    padding: 14,
    borderWidth: 1,
    borderColor: COLORS.border,
    gap: 8,
  },
  headerRow: { flexDirection: 'row', justifyContent: 'space-between', alignItems: 'center' },
  restaurant: { fontSize: 16, fontWeight: '700', color: COLORS.text },
  rev: {
    fontSize: 12,
    fontWeight: '700',
    color: COLORS.info,
    backgroundColor: COLORS.infoSoft,
    paddingHorizontal: 8,
    paddingVertical: 3,
    borderRadius: 999,
  },
  flagDanger: { fontSize: 12, color: COLORS.danger, fontWeight: '600' },
  itemRow: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
    paddingVertical: 6,
    borderBottomWidth: 1,
    borderBottomColor: COLORS.border,
  },
  itemInfo: { flex: 1, gap: 2 },
  itemName: { fontSize: 14, fontWeight: '600', color: COLORS.text },
  itemMeta: { fontSize: 12, color: COLORS.textMuted },
  qtyControls: { flexDirection: 'row', alignItems: 'center', gap: 8 },
  qtyBtn: {
    width: 28,
    height: 28,
    borderRadius: 6,
    borderWidth: 1,
    borderColor: COLORS.border,
    alignItems: 'center',
    justifyContent: 'center',
    backgroundColor: COLORS.surfaceMuted,
  },
  qtyBtnText: { fontSize: 16, fontWeight: '700', color: COLORS.text },
  qtyValue: { fontSize: 14, fontWeight: '700', color: COLORS.text, minWidth: 18, textAlign: 'center' },
  lineTotal: { fontSize: 14, fontWeight: '600', color: COLORS.text, minWidth: 68, textAlign: 'right' },
  sectionTitle: { fontSize: 14, fontWeight: '700', color: COLORS.text },
  row: { flexDirection: 'row', justifyContent: 'space-between', alignItems: 'center' },
  muted: { fontSize: 13, color: COLORS.textMuted },
  amount: { fontSize: 14, color: COLORS.text },
  divider: { height: 1, backgroundColor: COLORS.border, marginVertical: 4 },
  totalLabel: { fontSize: 15, fontWeight: '700', color: COLORS.text },
  totalValue: { fontSize: 16, fontWeight: '800', color: COLORS.primary },
  emptyBox: {
    backgroundColor: COLORS.surface,
    borderRadius: 14,
    borderWidth: 1,
    borderColor: COLORS.border,
    padding: 24,
    alignItems: 'center',
    gap: 10,
  },
  emptyTitle: { fontSize: 18, fontWeight: '700', color: COLORS.text },
  emptySubtitle: { fontSize: 13, color: COLORS.textMuted, textAlign: 'center' },
  primaryBtn: {
    backgroundColor: COLORS.primary,
    borderRadius: 10,
    paddingVertical: 14,
    paddingHorizontal: 18,
    alignItems: 'center',
  },
  primaryBtnText: { color: '#FFFFFF', fontWeight: '700', fontSize: 15 },
  clearBtn: {
    backgroundColor: COLORS.surfaceMuted,
    borderRadius: 10,
    paddingVertical: 11,
    alignItems: 'center',
  },
  clearBtnText: { color: COLORS.danger, fontWeight: '600', fontSize: 14 },
  disabled: { opacity: 0.45 },
});

import React, { useCallback, useMemo, useState } from 'react';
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
import { Ionicons } from '@expo/vector-icons';
import { useApp } from '../../src/context/AppContext.tsx';
import { AllergenPromptCard } from '../../src/components/AllergenPromptCard.tsx';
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
import { RADIUS, SPACING, useThemeColors, type ThemeColors } from '../../src/theme/colors.ts';

export default function CartScreen() {
  const { client, cart, user, refreshCart, setCartState } = useApp();
  const colors = useThemeColors();
  const styles = useMemo(() => createStyles(colors), [colors]);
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

  const needsAllergenProfile = user?.allergenProfileCompleted === false;
  const hasItems = Boolean(cart && cart.items.length > 0);
  const hasUnsafe = Boolean(cart?.items.some((item) => !item.safe));
  const blocked = !hasItems || !cart?.restaurantOpen || hasUnsafe || needsAllergenProfile;

  return (
    <ScrollView
      style={styles.container}
      contentContainerStyle={styles.content}
      refreshControl={
        <RefreshControl
          refreshing={refreshing}
          onRefresh={handleRefresh}
          tintColor={colors.primaryText}
          colors={[colors.primary]}
        />
      }
    >
      {needsAllergenProfile ? (
        <AllergenPromptCard onPress={() => router.push('/profile')} />
      ) : null}

      {error ? (
        <ErrorBanner
          error={error}
          onAction={error.recoveryRoute ? () => router.push(error.recoveryRoute!) : undefined}
          onDismiss={() => setError(null)}
        />
      ) : null}

      {!hasItems ? (
        <View style={styles.emptyBox}>
          <Ionicons name="cart-outline" size={38} color={colors.textMuted} />
          <Text style={styles.emptyTitle}>Your cart is empty</Text>
          <Text style={styles.emptySubtitle}>Browse restaurants directly or ask Genie to suggest dishes.</Text>
          <Pressable
            style={({ pressed }) => [styles.primaryBtn, pressed && styles.pressed]}
            onPress={() => router.push('/(tabs)')}
          >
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
            {cart!.items.map((item, idx) => (
              <View
                key={item.dishId}
                style={[styles.itemRow, idx === cart!.items.length - 1 && styles.itemRowLast]}
              >
                <View style={styles.itemInfo}>
                  <Text style={styles.itemName}>{item.name}</Text>
                  <Text style={styles.itemMeta}>{formatPaise(item.unitPricePaise)} each</Text>
                  {!item.safe ? (
                    <Text style={styles.flagDanger}>Unsafe: {item.unsafeReasons.join('; ')}</Text>
                  ) : null}
                </View>

                <View style={styles.qtyControls}>
                  <Pressable
                    style={({ pressed }) => [styles.qtyBtn, pressed && styles.pressed]}
                    disabled={busyDishId === item.dishId}
                    onPress={() => updateQty(item.dishId, item.quantity - 1)}
                  >
                    <Text style={styles.qtyBtnText}>−</Text>
                  </Pressable>
                  {busyDishId === item.dishId ? (
                    <ActivityIndicator size="small" color={colors.primaryText} />
                  ) : (
                    <Text style={styles.qtyValue}>{item.quantity}</Text>
                  )}
                  <Pressable
                    style={({ pressed }) => [styles.qtyBtn, pressed && styles.pressed]}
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
            style={({ pressed }) => [
              styles.primaryBtn,
              blocked && styles.disabled,
              pressed && !blocked && styles.pressed,
            ]}
            disabled={blocked}
            onPress={() => router.push('/checkout')}
          >
            <Text style={styles.primaryBtnText}>
              {needsAllergenProfile ? 'Set Allergen Profile to Checkout' : 'Proceed to Checkout'}
            </Text>
          </Pressable>

          <Pressable
            style={({ pressed }) => [styles.clearBtn, pressed && styles.pressed]}
            onPress={clearCart}
          >
            <Text style={styles.clearBtnText}>Clear cart</Text>
          </Pressable>
        </>
      )}
    </ScrollView>
  );
}

function createStyles(colors: ThemeColors) {
  return StyleSheet.create({
    container: { flex: 1, backgroundColor: colors.bg },
    content: { padding: SPACING.lg, gap: SPACING.md, paddingBottom: SPACING.xxl },
    card: {
      backgroundColor: colors.surface,
      borderRadius: RADIUS.lg,
      padding: SPACING.lg,
      borderWidth: 1,
      borderColor: colors.border,
      gap: SPACING.sm,
    },
    headerRow: { flexDirection: 'row', justifyContent: 'space-between', alignItems: 'center' },
    restaurant: { fontSize: 16, fontWeight: '700', color: colors.text, flex: 1, paddingRight: 8 },
    rev: {
      fontSize: 12,
      fontWeight: '700',
      color: colors.infoText,
      backgroundColor: colors.infoSoft,
      borderWidth: 1,
      borderColor: colors.infoBorder,
      paddingHorizontal: 8,
      paddingVertical: 3,
      borderRadius: RADIUS.pill,
      overflow: 'hidden',
    },
    flagDanger: { fontSize: 12, color: colors.dangerText, fontWeight: '600' },
    itemRow: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: 10,
      paddingVertical: 8,
      borderBottomWidth: 1,
      borderBottomColor: colors.border,
    },
    itemRowLast: {
      borderBottomWidth: 0,
      paddingBottom: 2,
    },
    itemInfo: { flex: 1, gap: 2 },
    itemName: { fontSize: 14, fontWeight: '600', color: colors.text },
    itemMeta: { fontSize: 12, color: colors.textMuted },
    qtyControls: { flexDirection: 'row', alignItems: 'center', gap: 8 },
    qtyBtn: {
      width: 30,
      height: 30,
      borderRadius: RADIUS.sm,
      borderWidth: 1,
      borderColor: colors.border,
      alignItems: 'center',
      justifyContent: 'center',
      backgroundColor: colors.surfaceMuted,
    },
    qtyBtnText: { fontSize: 16, fontWeight: '700', color: colors.text },
    qtyValue: { fontSize: 14, fontWeight: '700', color: colors.text, minWidth: 18, textAlign: 'center' },
    lineTotal: { fontSize: 14, fontWeight: '600', color: colors.text, minWidth: 68, textAlign: 'right' },
    sectionTitle: { fontSize: 14, fontWeight: '700', color: colors.text },
    row: { flexDirection: 'row', justifyContent: 'space-between', alignItems: 'center' },
    muted: { fontSize: 13, color: colors.textMuted },
    amount: { fontSize: 14, color: colors.text, fontVariant: ['tabular-nums'] },
    divider: { height: 1, backgroundColor: colors.border, marginVertical: 4 },
    totalLabel: { fontSize: 15, fontWeight: '700', color: colors.text },
    totalValue: { fontSize: 16, fontWeight: '800', color: colors.primaryText, fontVariant: ['tabular-nums'] },
    emptyBox: {
      backgroundColor: colors.surface,
      borderRadius: RADIUS.xl,
      borderWidth: 1,
      borderColor: colors.border,
      padding: SPACING.xxl + 4,
      alignItems: 'center',
      gap: 10,
    },
    emptyTitle: { fontSize: 18, fontWeight: '700', color: colors.text },
    emptySubtitle: { fontSize: 13, color: colors.textMuted, textAlign: 'center', lineHeight: 19 },
    primaryBtn: {
      backgroundColor: colors.primary,
      borderRadius: RADIUS.md,
      paddingVertical: 14,
      paddingHorizontal: 18,
      alignItems: 'center',
      marginTop: 4,
    },
    primaryBtnText: { color: colors.textInverse, fontWeight: '700', fontSize: 15 },
    clearBtn: {
      backgroundColor: colors.surfaceMuted,
      borderWidth: 1,
      borderColor: colors.border,
      borderRadius: RADIUS.md,
      paddingVertical: 12,
      alignItems: 'center',
    },
    clearBtnText: { color: colors.dangerText, fontWeight: '600', fontSize: 14 },
    pressed: { opacity: 0.85 },
    disabled: { opacity: 0.45 },
  });
}

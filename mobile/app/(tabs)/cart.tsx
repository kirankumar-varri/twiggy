import React, { memo, useCallback, useMemo, useState } from 'react';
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
import { AllergenPromptCard } from '../../src/components/AllergenPromptCard.tsx';
import { AppButton } from '../../src/components/AppButton.tsx';
import { AppIcon } from '../../src/components/AppIcon.tsx';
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
import { useThemeColors, type ThemeColors } from '../../src/theme/colors.ts';
import { RADII, SHADOWS, SPACE, TYPOGRAPHY, WEB_INTERACTIVE } from '../../src/theme/tokens.ts';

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

  const updateQty = useCallback(async (dishId: string, nextQty: number) => {
    const previousCart = cart;
    setBusyDishId(dishId);
    setError(null);
    // Optimistic quantity feedback so +/- taps feel instant even while Render warms up.
    if (previousCart) {
      const nextItems = previousCart.items
        .map((it) =>
          it.dishId === dishId
            ? { ...it, quantity: nextQty, lineTotalPaise: it.unitPricePaise * nextQty }
            : it,
        )
        .filter((it) => it.quantity > 0);
      setCartState({ ...previousCart, items: nextItems });
    }
    try {
      const data = await client.request<{ updateCartItem: UpdateCartItemResult }>('UpdateCartItem', {
        dishId,
        quantity: nextQty,
      });
      const result = data.updateCartItem;
      if (result.__typename === 'PolicyViolation') {
        if (previousCart) setCartState(previousCart);
        setError(getErrorPresentation(result.code, result.message));
      } else {
        setCartState(result);
      }
    } catch (err) {
      if (previousCart) setCartState(previousCart);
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
  }, [cart, client, setCartState]);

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

  const budgetPaise = user?.budgetPaise ?? null;
  const totalPaise = cart?.pricing.payableTotalPaise ?? 0;
  const budgetRatio = budgetPaise && budgetPaise > 0 ? totalPaise / budgetPaise : 0;
  const budgetPct = Math.min(100, Math.max(0, Math.round(budgetRatio * 100)));
  const isOverBudget = budgetPaise != null && budgetPaise > 0 && totalPaise > budgetPaise;
  const isNearBudget = budgetPaise != null && budgetPaise > 0 && !isOverBudget && budgetRatio >= 0.8;
  const budgetColor = isOverBudget
    ? colors.budgetOver
    : isNearBudget
      ? colors.budgetWarning
      : colors.budgetSafe;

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
          <View style={styles.emptyIconCircle}>
            <AppIcon name="cart-outline" size={32} color={colors.primaryText} />
          </View>
          <Text style={styles.emptyTitle}>Your cart is empty</Text>
          <Text style={styles.emptySubtitle}>Browse restaurants directly or ask Genie to suggest safe dishes.</Text>
          <AppButton
            label="Browse restaurants"
            icon="restaurant-outline"
            size="md"
            onPress={() => router.push('/(tabs)')}
          />
        </View>
      ) : (
        <>
          <View style={styles.card}>
            <View style={styles.headerRow}>
              <Text style={styles.restaurant}>{cart!.restaurantName ?? 'Selected Restaurant'}</Text>
              <Text style={styles.rev}>Rev #{cart!.revision}</Text>
            </View>
            {!cart!.restaurantOpen ? (
              <View style={styles.inlineAlert}>
                <AppIcon name="warning-outline" size={14} color={colors.dangerText} />
                <Text style={styles.flagDanger}>This restaurant is closed. Orders cannot be placed.</Text>
              </View>
            ) : null}
            {hasUnsafe ? (
              <View style={styles.inlineAlert}>
                <AppIcon name="alert-circle-outline" size={14} color={colors.dangerText} />
                <Text style={styles.flagDanger}>One or more items conflict with your saved safety rules.</Text>
              </View>
            ) : null}
          </View>

          {budgetPaise != null && budgetPaise > 0 ? (
            <View style={[styles.card, isOverBudget && styles.overBudgetCard]}>
              <View style={styles.budgetHeader}>
                <View style={styles.budgetLabelRow}>
                  <AppIcon name="wallet-outline" size={16} color={budgetColor} />
                  <Text style={styles.sectionTitle}>Budget check</Text>
                </View>
                <Text style={[styles.budgetStat, { color: budgetColor }]}>
                  {formatPaise(totalPaise)} / {formatPaise(budgetPaise)}
                </Text>
              </View>
              <View style={styles.progressTrack}>
                <View
                  style={[
                    styles.progressFill,
                    { width: `${budgetPct}%`, backgroundColor: budgetColor },
                  ]}
                />
              </View>
              <Text style={[styles.budgetHint, { color: isOverBudget ? colors.dangerText : colors.textMuted }]}>
                {isOverBudget
                  ? `Over budget by ${formatPaise(totalPaise - budgetPaise)}. Remove items or update your budget in Profile.`
                  : isNearBudget
                    ? `${formatPaise(budgetPaise - totalPaise)} left under your max budget.`
                    : `${formatPaise(budgetPaise - totalPaise)} remaining within your budget.`}
              </Text>
            </View>
          ) : null}

          <View style={styles.card}>
            <Text style={styles.sectionTitle}>Items</Text>
            {cart!.items.map((item, idx) => (
              <CartItemRow
                key={item.dishId}
                item={item}
                isLast={idx === cart!.items.length - 1}
                isBusy={busyDishId === item.dishId}
                colors={colors}
                styles={styles}
                onUpdateQty={updateQty}
              />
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

          <View style={styles.ctaStack}>
            <AppButton
              label={needsAllergenProfile ? 'Set Allergen Profile to Checkout' : 'Proceed to Checkout'}
              icon={needsAllergenProfile ? 'shield-checkmark-outline' : 'chevron-forward'}
              iconPosition={needsAllergenProfile ? 'left' : 'right'}
              size="lg"
              disabled={blocked}
              onPress={() => router.push('/checkout')}
              fullWidth
            />
            <AppButton
              label="Clear cart"
              variant="secondary"
              size="md"
              icon="trash-outline"
              onPress={clearCart}
              fullWidth
            />
          </View>
        </>
      )}
    </ScrollView>
  );
}

const CartItemRow = memo(function CartItemRow({
  item,
  isLast,
  isBusy,
  colors,
  styles,
  onUpdateQty,
}: {
  item: Cart['items'][number];
  isLast: boolean;
  isBusy: boolean;
  colors: ThemeColors;
  styles: ReturnType<typeof createStyles>;
  onUpdateQty: (dishId: string, nextQty: number) => void;
}) {
  return (
    <View style={[styles.itemRow, isLast && styles.itemRowLast]}>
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
          disabled={isBusy}
          onPress={() => onUpdateQty(item.dishId, item.quantity - 1)}
          accessibilityLabel={`Decrease quantity of ${item.name}`}
          accessibilityRole="button"
        >
          <AppIcon name="remove" size={14} color={colors.text} />
        </Pressable>
        {isBusy ? (
          <ActivityIndicator size="small" color={colors.primaryText} style={styles.qtyValue} />
        ) : (
          <Text style={styles.qtyValue}>{item.quantity}</Text>
        )}
        <Pressable
          style={({ pressed }) => [styles.qtyBtn, pressed && styles.pressed]}
          disabled={isBusy}
          onPress={() => onUpdateQty(item.dishId, item.quantity + 1)}
          accessibilityLabel={`Increase quantity of ${item.name}`}
          accessibilityRole="button"
        >
          <AppIcon name="add" size={14} color={colors.text} />
        </Pressable>
      </View>

      <Text style={styles.lineTotal}>{formatPaise(item.lineTotalPaise)}</Text>
    </View>
  );
});

function createStyles(colors: ThemeColors) {
  return StyleSheet.create({
    container: { flex: 1, backgroundColor: colors.bg },
    content: { padding: SPACE.lg, gap: SPACE.md, paddingBottom: SPACE.xxl },
    card: {
      backgroundColor: colors.surface,
      borderRadius: RADII.lg,
      padding: SPACE.lg,
      borderWidth: 1,
      borderColor: colors.border,
      gap: SPACE.sm,
      ...SHADOWS.card,
    },
    overBudgetCard: {
      borderColor: colors.dangerBorder,
      backgroundColor: colors.dangerSoft,
    },
    headerRow: { flexDirection: 'row', justifyContent: 'space-between', alignItems: 'center' },
    restaurant: { ...TYPOGRAPHY.subheading, color: colors.text, flex: 1, paddingRight: 8 },
    rev: {
      fontSize: 11.5,
      fontWeight: '700',
      color: colors.infoText,
      backgroundColor: colors.infoSoft,
      borderWidth: 1,
      borderColor: colors.infoBorder,
      paddingHorizontal: 8,
      paddingVertical: 3,
      borderRadius: RADII.pill,
      overflow: 'hidden',
    },
    inlineAlert: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: 6,
      backgroundColor: colors.dangerSoft,
      borderWidth: 1,
      borderColor: colors.dangerBorder,
      padding: 8,
      borderRadius: RADII.sm,
    },
    flagDanger: { fontSize: 12, color: colors.dangerText, fontWeight: '600', flexShrink: 1 },
    budgetHeader: { flexDirection: 'row', justifyContent: 'space-between', alignItems: 'center', gap: 8 },
    budgetLabelRow: { flexDirection: 'row', alignItems: 'center', gap: 6 },
    budgetStat: { fontSize: 12.5, fontWeight: '800', fontVariant: ['tabular-nums'] },
    progressTrack: {
      height: 8,
      borderRadius: RADII.pill,
      backgroundColor: colors.surfaceMuted,
      overflow: 'hidden',
    },
    progressFill: {
      height: '100%',
      borderRadius: RADII.pill,
    },
    budgetHint: { fontSize: 12, fontWeight: '500' },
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
    itemName: { fontSize: 14, fontWeight: '700', color: colors.text },
    itemMeta: { fontSize: 12, color: colors.textMuted },
    qtyControls: {
      flexDirection: 'row',
      alignItems: 'center',
      backgroundColor: colors.surfaceMuted,
      borderWidth: 1,
      borderColor: colors.border,
      borderRadius: RADII.sm,
      paddingHorizontal: 3,
      paddingVertical: 2,
      gap: 4,
    },
    qtyBtn: {
      width: 28,
      height: 28,
      borderRadius: 6,
      alignItems: 'center',
      justifyContent: 'center',
      ...WEB_INTERACTIVE,
    },
    qtyValue: {
      fontSize: 13.5,
      fontWeight: '700',
      color: colors.text,
      minWidth: 20,
      textAlign: 'center',
      fontVariant: ['tabular-nums'],
    },
    lineTotal: {
      fontSize: 14,
      fontWeight: '700',
      color: colors.text,
      minWidth: 70,
      textAlign: 'right',
      fontVariant: ['tabular-nums'],
    },
    sectionTitle: { fontSize: 14, fontWeight: '700', color: colors.text },
    row: { flexDirection: 'row', justifyContent: 'space-between', alignItems: 'center' },
    muted: { fontSize: 13, color: colors.textMuted },
    amount: { fontSize: 14, color: colors.text, fontVariant: ['tabular-nums'] },
    divider: { height: 1, backgroundColor: colors.border, marginVertical: 4 },
    totalLabel: { fontSize: 15, fontWeight: '700', color: colors.text },
    totalValue: { fontSize: 17, fontWeight: '800', color: colors.primaryText, fontVariant: ['tabular-nums'] },
    emptyBox: {
      backgroundColor: colors.surface,
      borderRadius: RADII.xl,
      borderWidth: 1,
      borderColor: colors.border,
      padding: SPACE.xxl + 4,
      alignItems: 'center',
      gap: SPACE.md,
      ...SHADOWS.card,
    },
    emptyIconCircle: {
      width: 64,
      height: 64,
      borderRadius: 32,
      backgroundColor: colors.primarySoft,
      borderWidth: 1,
      borderColor: colors.primaryBorder,
      alignItems: 'center',
      justifyContent: 'center',
    },
    emptyTitle: { ...TYPOGRAPHY.heading, color: colors.text },
    emptySubtitle: { ...TYPOGRAPHY.body, color: colors.textMuted, textAlign: 'center' },
    ctaStack: { gap: SPACE.sm },
    pressed: { opacity: 0.8 },
  });
}

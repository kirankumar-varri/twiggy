import React, { memo, useCallback, useEffect, useMemo, useState } from 'react';
import {
  ActivityIndicator,
  FlatList,
  Modal,
  Platform,
  Pressable,
  StyleSheet,
  Text,
  View,
} from 'react-native';
import { useLocalSearchParams, useRouter } from 'expo-router';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import { useApp } from '../../src/context/AppContext.tsx';
import { AllergenPromptCard } from '../../src/components/AllergenPromptCard.tsx';
import { AppButton } from '../../src/components/AppButton.tsx';
import { AppIcon } from '../../src/components/AppIcon.tsx';
import { DietBadge, getRestaurantMonogram } from '../../src/components/DietBadge.tsx';
import { ErrorBanner } from '../../src/components/ErrorBanner.tsx';
import { formatEtaBasis, formatPaise } from '../../src/domain/format.ts';
import {
  getApiNotConfiguredPresentation,
  getErrorPresentation,
  getOfflineErrorPresentation,
  type ErrorPresentation,
} from '../../src/errors/errorMap.ts';
import type { AddToCartResult, Dish, Menu, UpdateCartItemResult } from '../../src/graphql/types.ts';
import { sanitizeUntrustedText } from '../../src/security/safeText.ts';
import { GraphQLClientError } from '../../src/api/graphqlClient.ts';
import { useThemeColors, type ThemeColors } from '../../src/theme/colors.ts';
import { RADII, SHADOWS, SPACE, TYPOGRAPHY, WEB_INTERACTIVE } from '../../src/theme/tokens.ts';

export default function RestaurantMenuScreen() {
  const { id } = useLocalSearchParams<{ id: string }>();
  const { client, cache, user, cart, setCartState } = useApp();
  const colors = useThemeColors();
  const insets = useSafeAreaInsets();
  const styles = useMemo(() => createStyles(colors), [colors]);
  const router = useRouter();
  const [menu, setMenu] = useState<Menu | null>(null);
  const [showUnsafe, setShowUnsafe] = useState(false);
  const [selectedReasonDish, setSelectedReasonDish] = useState<Dish | null>(null);
  const [loading, setLoading] = useState(true);
  const [busyDishId, setBusyDishId] = useState<string | null>(null);
  const [addedNotice, setAddedNotice] = useState<string | null>(null);
  const [error, setError] = useState<ErrorPresentation | null>(null);

  const loadMenu = useCallback(async () => {
    if (!id) return;
    setLoading(true);
    setError(null);
    const cached = await cache.getMenuWithMeta(id).catch(() => null);
    if (cached) {
      setMenu(cached.value);
    }
    try {
      const data = await client.request<{ menu: Menu }>('Menu', {
        restaurantId: id,
        includeUnsafe: true,
      });
      setMenu(data.menu);
      await cache.saveMenu(id, data.menu).catch(() => undefined);
    } catch (err) {
      if (err instanceof GraphQLClientError) {
        if (err.kind === 'unconfigured') {
          setError(getApiNotConfiguredPresentation());
        } else if (err.kind === 'offline') {
          const detail = cached
            ? 'Offline. Showing cached menu; adding items requires a live connection.'
            : 'Offline. Connect to the internet to load this menu.';
          setError(getOfflineErrorPresentation('read', detail));
        } else {
          setError(getErrorPresentation(err.code, err.message));
        }
      } else {
        setError(getErrorPresentation('INTERNAL'));
      }
    } finally {
      setLoading(false);
    }
  }, [client, cache, id]);

  useEffect(() => {
    loadMenu();
  }, [loadMenu]);

  const dishQuantities = useMemo(() => {
    const map = new Map<string, number>();
    if (cart && menu && cart.restaurantId === menu.restaurant.id) {
      for (const item of cart.items) {
        map.set(item.dishId, item.quantity);
      }
    }
    return map;
  }, [cart, menu]);

  const handleAddToCart = useCallback(async (dish: Dish) => {
    setError(null);
    setAddedNotice(null);
    setBusyDishId(dish.id);
    try {
      const data = await client.request<{ addToCart: AddToCartResult }>('AddToCart', {
        dishId: dish.id,
        quantity: 1,
      });
      const result = data.addToCart;
      if (result.__typename === 'PolicyViolation') {
        setError(getErrorPresentation(result.code, result.message));
      } else {
        setCartState(result);
        setAddedNotice(`Added ${dish.name} to cart`);
        setTimeout(() => setAddedNotice(null), 2000);
      }
    } catch (err) {
      if (err instanceof GraphQLClientError) {
        if (err.kind === 'unconfigured') {
          setError(getApiNotConfiguredPresentation());
        } else if (err.kind === 'offline') {
          setError(getOfflineErrorPresentation('write', 'You are offline. Adding items to cart requires a live connection.'));
        } else {
          setError(getErrorPresentation(err.code, err.message));
        }
      } else {
        setError(getErrorPresentation('INTERNAL'));
      }
    } finally {
      setBusyDishId(null);
    }
  }, [client, setCartState]);

  const handleUpdateQty = useCallback(async (dish: Dish, nextQty: number) => {
    const safeNextQty = Math.max(0, nextQty);
    const previousCart = cart;
    setError(null);
    setBusyDishId(dish.id);
    if (previousCart && menu && previousCart.restaurantId === menu.restaurant.id) {
      const nextItems = previousCart.items
        .map((it) =>
          it.dishId === dish.id
            ? { ...it, quantity: safeNextQty, lineTotalPaise: it.unitPricePaise * safeNextQty }
            : it,
        )
        .filter((it) => it.quantity > 0);
      setCartState({ ...previousCart, items: nextItems });
    }
    try {
      const data = await client.request<{ updateCartItem: UpdateCartItemResult }>('UpdateCartItem', {
        dishId: dish.id,
        quantity: safeNextQty,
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
  }, [cart, client, menu, setCartState]);

  const dishKeyExtractor = useCallback((item: Dish) => item.id, []);
  const handleToggleUnsafe = useCallback(() => setShowUnsafe((v) => !v), []);
  const handleShowReason = useCallback((dish: Dish) => setSelectedReasonDish(dish), []);
  const renderDishSeparator = useCallback(() => <View style={styles.dishSeparator} />, [styles.dishSeparator]);

  const restaurantIsOpen = menu?.restaurant.isOpen ?? false;
  const renderDishItem = useCallback(
    ({ item }: { item: Dish }) => (
      <DishRow
        dish={item}
        qty={dishQuantities.get(item.id) ?? 0}
        isBusy={busyDishId === item.id}
        restaurantIsOpen={restaurantIsOpen}
        colors={colors}
        styles={styles}
        onAdd={handleAddToCart}
        onUpdateQty={handleUpdateQty}
        onShowReason={handleShowReason}
      />
    ),
    [busyDishId, colors, dishQuantities, handleAddToCart, handleShowReason, handleUpdateQty, restaurantIsOpen, styles],
  );

  if (loading && !menu) {
    return (
      <View style={styles.center}>
        <ActivityIndicator size="large" color={colors.primaryText} />
        <Text style={styles.loadingText}>Loading menu…</Text>
      </View>
    );
  }

  if (!menu) {
    return (
      <View style={styles.center}>
        <AppIcon name="restaurant-outline" size={34} color={colors.textMuted} />
        <Text style={styles.meta}>Menu unavailable.</Text>
        <AppButton label="Retry" variant="secondary" size="sm" icon="refresh-outline" onPress={loadMenu} />
      </View>
    );
  }

  const needsAllergenProfile = user?.allergenProfileCompleted === false;
  const safeDescription = sanitizeUntrustedText(menu.restaurant.untrustedDescription, 400);
  const safeDishes = menu.dishes.filter((d) => d.safe);
  const unsafeDishes = menu.dishes.filter((d) => !d.safe);
  const unverifiedHidden = unsafeDishes.filter((d) => d.allergenStatus === 'UNKNOWN').length;
  const visibleDishes = showUnsafe ? menu.dishes : safeDishes;
  const cartItemCount = cart?.items.reduce((sum, item) => sum + item.quantity, 0) ?? 0;
  const showStickyCartBar = cartItemCount > 0 && cart != null;

  const listHeader = (
    <View style={styles.listHeaderWrap}>
      <View style={styles.topSection}>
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

        {addedNotice ? (
          <View style={styles.addedToast}>
            <AppIcon name="checkmark-circle" size={16} color={colors.successText} />
            <Text style={styles.addedToastText}>{addedNotice}</Text>
          </View>
        ) : null}

        <View style={styles.headerCard}>
          <View style={styles.heroRow}>
            <View style={styles.monogramTile}>
              <Text style={styles.monogramText}>{getRestaurantMonogram(menu.restaurant.name)}</Text>
            </View>
            <View style={styles.heroMain}>
              <View style={styles.row}>
                <Text style={styles.title} numberOfLines={2}>{menu.restaurant.name}</Text>
                <View style={styles.ratingBadge}>
                  <AppIcon name="star" size={12} color={colors.ratingText} />
                  <Text style={styles.ratingText}>{menu.restaurant.rating.toFixed(1)}</Text>
                </View>
              </View>
              <Text style={styles.meta}>
                {menu.restaurant.cuisine}  •  {menu.restaurant.city}  •  {'₹'.repeat(Math.max(1, menu.restaurant.priceBand))}
              </Text>
              <View style={styles.statusRow}>
                <View style={[styles.badge, menu.restaurant.isOpen ? styles.openBadge : styles.closedBadge]}>
                  <Text style={[styles.badgeText, menu.restaurant.isOpen ? styles.openText : styles.closedText]}>
                    {menu.restaurant.isOpen ? 'Open' : 'Closed'}
                  </Text>
                </View>
                <Text style={styles.eta}>
                  {menu.restaurant.etaMinutes} min ({formatEtaBasis(menu.restaurant.etaBasis)}) • {menu.restaurant.openHours}
                </Text>
              </View>
            </View>
          </View>

          <View style={styles.descBox}>
            <Text style={styles.descLabel}>Restaurant description (plain text)</Text>
            <Text style={styles.descText}>{safeDescription.text}</Text>
            {menu.restaurant.descriptionFlagged || safeDescription.hadMarkup || safeDescription.hadLinks ? (
              <Text style={styles.flagText}>
                External text was neutralized. Links and instructions in descriptions are ignored.
              </Text>
            ) : null}
          </View>
        </View>
      </View>

      <View style={styles.stickyHeader}>
        <View style={styles.stickyInner}>
          <View style={styles.flex}>
            <Text style={styles.stickyTitle} numberOfLines={1}>
              {menu.restaurant.name} • {visibleDishes.length} dish{visibleDishes.length === 1 ? '' : 'es'}
            </Text>
            {unsafeDishes.length > 0 ? (
              <Text style={styles.stickyMeta} numberOfLines={1}>
                {unverifiedHidden > 0
                  ? `${unsafeDishes.length} hidden (${unverifiedHidden} allergen info unverified)`
                  : `${unsafeDishes.length} hidden by diet/allergen rules`}
              </Text>
            ) : null}
          </View>
          {unsafeDishes.length > 0 ? (
            <AppButton
              label={showUnsafe ? 'Hide unsafe' : 'Show unsafe'}
              variant={showUnsafe ? 'primary' : 'secondary'}
              size="sm"
              onPress={handleToggleUnsafe}
            />
          ) : null}
        </View>
      </View>
    </View>
  );

  return (
    <View style={styles.container}>
      <FlatList
        style={styles.container}
        contentContainerStyle={[
          styles.content,
          showStickyCartBar && { paddingBottom: 88 + Math.max(insets.bottom, 12) },
        ]}
        data={visibleDishes}
        keyExtractor={dishKeyExtractor}
        renderItem={renderDishItem}
        ItemSeparatorComponent={renderDishSeparator}
        ListHeaderComponent={listHeader}
        ListEmptyComponent={
          <View style={styles.emptyCard}>
            <AppIcon name="shield-outline" size={28} color={colors.textMuted} />
            <Text style={styles.emptyText}>No dishes match your current safety filters.</Text>
          </View>
        }
        initialNumToRender={8}
        maxToRenderPerBatch={8}
        windowSize={7}
        removeClippedSubviews={Platform.OS !== 'web'}
      />

      {showStickyCartBar ? (
        <View style={[styles.floatingBarWrap, { paddingBottom: Math.max(insets.bottom, SPACE.md) }]}>
          <Pressable
            style={({ pressed }) => [styles.floatingCartBtn, pressed && styles.pressed]}
            onPress={() => router.push('/(tabs)/cart')}
            accessibilityRole="button"
          >
            <View>
              <Text style={styles.floatingCount}>
                {cartItemCount} item{cartItemCount === 1 ? '' : 's'} added
              </Text>
              <Text style={styles.floatingTotal}>{formatPaise(cart.pricing.payableTotalPaise)}</Text>
            </View>
            <View style={styles.floatingRight}>
              <Text style={styles.floatingAction}>View Cart</Text>
              <AppIcon name="chevron-forward" size={18} color={colors.textInverse} />
            </View>
          </Pressable>
        </View>
      ) : null}

      <Modal
        visible={Boolean(selectedReasonDish)}
        transparent
        animationType="slide"
        onRequestClose={() => setSelectedReasonDish(null)}
      >
        <View style={styles.modalBackdrop}>
          <View style={styles.modalSheet}>
            <View style={styles.modalHeader}>
              <AppIcon name="shield-outline" size={20} color={colors.dangerText} />
              <Text style={styles.modalTitle}>Why {selectedReasonDish?.name} is blocked</Text>
            </View>
            {selectedReasonDish?.unsafeReasons.map((reason, idx) => (
              <Text key={`${idx}_${reason}`} style={styles.reasonItem}>
                • {reason}
              </Text>
            ))}
            <AppButton
              label="Close"
              size="md"
              onPress={() => setSelectedReasonDish(null)}
              fullWidth
            />
          </View>
        </View>
      </Modal>
    </View>
  );
}

const DishRow = memo(function DishRow({
  dish,
  qty,
  isBusy,
  restaurantIsOpen,
  colors,
  styles,
  onAdd,
  onUpdateQty,
  onShowReason,
}: {
  dish: Dish;
  qty: number;
  isBusy: boolean;
  restaurantIsOpen: boolean;
  colors: ThemeColors;
  styles: ReturnType<typeof createStyles>;
  onAdd: (dish: Dish) => void;
  onUpdateQty: (dish: Dish, nextQty: number) => void;
  onShowReason: (dish: Dish) => void;
}) {
  const isUnknownAllergen = dish.allergenStatus === 'UNKNOWN';
  const canOrder = dish.safe && restaurantIsOpen;

  return (
    <View style={[styles.dishCard, !dish.safe && styles.unsafeCard]}>
      <View style={styles.dishInfo}>
        <DietBadge vegType={dish.vegType} jainFriendly={dish.jainFriendly} />
        <Text style={styles.dishName}>{dish.name}</Text>

        <View style={styles.dishMetaRow}>
          <Text style={styles.meta}>Spice {dish.spiceLevel}/5</Text>
          <Text style={styles.metaDot}>•</Text>
          <AppIcon name="time-outline" size={12} color={colors.textMuted} />
          <Text style={styles.meta}>{dish.prepMinutes}m</Text>
          <Text style={styles.metaDot}>•</Text>
          <AppIcon name="star" size={11} color={colors.warningText} />
          <Text style={styles.meta}>{dish.rating.toFixed(1)}</Text>
        </View>

        <View style={styles.allergenRow}>
          {isUnknownAllergen ? (
            <View style={styles.unknownPill}>
              <AppIcon name="warning-outline" size={11} color={colors.warningText} />
              <Text style={styles.unknownPillText}>Allergens unverified</Text>
            </View>
          ) : dish.allergens.length > 0 ? (
            dish.allergens.map((allergen) => (
              <View key={allergen} style={styles.allergenPill}>
                <Text style={styles.allergenPillText}>{allergen}</Text>
              </View>
            ))
          ) : (
            <View style={styles.verifiedPill}>
              <AppIcon name="checkmark-circle-outline" size={11} color={colors.successText} />
              <Text style={styles.verifiedPillText}>No declared allergens (VERIFIED)</Text>
            </View>
          )}
        </View>

        <Text style={styles.price}>{formatPaise(dish.pricePaise)}</Text>

        {!dish.safe ? (
          <Pressable
            onPress={() => onShowReason(dish)}
            hitSlop={6}
            style={WEB_INTERACTIVE}
            accessibilityRole="button"
          >
            <Text style={styles.reasonLink}>View why this dish is blocked ›</Text>
          </Pressable>
        ) : null}
      </View>

      <View style={styles.actionCol}>
        {qty > 0 && canOrder ? (
          <View style={styles.stepper}>
            <Pressable
              style={({ pressed }) => [styles.stepBtn, pressed && styles.pressed]}
              disabled={isBusy}
              onPress={() => onUpdateQty(dish, qty - 1)}
              accessibilityLabel={`Decrease quantity of ${dish.name}`}
              accessibilityRole="button"
            >
              <AppIcon name="remove" size={16} color={colors.textInverse} />
            </Pressable>
            {isBusy ? (
              <ActivityIndicator size="small" color={colors.textInverse} style={styles.stepQty} />
            ) : (
              <Text style={[styles.stepQty, styles.stepQtyText]}>{qty}</Text>
            )}
            <Pressable
              style={({ pressed }) => [styles.stepBtn, pressed && styles.pressed]}
              disabled={isBusy}
              onPress={() => onUpdateQty(dish, qty + 1)}
              accessibilityLabel={`Increase quantity of ${dish.name}`}
              accessibilityRole="button"
            >
              <AppIcon name="add" size={16} color={colors.textInverse} />
            </Pressable>
          </View>
        ) : (
          <AppButton
            label={!restaurantIsOpen ? 'Closed' : dish.safe ? 'Add' : 'Blocked'}
            variant={canOrder ? 'primary' : 'secondary'}
            size="sm"
            loading={isBusy}
            disabled={!canOrder || isBusy}
            onPress={() => onAdd(dish)}
            style={styles.addBtn}
          />
        )}
      </View>
    </View>
  );
});

function createStyles(colors: ThemeColors) {
  return StyleSheet.create({
    container: { flex: 1, backgroundColor: colors.bg },
    content: { paddingBottom: SPACE.xxl },
    listHeaderWrap: { marginBottom: SPACE.md },
    topSection: {
      padding: SPACE.lg,
      paddingBottom: SPACE.sm,
      gap: SPACE.md,
    },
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
    addedToast: {
      flexDirection: 'row',
      alignItems: 'center',
      justifyContent: 'center',
      gap: 6,
      backgroundColor: colors.successSoft,
      borderColor: colors.successBorder,
      borderWidth: 1,
      padding: 10,
      borderRadius: RADII.sm,
    },
    addedToastText: {
      color: colors.successText,
      fontWeight: '700',
      fontSize: 13,
    },
    headerCard: {
      backgroundColor: colors.surface,
      borderRadius: RADII.lg,
      borderWidth: 1,
      borderColor: colors.border,
      padding: SPACE.lg,
      gap: SPACE.md,
      ...SHADOWS.card,
    },
    heroRow: {
      flexDirection: 'row',
      gap: SPACE.md,
      alignItems: 'flex-start',
    },
    monogramTile: {
      width: 56,
      height: 56,
      borderRadius: RADII.md,
      backgroundColor: colors.primarySoft,
      borderWidth: 1,
      borderColor: colors.primaryBorder,
      alignItems: 'center',
      justifyContent: 'center',
    },
    monogramText: {
      fontSize: 20,
      fontWeight: '800',
      color: colors.primaryText,
    },
    heroMain: {
      flex: 1,
      gap: 5,
    },
    row: { flexDirection: 'row', justifyContent: 'space-between', alignItems: 'flex-start', gap: SPACE.sm },
    title: { ...TYPOGRAPHY.heading, color: colors.text, flex: 1 },
    ratingBadge: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: 3,
      backgroundColor: colors.ratingBg,
      paddingHorizontal: 7,
      paddingVertical: 3,
      borderRadius: RADII.xs,
    },
    ratingText: { color: colors.ratingText, fontSize: 12, fontWeight: '800' },
    statusRow: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: 6,
      flexWrap: 'wrap',
    },
    badge: { paddingHorizontal: 8, paddingVertical: 2, borderRadius: RADII.pill, borderWidth: 1 },
    openBadge: { backgroundColor: colors.successSoft, borderColor: colors.successBorder },
    closedBadge: { backgroundColor: colors.dangerSoft, borderColor: colors.dangerBorder },
    badgeText: { fontSize: 11, fontWeight: '700' },
    openText: { color: colors.successText },
    closedText: { color: colors.dangerText },
    meta: { fontSize: 12, color: colors.textMuted },
    metaDot: { fontSize: 11, color: colors.textMuted },
    eta: { fontSize: 12, fontWeight: '600', color: colors.text, flexShrink: 1 },
    descBox: {
      backgroundColor: colors.surfaceMuted,
      borderWidth: 1,
      borderColor: colors.border,
      borderRadius: RADII.sm,
      padding: SPACE.md - 2,
      gap: 4,
    },
    descLabel: { fontSize: 10.5, fontWeight: '700', color: colors.textMuted, textTransform: 'uppercase', letterSpacing: 0.4 },
    descText: { fontSize: 13, color: colors.text, lineHeight: 18 },
    flagText: { fontSize: 11, color: colors.warningText, fontWeight: '600' },
    stickyHeader: {
      backgroundColor: colors.bg,
      paddingHorizontal: SPACE.lg,
      paddingVertical: SPACE.sm,
      borderBottomWidth: 1,
      borderBottomColor: colors.border,
    },
    stickyInner: {
      flexDirection: 'row',
      alignItems: 'center',
      justifyContent: 'space-between',
      gap: SPACE.sm,
      backgroundColor: colors.surface,
      borderWidth: 1,
      borderColor: colors.border,
      borderRadius: RADII.md,
      paddingHorizontal: SPACE.md,
      paddingVertical: SPACE.sm,
    },
    stickyTitle: {
      ...TYPOGRAPHY.bodyStrong,
      color: colors.text,
    },
    stickyMeta: {
      fontSize: 11.5,
      color: colors.warningText,
      fontWeight: '600',
    },
    dishSeparator: { height: SPACE.md - 2 },
    emptyCard: {
      backgroundColor: colors.surface,
      borderRadius: RADII.lg,
      borderWidth: 1,
      borderColor: colors.border,
      padding: SPACE.xl,
      marginHorizontal: SPACE.lg,
      alignItems: 'center',
      gap: SPACE.sm,
    },
    emptyText: { fontSize: 13, color: colors.textMuted, textAlign: 'center' },
    dishCard: {
      backgroundColor: colors.surface,
      borderRadius: RADII.lg,
      borderWidth: 1,
      borderColor: colors.border,
      marginHorizontal: SPACE.lg,
      padding: SPACE.md + 2,
      flexDirection: 'row',
      alignItems: 'center',
      gap: SPACE.md,
      ...SHADOWS.card,
    },
    unsafeCard: {
      backgroundColor: colors.dangerSoft,
      borderColor: colors.dangerBorder,
    },
    dishInfo: { flex: 1, gap: 5 },
    dishName: { fontSize: 15.5, fontWeight: '700', color: colors.text },
    dishMetaRow: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: 4,
      flexWrap: 'wrap',
    },
    allergenRow: {
      flexDirection: 'row',
      flexWrap: 'wrap',
      gap: 5,
    },
    allergenPill: {
      backgroundColor: colors.surfaceMuted,
      borderWidth: 1,
      borderColor: colors.borderStrong,
      paddingHorizontal: 7,
      paddingVertical: 2,
      borderRadius: RADII.xs,
    },
    allergenPillText: {
      fontSize: 10.5,
      fontWeight: '600',
      color: colors.text,
    },
    unknownPill: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: 3,
      backgroundColor: colors.warningSoft,
      borderWidth: 1,
      borderColor: colors.warningBorder,
      paddingHorizontal: 7,
      paddingVertical: 2,
      borderRadius: RADII.xs,
    },
    unknownPillText: {
      fontSize: 10.5,
      fontWeight: '700',
      color: colors.warningText,
    },
    verifiedPill: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: 3,
      backgroundColor: colors.successSoft,
      borderWidth: 1,
      borderColor: colors.successBorder,
      paddingHorizontal: 7,
      paddingVertical: 2,
      borderRadius: RADII.xs,
    },
    verifiedPillText: {
      fontSize: 10.5,
      fontWeight: '600',
      color: colors.successText,
    },
    price: {
      fontSize: 15,
      fontWeight: '800',
      color: colors.primaryText,
      fontVariant: ['tabular-nums'],
      marginTop: 2,
    },
    reasonLink: { fontSize: 12, fontWeight: '700', color: colors.dangerText, marginTop: 2 },
    actionCol: {
      alignItems: 'flex-end',
      justifyContent: 'center',
    },
    addBtn: {
      minWidth: 78,
    },
    stepper: {
      flexDirection: 'row',
      alignItems: 'center',
      backgroundColor: colors.primary,
      borderRadius: RADII.sm,
      overflow: 'hidden',
      minHeight: 36,
    },
    stepBtn: {
      paddingHorizontal: 9,
      paddingVertical: 8,
      alignItems: 'center',
      justifyContent: 'center',
      ...WEB_INTERACTIVE,
    },
    stepQty: {
      minWidth: 22,
      textAlign: 'center',
    },
    stepQtyText: {
      color: colors.textInverse,
      fontSize: 13.5,
      fontWeight: '800',
      fontVariant: ['tabular-nums'],
    },
    floatingBarWrap: {
      position: 'absolute',
      left: 0,
      right: 0,
      bottom: 0,
      paddingHorizontal: SPACE.lg,
      paddingTop: SPACE.sm,
      backgroundColor: 'transparent',
    },
    floatingCartBtn: {
      flexDirection: 'row',
      alignItems: 'center',
      justifyContent: 'space-between',
      backgroundColor: colors.primary,
      borderRadius: RADII.md,
      paddingHorizontal: SPACE.lg,
      paddingVertical: SPACE.md,
      ...SHADOWS.floating,
      ...WEB_INTERACTIVE,
    },
    floatingCount: {
      color: colors.textInverse,
      fontSize: 11.5,
      fontWeight: '600',
      opacity: 0.9,
    },
    floatingTotal: {
      color: colors.textInverse,
      fontSize: 16,
      fontWeight: '800',
      fontVariant: ['tabular-nums'],
    },
    floatingRight: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: 4,
    },
    floatingAction: {
      color: colors.textInverse,
      fontSize: 14.5,
      fontWeight: '800',
    },
    modalBackdrop: {
      flex: 1,
      backgroundColor: colors.backdrop,
      justifyContent: 'flex-end',
    },
    modalSheet: {
      backgroundColor: colors.surface,
      borderTopWidth: 1,
      borderColor: colors.border,
      borderTopLeftRadius: RADII.xl,
      borderTopRightRadius: RADII.xl,
      padding: SPACE.xl,
      gap: SPACE.md,
    },
    modalHeader: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: SPACE.sm,
    },
    modalTitle: { ...TYPOGRAPHY.heading, color: colors.text, flex: 1 },
    reasonItem: { fontSize: 14, color: colors.dangerText, lineHeight: 20 },
    pressed: { opacity: 0.85 },
  });
}

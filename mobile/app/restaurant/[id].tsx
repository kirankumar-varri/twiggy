import React, { useCallback, useEffect, useMemo, useState } from 'react';
import {
  ActivityIndicator,
  Modal,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  View,
} from 'react-native';
import { useLocalSearchParams, useRouter } from 'expo-router';
import { Ionicons } from '@expo/vector-icons';
import { useApp } from '../../src/context/AppContext.tsx';
import { AllergenPromptCard } from '../../src/components/AllergenPromptCard.tsx';
import { ErrorBanner } from '../../src/components/ErrorBanner.tsx';
import { formatEtaBasis, formatPaise } from '../../src/domain/format.ts';
import {
  getApiNotConfiguredPresentation,
  getErrorPresentation,
  getOfflineErrorPresentation,
  type ErrorPresentation,
} from '../../src/errors/errorMap.ts';
import type { AddToCartResult, Dish, Menu } from '../../src/graphql/types.ts';
import { sanitizeUntrustedText } from '../../src/security/safeText.ts';
import { GraphQLClientError } from '../../src/api/graphqlClient.ts';
import { RADIUS, SPACING, useThemeColors, type ThemeColors } from '../../src/theme/colors.ts';

export default function RestaurantMenuScreen() {
  const { id } = useLocalSearchParams<{ id: string }>();
  const { client, cache, user, setCartState } = useApp();
  const colors = useThemeColors();
  const styles = useMemo(() => createStyles(colors), [colors]);
  const router = useRouter();
  const [menu, setMenu] = useState<Menu | null>(null);
  const [showUnsafe, setShowUnsafe] = useState(false);
  const [selectedReasonDish, setSelectedReasonDish] = useState<Dish | null>(null);
  const [loading, setLoading] = useState(true);
  const [addingDishId, setAddingDishId] = useState<string | null>(null);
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

  const handleAddToCart = async (dish: Dish) => {
    setError(null);
    setAddedNotice(null);
    setAddingDishId(dish.id);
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
      setAddingDishId(null);
    }
  };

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
        <Ionicons name="restaurant-outline" size={34} color={colors.textMuted} />
        <Text style={styles.meta}>Menu unavailable.</Text>
      </View>
    );
  }

  const needsAllergenProfile = user?.allergenProfileCompleted === false;
  const safeDescription = sanitizeUntrustedText(menu.restaurant.untrustedDescription, 400);
  const safeDishes = menu.dishes.filter((d) => d.safe);
  const unsafeDishes = menu.dishes.filter((d) => !d.safe);
  const unverifiedHidden = unsafeDishes.filter((d) => d.allergenStatus === 'UNKNOWN').length;
  const visibleDishes = showUnsafe ? menu.dishes : safeDishes;

  return (
    <ScrollView style={styles.container} contentContainerStyle={styles.content}>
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

      {addedNotice ? <Text style={styles.addedToast}>{addedNotice}</Text> : null}

      <View style={styles.headerCard}>
        <View style={styles.row}>
          <Text style={styles.title}>{menu.restaurant.name}</Text>
          <View style={[styles.badge, menu.restaurant.isOpen ? styles.openBadge : styles.closedBadge]}>
            <Text style={[styles.badgeText, menu.restaurant.isOpen ? styles.openText : styles.closedText]}>
              {menu.restaurant.isOpen ? 'Open' : 'Closed'}
            </Text>
          </View>
        </View>
        <Text style={styles.meta}>
          {menu.restaurant.cuisine}  •  {menu.restaurant.city}  •  ★ {menu.restaurant.rating.toFixed(1)}
        </Text>
        <Text style={styles.eta}>
          ETA {menu.restaurant.etaMinutes} min ({formatEtaBasis(menu.restaurant.etaBasis)})  •  {menu.restaurant.openHours}
        </Text>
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

      {unsafeDishes.length > 0 ? (
        <View style={styles.filterBar}>
          <Text style={[styles.meta, styles.flex]}>
            {unverifiedHidden > 0
              ? `${unsafeDishes.length} dish${unsafeDishes.length === 1 ? '' : 'es'} hidden (${unverifiedHidden} allergen info unverified)`
              : `${unsafeDishes.length} dish${unsafeDishes.length === 1 ? '' : 'es'} hidden by your diet/allergen settings`}
          </Text>
          <Pressable
            style={({ pressed }) => [styles.toggleBtn, pressed && styles.pressed]}
            onPress={() => setShowUnsafe((v) => !v)}
          >
            <Text style={styles.toggleText}>{showUnsafe ? 'Hide unsafe' : 'Show unsafe'}</Text>
          </Pressable>
        </View>
      ) : null}

      {visibleDishes.length === 0 ? (
        <View style={styles.emptyCard}>
          <Ionicons name="shield-outline" size={28} color={colors.textMuted} />
          <Text style={styles.emptyText}>No dishes match your current safety filters.</Text>
        </View>
      ) : (
        visibleDishes.map((dish) => (
          <View key={dish.id} style={[styles.dishCard, !dish.safe && styles.unsafeCard]}>
            <View style={styles.dishInfo}>
              <Text style={styles.dishName}>{dish.name}</Text>
              <Text style={styles.meta}>
                {dish.vegType.toUpperCase()}
                {dish.jainFriendly ? '  •  Jain' : ''}
                {'  •  '}Spice {dish.spiceLevel}/5
                {'  •  '}Prep {dish.prepMinutes}m
              </Text>
              <Text style={styles.meta}>
                Allergens: {dish.allergens.length > 0 ? dish.allergens.join(', ') : 'None declared'} ({dish.allergenStatus})
              </Text>
              <Text style={styles.price}>{formatPaise(dish.pricePaise)}</Text>
              {!dish.safe ? (
                <Pressable onPress={() => setSelectedReasonDish(dish)}>
                  <Text style={styles.reasonLink}>View why this dish is blocked</Text>
                </Pressable>
              ) : null}
            </View>

            <Pressable
              style={({ pressed }) => [
                styles.addBtn,
                (!dish.safe || !menu.restaurant.isOpen || addingDishId === dish.id) && styles.disabled,
                pressed && dish.safe && menu.restaurant.isOpen && styles.pressed,
              ]}
              disabled={!dish.safe || !menu.restaurant.isOpen || addingDishId === dish.id}
              onPress={() => handleAddToCart(dish)}
            >
              {addingDishId === dish.id ? (
                <ActivityIndicator size="small" color={colors.textInverse} />
              ) : (
                <Text style={styles.addBtnText}>{!menu.restaurant.isOpen ? 'Closed' : dish.safe ? 'Add' : 'Blocked'}</Text>
              )}
            </Pressable>
          </View>
        ))
      )}

      <Pressable
        style={({ pressed }) => [styles.cartLinkBtn, pressed && styles.pressed]}
        onPress={() => router.push('/(tabs)/cart')}
      >
        <Ionicons name="cart-outline" size={16} color={colors.text} />
        <Text style={styles.cartLinkText}>View Cart</Text>
      </Pressable>

      <Modal
        visible={Boolean(selectedReasonDish)}
        transparent
        animationType="slide"
        onRequestClose={() => setSelectedReasonDish(null)}
      >
        <View style={styles.modalBackdrop}>
          <View style={styles.modalSheet}>
            <Text style={styles.modalTitle}>Why {selectedReasonDish?.name} is blocked</Text>
            {selectedReasonDish?.unsafeReasons.map((reason, idx) => (
              <Text key={`${idx}_${reason}`} style={styles.reasonItem}>
                • {reason}
              </Text>
            ))}
            <Pressable
              style={({ pressed }) => [styles.primaryBtn, pressed && styles.pressed]}
              onPress={() => setSelectedReasonDish(null)}
            >
              <Text style={styles.primaryBtnText}>Close</Text>
            </Pressable>
          </View>
        </View>
      </Modal>
    </ScrollView>
  );
}

function createStyles(colors: ThemeColors) {
  return StyleSheet.create({
    container: { flex: 1, backgroundColor: colors.bg },
    content: { padding: SPACING.lg, gap: 10, paddingBottom: SPACING.xxl },
    flex: { flex: 1 },
    center: { flex: 1, justifyContent: 'center', alignItems: 'center', padding: SPACING.xxl, backgroundColor: colors.bg, gap: SPACING.sm },
    loadingText: { fontSize: 14, color: colors.textMuted },
    addedToast: {
      backgroundColor: colors.successSoft,
      borderColor: colors.successBorder,
      borderWidth: 1,
      color: colors.successText,
      fontWeight: '700',
      padding: 10,
      borderRadius: RADIUS.sm,
      textAlign: 'center',
      overflow: 'hidden',
    },
    headerCard: {
      backgroundColor: colors.surface,
      borderRadius: RADIUS.lg,
      borderWidth: 1,
      borderColor: colors.border,
      padding: SPACING.lg,
      gap: 6,
    },
    row: { flexDirection: 'row', justifyContent: 'space-between', alignItems: 'center' },
    title: { fontSize: 19, fontWeight: '800', color: colors.text, flex: 1, paddingRight: 8 },
    badge: { paddingHorizontal: 9, paddingVertical: 3, borderRadius: RADIUS.pill, borderWidth: 1 },
    openBadge: { backgroundColor: colors.successSoft, borderColor: colors.successBorder },
    closedBadge: { backgroundColor: colors.dangerSoft, borderColor: colors.dangerBorder },
    badgeText: { fontSize: 11, fontWeight: '700' },
    openText: { color: colors.successText },
    closedText: { color: colors.dangerText },
    meta: { fontSize: 12, color: colors.textMuted },
    eta: { fontSize: 13, fontWeight: '600', color: colors.text },
    descBox: {
      backgroundColor: colors.surfaceMuted,
      borderWidth: 1,
      borderColor: colors.border,
      borderRadius: RADIUS.sm,
      padding: 10,
      marginTop: 4,
      gap: 4,
    },
    descLabel: { fontSize: 11, fontWeight: '700', color: colors.textMuted, textTransform: 'uppercase' },
    descText: { fontSize: 13, color: colors.text, lineHeight: 18 },
    flagText: { fontSize: 11, color: colors.warningText, fontWeight: '600' },
    filterBar: {
      flexDirection: 'row',
      justifyContent: 'space-between',
      alignItems: 'center',
      backgroundColor: colors.surface,
      borderRadius: RADIUS.md,
      borderWidth: 1,
      borderColor: colors.border,
      padding: 10,
      gap: SPACING.sm,
    },
    toggleBtn: {
      backgroundColor: colors.infoSoft,
      borderWidth: 1,
      borderColor: colors.infoBorder,
      paddingHorizontal: 10,
      paddingVertical: 6,
      borderRadius: RADIUS.sm,
    },
    toggleText: { fontSize: 12, fontWeight: '700', color: colors.infoText },
    emptyCard: {
      backgroundColor: colors.surface,
      borderRadius: RADIUS.lg,
      borderWidth: 1,
      borderColor: colors.border,
      padding: SPACING.xl,
      alignItems: 'center',
      gap: SPACING.sm,
    },
    emptyText: { fontSize: 13, color: colors.textMuted, textAlign: 'center' },
    dishCard: {
      backgroundColor: colors.surface,
      borderRadius: RADIUS.lg,
      borderWidth: 1,
      borderColor: colors.border,
      padding: SPACING.md,
      flexDirection: 'row',
      alignItems: 'center',
      gap: SPACING.md,
    },
    unsafeCard: {
      opacity: 0.85,
      backgroundColor: colors.dangerSoft,
      borderColor: colors.dangerBorder,
    },
    dishInfo: { flex: 1, gap: 3 },
    dishName: { fontSize: 15, fontWeight: '700', color: colors.text },
    price: { fontSize: 14, fontWeight: '700', color: colors.primaryText, marginTop: 2, fontVariant: ['tabular-nums'] },
    reasonLink: { fontSize: 12, fontWeight: '700', color: colors.dangerText, marginTop: 2 },
    addBtn: {
      backgroundColor: colors.primary,
      paddingHorizontal: 16,
      paddingVertical: 10,
      borderRadius: RADIUS.sm,
      minWidth: 74,
      alignItems: 'center',
    },
    addBtnText: { color: colors.textInverse, fontWeight: '700', fontSize: 13 },
    pressed: { opacity: 0.85 },
    disabled: { opacity: 0.45 },
    cartLinkBtn: {
      flexDirection: 'row',
      justifyContent: 'center',
      gap: 6,
      backgroundColor: colors.surfaceMuted,
      borderWidth: 1,
      borderColor: colors.border,
      borderRadius: RADIUS.md,
      paddingVertical: 12,
      alignItems: 'center',
      marginTop: 4,
    },
    cartLinkText: { color: colors.text, fontWeight: '700', fontSize: 14 },
    modalBackdrop: {
      flex: 1,
      backgroundColor: colors.backdrop,
      justifyContent: 'flex-end',
    },
    modalSheet: {
      backgroundColor: colors.surface,
      borderTopWidth: 1,
      borderColor: colors.border,
      borderTopLeftRadius: 18,
      borderTopRightRadius: 18,
      padding: SPACING.xl + 2,
      gap: 10,
    },
    modalTitle: { fontSize: 17, fontWeight: '700', color: colors.text },
    reasonItem: { fontSize: 14, color: colors.dangerText, lineHeight: 20 },
    primaryBtn: { backgroundColor: colors.primary, borderRadius: RADIUS.md, paddingVertical: 12, alignItems: 'center', marginTop: 6 },
    primaryBtnText: { color: colors.textInverse, fontWeight: '700', fontSize: 14 },
  });
}

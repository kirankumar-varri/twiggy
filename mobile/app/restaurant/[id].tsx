import React, { useCallback, useEffect, useState } from 'react';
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
import { useApp } from '../../src/context/AppContext.tsx';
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
import { COLORS } from '../../src/theme/colors.ts';

export default function RestaurantMenuScreen() {
  const { id } = useLocalSearchParams<{ id: string }>();
  const { client, cache, setCartState } = useApp();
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
        <ActivityIndicator size="large" color={COLORS.primary} />
      </View>
    );
  }

  if (!menu) {
    return (
      <View style={styles.center}>
        <Text style={styles.meta}>Menu unavailable.</Text>
      </View>
    );
  }

  const safeDescription = sanitizeUntrustedText(menu.restaurant.untrustedDescription, 400);
  const safeDishes = menu.dishes.filter((d) => d.safe);
  const unsafeDishes = menu.dishes.filter((d) => !d.safe);
  const unverifiedHidden = unsafeDishes.filter((d) => d.allergenStatus === 'UNKNOWN').length;
  const visibleDishes = showUnsafe ? menu.dishes : safeDishes;

  return (
    <ScrollView style={styles.container} contentContainerStyle={styles.content}>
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
          {menu.restaurant.cuisine}  |  {menu.restaurant.city}  |  Rating {menu.restaurant.rating.toFixed(1)}
        </Text>
        <Text style={styles.eta}>
          ETA {menu.restaurant.etaMinutes} min ({formatEtaBasis(menu.restaurant.etaBasis)})  |  {menu.restaurant.openHours}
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
          <Text style={styles.meta}>
            {unverifiedHidden > 0
              ? `${unsafeDishes.length} dish${unsafeDishes.length === 1 ? '' : 'es'} hidden (${unverifiedHidden} allergen info unverified)`
              : `${unsafeDishes.length} dish${unsafeDishes.length === 1 ? '' : 'es'} hidden by your diet/allergen settings`}
          </Text>
          <Pressable style={styles.toggleBtn} onPress={() => setShowUnsafe((v) => !v)}>
            <Text style={styles.toggleText}>{showUnsafe ? 'Hide unsafe' : 'Show unsafe'}</Text>
          </Pressable>
        </View>
      ) : null}

      {visibleDishes.map((dish) => (
        <View key={dish.id} style={[styles.dishCard, !dish.safe && styles.unsafeCard]}>
          <View style={styles.dishInfo}>
            <Text style={styles.dishName}>{dish.name}</Text>
            <Text style={styles.meta}>
              {dish.vegType.toUpperCase()}
              {dish.jainFriendly ? '  |  Jain' : ''}
              {'  |  '}Spice {dish.spiceLevel}/5
              {'  |  '}Prep {dish.prepMinutes}m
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
            style={[
              styles.addBtn,
              (!dish.safe || !menu.restaurant.isOpen || addingDishId === dish.id) && styles.disabled,
            ]}
            disabled={!dish.safe || !menu.restaurant.isOpen || addingDishId === dish.id}
            onPress={() => handleAddToCart(dish)}
          >
            {addingDishId === dish.id ? (
              <ActivityIndicator size="small" color="#FFFFFF" />
            ) : (
              <Text style={styles.addBtnText}>{!menu.restaurant.isOpen ? 'Closed' : dish.safe ? 'Add' : 'Blocked'}</Text>
            )}
          </Pressable>
        </View>
      ))}

      <Pressable style={styles.cartLinkBtn} onPress={() => router.push('/(tabs)/cart')}>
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
                - {reason}
              </Text>
            ))}
            <Pressable style={styles.primaryBtn} onPress={() => setSelectedReasonDish(null)}>
              <Text style={styles.primaryBtnText}>Close</Text>
            </Pressable>
          </View>
        </View>
      </Modal>
    </ScrollView>
  );
}

const styles = StyleSheet.create({
  container: { flex: 1, backgroundColor: COLORS.bg },
  content: { padding: 14, gap: 10 },
  center: { flex: 1, justifyContent: 'center', alignItems: 'center', padding: 24 },
  addedToast: {
    backgroundColor: COLORS.successSoft,
    color: COLORS.success,
    fontWeight: '700',
    padding: 10,
    borderRadius: 8,
    textAlign: 'center',
  },
  headerCard: {
    backgroundColor: COLORS.surface,
    borderRadius: 12,
    borderWidth: 1,
    borderColor: COLORS.border,
    padding: 14,
    gap: 6,
  },
  row: { flexDirection: 'row', justifyContent: 'space-between', alignItems: 'center' },
  title: { fontSize: 19, fontWeight: '800', color: COLORS.text, flex: 1, paddingRight: 8 },
  badge: { paddingHorizontal: 8, paddingVertical: 3, borderRadius: 999 },
  openBadge: { backgroundColor: COLORS.successSoft },
  closedBadge: { backgroundColor: COLORS.dangerSoft },
  badgeText: { fontSize: 11, fontWeight: '700' },
  openText: { color: COLORS.success },
  closedText: { color: COLORS.danger },
  meta: { fontSize: 12, color: COLORS.textMuted },
  eta: { fontSize: 13, fontWeight: '600', color: COLORS.text },
  descBox: {
    backgroundColor: COLORS.surfaceMuted,
    borderRadius: 8,
    padding: 10,
    marginTop: 4,
    gap: 4,
  },
  descLabel: { fontSize: 11, fontWeight: '700', color: COLORS.textMuted, textTransform: 'uppercase' },
  descText: { fontSize: 13, color: COLORS.text, lineHeight: 18 },
  flagText: { fontSize: 11, color: COLORS.warning, fontWeight: '600' },
  filterBar: {
    flexDirection: 'row',
    justifyContent: 'space-between',
    alignItems: 'center',
    backgroundColor: COLORS.surface,
    borderRadius: 10,
    borderWidth: 1,
    borderColor: COLORS.border,
    padding: 10,
    gap: 8,
  },
  toggleBtn: { backgroundColor: COLORS.infoSoft, paddingHorizontal: 10, paddingVertical: 6, borderRadius: 8 },
  toggleText: { fontSize: 12, fontWeight: '700', color: COLORS.info },
  dishCard: {
    backgroundColor: COLORS.surface,
    borderRadius: 12,
    borderWidth: 1,
    borderColor: COLORS.border,
    padding: 12,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 12,
  },
  unsafeCard: { opacity: 0.72, backgroundColor: COLORS.dangerSoft, borderColor: '#F3CACA' },
  dishInfo: { flex: 1, gap: 3 },
  dishName: { fontSize: 15, fontWeight: '700', color: COLORS.text },
  price: { fontSize: 14, fontWeight: '700', color: COLORS.primary, marginTop: 2 },
  reasonLink: { fontSize: 12, fontWeight: '700', color: COLORS.danger, marginTop: 2 },
  addBtn: {
    backgroundColor: COLORS.primary,
    paddingHorizontal: 16,
    paddingVertical: 10,
    borderRadius: 8,
    minWidth: 74,
    alignItems: 'center',
  },
  addBtnText: { color: '#FFFFFF', fontWeight: '700', fontSize: 13 },
  disabled: { opacity: 0.45 },
  cartLinkBtn: {
    backgroundColor: COLORS.surfaceMuted,
    borderRadius: 10,
    paddingVertical: 12,
    alignItems: 'center',
    marginTop: 4,
  },
  cartLinkText: { color: COLORS.text, fontWeight: '700', fontSize: 14 },
  modalBackdrop: {
    flex: 1,
    backgroundColor: 'rgba(28, 25, 23, 0.5)',
    justifyContent: 'flex-end',
  },
  modalSheet: {
    backgroundColor: COLORS.surface,
    borderTopLeftRadius: 18,
    borderTopRightRadius: 18,
    padding: 20,
    gap: 10,
  },
  modalTitle: { fontSize: 17, fontWeight: '700', color: COLORS.text },
  reasonItem: { fontSize: 14, color: COLORS.danger, lineHeight: 20 },
  primaryBtn: { backgroundColor: COLORS.primary, borderRadius: 10, paddingVertical: 12, alignItems: 'center', marginTop: 6 },
  primaryBtnText: { color: '#FFFFFF', fontWeight: '700', fontSize: 14 },
});

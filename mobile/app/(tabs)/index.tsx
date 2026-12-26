import React, { memo, useCallback, useEffect, useMemo, useState } from 'react';
import {
  FlatList,
  Platform,
  Pressable,
  RefreshControl,
  ScrollView,
  StyleSheet,
  Text,
  TextInput,
  View,
} from 'react-native';
import { useRouter } from 'expo-router';
import { useApp } from '../../src/context/AppContext.tsx';
import { AllergenPromptCard } from '../../src/components/AllergenPromptCard.tsx';
import { AppButton } from '../../src/components/AppButton.tsx';
import { AppIcon } from '../../src/components/AppIcon.tsx';
import { getRestaurantMonogram } from '../../src/components/DietBadge.tsx';
import { ErrorBanner } from '../../src/components/ErrorBanner.tsx';
import { formatEtaBasis } from '../../src/domain/format.ts';
import {
  getApiNotConfiguredPresentation,
  getErrorPresentation,
  getOfflineErrorPresentation,
  type ErrorPresentation,
} from '../../src/errors/errorMap.ts';
import type { Restaurant } from '../../src/graphql/types.ts';
import { toSafePlainText } from '../../src/security/safeText.ts';
import { GraphQLClientError } from '../../src/api/graphqlClient.ts';
import { useThemeColors, type ThemeColors } from '../../src/theme/colors.ts';
import { RADII, SHADOWS, SPACE, TOUCH_TARGET, TYPOGRAPHY, WEB_INTERACTIVE } from '../../src/theme/tokens.ts';

const CUISINES = ['All', 'South Indian', 'North Indian', 'Biryani', 'Seafood', 'Chinese', 'Desserts'];
const SEARCH_RESTAURANTS_LIMIT = 10;

function getMonogramTone(colors: ThemeColors, cuisine: string): { bg: string; fg: string; border: string } {
  const key = cuisine.toLowerCase();
  if (key.includes('south') || key.includes('veg')) {
    return { bg: colors.vegSoft, fg: colors.vegText, border: colors.vegBorder };
  }
  if (key.includes('sea')) {
    return { bg: colors.infoSoft, fg: colors.infoText, border: colors.infoBorder };
  }
  if (key.includes('dessert')) {
    return { bg: colors.eggSoft, fg: colors.eggText, border: colors.eggBorder };
  }
  if (key.includes('biryani') || key.includes('chinese')) {
    return { bg: colors.nonVegSoft, fg: colors.nonVegText, border: colors.nonVegBorder };
  }
  return { bg: colors.primarySoft, fg: colors.primaryText, border: colors.primaryBorder };
}

function RestaurantSkeletonCard({ colors }: { colors: ThemeColors }) {
  return (
    <View
      style={{
        backgroundColor: colors.surface,
        borderRadius: RADII.lg,
        borderWidth: 1,
        borderColor: colors.border,
        padding: SPACE.lg,
        flexDirection: 'row',
        gap: SPACE.md,
      }}
    >
      <View
        style={{
          width: 60,
          height: 60,
          borderRadius: RADII.md,
          backgroundColor: colors.shimmerBase,
        }}
      />
      <View style={{ flex: 1, gap: 8 }}>
        <View style={{ height: 16, width: '65%', borderRadius: 6, backgroundColor: colors.shimmerBase }} />
        <View style={{ height: 12, width: '85%', borderRadius: 6, backgroundColor: colors.shimmerBase }} />
        <View style={{ height: 12, width: '50%', borderRadius: 6, backgroundColor: colors.shimmerBase }} />
      </View>
    </View>
  );
}

export default function DiscoveryScreen() {
  const { client, cache, user } = useApp();
  const colors = useThemeColors();
  const styles = useMemo(() => createStyles(colors), [colors]);
  const router = useRouter();
  const [query, setQuery] = useState('');
  const [cuisine, setCuisine] = useState('All');
  const [openOnly, setOpenOnly] = useState(false);
  const [vegOnly, setVegOnly] = useState(false);
  const [jainOnly, setJainOnly] = useState(false);
  const [restaurants, setRestaurants] = useState<Restaurant[]>([]);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [error, setError] = useState<ErrorPresentation | null>(null);

  const loadRestaurants = useCallback(
    async (isRefresh = false) => {
      if (isRefresh) setRefreshing(true);
      else setLoading(true);
      setError(null);
      const normalizedQuery = query.trim().toLowerCase() || 'all';
      const cacheKey = `list_${cuisine}_${openOnly ? 'open' : 'all'}_${vegOnly ? 'veg' : 'any'}_${jainOnly ? 'jain' : 'any'}_${normalizedQuery}`;
      const cached = await cache.getRestaurantsWithMeta(cacheKey).catch(() => null);
      if (cached && cached.value.length > 0 && !isRefresh) {
        setRestaurants(cached.value);
      }
      try {
        const data = await client.request<{ searchRestaurants: Restaurant[] }>('SearchRestaurants', {
          input: {
            query: query.trim() || null,
            cuisine: cuisine === 'All' ? null : cuisine,
            openOnly: openOnly || null,
            vegOnly: vegOnly || null,
            jainOnly: jainOnly || null,
            limit: SEARCH_RESTAURANTS_LIMIT,
          },
        });
        setRestaurants(data.searchRestaurants);
        await cache.saveRestaurants(cacheKey, data.searchRestaurants).catch(() => undefined);
      } catch (err) {
        if (err instanceof GraphQLClientError) {
          if (err.kind === 'unconfigured') {
            setError(getApiNotConfiguredPresentation());
          } else if (err.kind === 'offline') {
            const detail = cached
              ? 'Offline. Showing cached restaurants until the connection returns.'
              : 'Offline. Connect to the internet to load restaurants.';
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
    [client, cache, query, cuisine, openOnly, vegOnly, jainOnly],
  );

  useEffect(() => {
    loadRestaurants();
  }, [loadRestaurants]);

  const hasActiveFilters = Boolean(query.trim()) || cuisine !== 'All' || openOnly || vegOnly || jainOnly;

  const clearFilters = () => {
    setQuery('');
    setCuisine('All');
    setOpenOnly(false);
    setVegOnly(false);
    setJainOnly(false);
  };

  const needsAllergenProfile = user?.allergenProfileCompleted === false;

  const keyExtractor = useCallback((item: Restaurant) => item.id, []);
  const openRestaurant = useCallback(
    (id: string) => router.push({ pathname: '/restaurant/[id]', params: { id } }),
    [router],
  );
  const renderRestaurantItem = useCallback(
    ({ item }: { item: Restaurant }) => (
      <RestaurantCard item={item} colors={colors} styles={styles} onPress={openRestaurant} />
    ),
    [colors, styles, openRestaurant],
  );

  const listHeader = useMemo(
    () => (
      <View style={styles.headerStack}>
        {needsAllergenProfile ? (
          <AllergenPromptCard onPress={() => router.push('/profile')} />
        ) : null}
        {error ? (
          <ErrorBanner error={error} onAction={() => loadRestaurants()} onDismiss={() => setError(null)} />
        ) : null}
      </View>
    ),
    [styles.headerStack, needsAllergenProfile, error, router, loadRestaurants],
  );

  return (
    <View style={styles.container}>
      <View style={styles.topHeader}>
        <View style={styles.locationRow}>
          <AppIcon name="location-outline" size={16} color={colors.primaryText} />
          <Text style={styles.locationText}>{user?.city || 'Nearby kitchens'}</Text>
        </View>
        <Pressable
          style={({ pressed }) => [styles.profileBtn, pressed && styles.pressed]}
          onPress={() => router.push('/profile')}
          accessibilityLabel="Open profile and diet preferences"
          accessibilityRole="button"
        >
          <AppIcon name="person-circle-outline" size={17} color={colors.primaryText} />
          <Text style={styles.profileBtnText}>{user?.diet ?? 'Profile'}</Text>
        </Pressable>
      </View>

      <View style={styles.searchRow}>
        <View style={styles.searchWrap}>
          <AppIcon name="search-outline" size={18} color={colors.textMuted} />
          <TextInput
            style={styles.search}
            value={query}
            onChangeText={setQuery}
            onSubmitEditing={() => loadRestaurants()}
            returnKeyType="search"
            placeholder="Search restaurants or cuisines..."
            placeholderTextColor={colors.textMuted}
          />
          {query.length > 0 ? (
            <Pressable
              onPress={() => setQuery('')}
              hitSlop={10}
              accessibilityLabel="Clear search query"
              accessibilityRole="button"
            >
              <AppIcon name="close-circle" size={18} color={colors.textMuted} />
            </Pressable>
          ) : null}
        </View>
      </View>

      <View style={styles.filtersWrap}>
        <ScrollView
          horizontal
          showsHorizontalScrollIndicator={false}
          contentContainerStyle={styles.filtersContent}
        >
          <Pressable
            style={({ pressed }) => [styles.chip, openOnly && styles.chipActive, pressed && styles.pressed]}
            onPress={() => setOpenOnly((v) => !v)}
          >
            <AppIcon
              name="time-outline"
              size={14}
              color={openOnly ? colors.textInverse : colors.textMuted}
            />
            <Text style={[styles.chipText, openOnly && styles.chipTextActive]}>Open now</Text>
          </Pressable>
          <Pressable
            style={({ pressed }) => [styles.chip, vegOnly && styles.chipVegActive, pressed && styles.pressed]}
            onPress={() => setVegOnly((v) => !v)}
          >
            <AppIcon
              name="leaf-outline"
              size={14}
              color={vegOnly ? colors.textInverse : colors.vegText}
            />
            <Text style={[styles.chipText, vegOnly && styles.chipTextActive]}>Veg only</Text>
          </Pressable>
          <Pressable
            style={({ pressed }) => [styles.chip, jainOnly && styles.chipJainActive, pressed && styles.pressed]}
            onPress={() => setJainOnly((v) => !v)}
          >
            <AppIcon
              name="sparkles-outline"
              size={13}
              color={jainOnly ? colors.textInverse : colors.jainText}
            />
            <Text style={[styles.chipText, jainOnly && styles.chipTextActive]}>Jain</Text>
          </Pressable>
          <View style={styles.chipDivider} />
          {CUISINES.map((item) => {
            const active = cuisine === item;
            return (
              <Pressable
                key={item}
                style={({ pressed }) => [styles.chip, active && styles.chipActive, pressed && styles.pressed]}
                onPress={() => setCuisine(item)}
              >
                <Text style={[styles.chipText, active && styles.chipTextActive]}>{item}</Text>
              </Pressable>
            );
          })}
        </ScrollView>
      </View>

      {loading && restaurants.length === 0 ? (
        <ScrollView contentContainerStyle={styles.listContent}>
          {needsAllergenProfile ? (
            <AllergenPromptCard onPress={() => router.push('/profile')} />
          ) : null}
          <RestaurantSkeletonCard colors={colors} />
          <RestaurantSkeletonCard colors={colors} />
          <RestaurantSkeletonCard colors={colors} />
          <Text style={styles.loadingText}>Finding nearby kitchens…</Text>
        </ScrollView>
      ) : (
        <FlatList
          data={restaurants}
          keyExtractor={keyExtractor}
          initialNumToRender={6}
          maxToRenderPerBatch={8}
          windowSize={7}
          removeClippedSubviews={Platform.OS !== 'web'}
          ListHeaderComponent={needsAllergenProfile || error ? listHeader : null}
          refreshControl={
            <RefreshControl
              refreshing={refreshing}
              onRefresh={() => loadRestaurants(true)}
              tintColor={colors.primaryText}
              colors={[colors.primary]}
            />
          }
          contentContainerStyle={styles.listContent}
          ListEmptyComponent={
            <View style={styles.emptyCard}>
              <View style={styles.emptyIconCircle}>
                <AppIcon name="restaurant-outline" size={28} color={colors.primaryText} />
              </View>
              <Text style={styles.emptyTitle}>No matching kitchens</Text>
              <Text style={styles.emptyText}>Try clearing a filter or searching another cuisine.</Text>
              {hasActiveFilters ? (
                <AppButton
                  label="Clear filters"
                  variant="secondary"
                  size="sm"
                  icon="refresh-outline"
                  onPress={clearFilters}
                />
              ) : null}
            </View>
          }
          renderItem={renderRestaurantItem}
        />
      )}
    </View>
  );
}

const RestaurantCard = memo(function RestaurantCard({
  item,
  colors,
  styles,
  onPress,
}: {
  item: Restaurant;
  colors: ThemeColors;
  styles: ReturnType<typeof createStyles>;
  onPress: (id: string) => void;
}) {
  const tone = getMonogramTone(colors, item.cuisine);
  const isVegCuisine = item.cuisine.toLowerCase().includes('veg');
  return (
    <Pressable
      style={(state) => {
        const hovered = (state as { hovered?: boolean }).hovered;
        return [
          styles.card,
          !item.isOpen && styles.cardClosed,
          hovered && item.isOpen && styles.cardHovered,
          state.pressed && styles.cardPressed,
        ];
      }}
      onPress={() => onPress(item.id)}
      accessibilityRole="button"
      accessibilityLabel={`${item.name}, ${item.cuisine}, ${item.isOpen ? 'Open' : 'Closed'}, rating ${item.rating.toFixed(1)}`}
    >
      <View style={styles.cardTopRow}>
        <View style={[styles.monogramTile, { backgroundColor: tone.bg, borderColor: tone.border }]}>
          <Text style={[styles.monogramText, { color: tone.fg }]}>
            {getRestaurantMonogram(item.name)}
          </Text>
          <View
            style={[
              styles.openDot,
              { backgroundColor: item.isOpen ? colors.success : colors.danger, borderColor: colors.surface },
            ]}
          />
        </View>

        <View style={styles.cardMain}>
          <View style={styles.titleRow}>
            <Text style={styles.cardTitle} numberOfLines={1}>
              {item.name}
            </Text>
            <View style={styles.ratingBadge}>
              <AppIcon name="star" size={11} color={colors.ratingText} />
              <Text style={styles.ratingText}>{item.rating.toFixed(1)}</Text>
            </View>
          </View>

          <View style={styles.tagRow}>
            <View style={styles.cuisinePill}>
              <Text style={styles.cuisinePillText}>{item.cuisine}</Text>
            </View>
            <Text style={styles.metaDot}>•</Text>
            <Text style={styles.priceBand}>{'₹'.repeat(Math.max(1, item.priceBand))}</Text>
            {isVegCuisine ? (
              <>
                <Text style={styles.metaDot}>•</Text>
                <Text style={styles.vegHint}>Veg</Text>
              </>
            ) : null}
            {!item.isOpen ? (
              <View style={styles.closedBadge}>
                <Text style={styles.closedText}>Closed</Text>
              </View>
            ) : null}
          </View>

          <View style={styles.etaRow}>
            <AppIcon name="time-outline" size={13} color={colors.primaryText} />
            <Text style={styles.etaText}>{item.etaMinutes} min</Text>
            <Text style={styles.etaBasis}>
              • {formatEtaBasis(item.etaBasis)} • {item.openHours}
            </Text>
          </View>
        </View>
      </View>

      <Text style={styles.desc} numberOfLines={2}>
        {toSafePlainText(item.untrustedDescription, 140)}
      </Text>
      {item.descriptionFlagged ? (
        <View style={styles.flagRow}>
          <AppIcon name="shield-outline" size={12} color={colors.warningText} />
          <Text style={styles.flagNotice}>Description neutralized for safety</Text>
        </View>
      ) : null}
    </Pressable>
  );
});

function createStyles(colors: ThemeColors) {
  return StyleSheet.create({
    container: { flex: 1, backgroundColor: colors.bg },
    topHeader: {
      flexDirection: 'row',
      alignItems: 'center',
      justifyContent: 'space-between',
      paddingHorizontal: SPACE.lg,
      paddingTop: SPACE.md,
      paddingBottom: SPACE.xs + 2,
    },
    locationRow: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: 5,
    },
    locationText: {
      ...TYPOGRAPHY.label,
      color: colors.text,
    },
    profileBtn: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: 5,
      backgroundColor: colors.primarySoft,
      borderWidth: 1,
      borderColor: colors.primaryBorder,
      borderRadius: RADII.pill,
      paddingHorizontal: SPACE.md,
      paddingVertical: 6,
      minHeight: 34,
      ...WEB_INTERACTIVE,
    },
    profileBtnText: { color: colors.primaryText, fontWeight: '700', fontSize: 12 },
    searchRow: {
      paddingHorizontal: SPACE.lg,
      paddingBottom: SPACE.sm + 2,
    },
    searchWrap: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: SPACE.sm,
      backgroundColor: colors.surface,
      borderWidth: 1,
      borderColor: colors.border,
      borderRadius: RADII.md,
      paddingHorizontal: SPACE.md,
      minHeight: TOUCH_TARGET + 2,
      ...SHADOWS.card,
    },
    search: {
      flex: 1,
      paddingVertical: 10,
      fontSize: 15,
      color: colors.text,
    },
    filtersWrap: {
      borderBottomWidth: 1,
      borderBottomColor: colors.border,
      paddingBottom: SPACE.sm + 2,
    },
    filtersContent: {
      paddingHorizontal: SPACE.lg,
      gap: SPACE.sm,
      alignItems: 'center',
    },
    chipDivider: {
      width: 1,
      height: 20,
      backgroundColor: colors.border,
    },
    chip: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: 5,
      paddingHorizontal: 13,
      paddingVertical: 7,
      borderRadius: RADII.pill,
      borderWidth: 1,
      borderColor: colors.border,
      backgroundColor: colors.surface,
      ...WEB_INTERACTIVE,
    },
    chipActive: { backgroundColor: colors.primary, borderColor: colors.primary },
    chipVegActive: { backgroundColor: colors.veg, borderColor: colors.veg },
    chipJainActive: { backgroundColor: colors.jain, borderColor: colors.jain },
    chipText: { fontSize: 13, color: colors.text, fontWeight: '600' },
    chipTextActive: { color: colors.textInverse, fontWeight: '700' },
    headerStack: { gap: SPACE.md, marginBottom: SPACE.xs },
    listContent: { padding: SPACE.lg, gap: SPACE.md, paddingBottom: SPACE.xxl },
    loadingText: { fontSize: 13, color: colors.textMuted, fontWeight: '500', textAlign: 'center', marginTop: 4 },
    emptyCard: {
      backgroundColor: colors.surface,
      borderRadius: RADII.xl,
      borderWidth: 1,
      borderColor: colors.border,
      padding: SPACE.xxl,
      alignItems: 'center',
      gap: SPACE.sm + 2,
    },
    emptyIconCircle: {
      width: 56,
      height: 56,
      borderRadius: 28,
      backgroundColor: colors.primarySoft,
      borderWidth: 1,
      borderColor: colors.primaryBorder,
      alignItems: 'center',
      justifyContent: 'center',
    },
    emptyTitle: { ...TYPOGRAPHY.subheading, color: colors.text },
    emptyText: { ...TYPOGRAPHY.body, color: colors.textMuted, textAlign: 'center' },
    card: {
      backgroundColor: colors.surface,
      borderRadius: RADII.lg,
      padding: SPACE.lg - 2,
      borderWidth: 1,
      borderColor: colors.border,
      gap: SPACE.sm,
      ...SHADOWS.card,
      ...WEB_INTERACTIVE,
    },
    cardHovered: {
      borderColor: colors.primaryBorder,
      transform: [{ translateY: -1 }],
    },
    cardClosed: { opacity: 0.72 },
    cardPressed: { opacity: 0.9, transform: [{ scale: 0.992 }] },
    cardTopRow: {
      flexDirection: 'row',
      gap: SPACE.md,
      alignItems: 'flex-start',
    },
    monogramTile: {
      width: 58,
      height: 58,
      borderRadius: RADII.md,
      borderWidth: 1,
      alignItems: 'center',
      justifyContent: 'center',
    },
    monogramText: {
      fontSize: 19,
      fontWeight: '800',
      letterSpacing: 0.6,
    },
    openDot: {
      position: 'absolute',
      right: -3,
      bottom: -3,
      width: 13,
      height: 13,
      borderRadius: 6.5,
      borderWidth: 2,
    },
    cardMain: {
      flex: 1,
      gap: 4,
    },
    titleRow: {
      flexDirection: 'row',
      alignItems: 'center',
      justifyContent: 'space-between',
      gap: SPACE.sm,
    },
    cardTitle: {
      ...TYPOGRAPHY.subheading,
      color: colors.text,
      flex: 1,
    },
    ratingBadge: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: 3,
      backgroundColor: colors.ratingBg,
      paddingHorizontal: 7,
      paddingVertical: 3,
      borderRadius: RADII.xs,
    },
    ratingText: {
      color: colors.ratingText,
      fontSize: 11.5,
      fontWeight: '800',
      fontVariant: ['tabular-nums'],
    },
    tagRow: {
      flexDirection: 'row',
      alignItems: 'center',
      flexWrap: 'wrap',
      gap: 5,
    },
    cuisinePill: {
      backgroundColor: colors.surfaceMuted,
      borderWidth: 1,
      borderColor: colors.border,
      paddingHorizontal: 7,
      paddingVertical: 2,
      borderRadius: RADII.xs,
    },
    cuisinePillText: {
      fontSize: 11,
      fontWeight: '600',
      color: colors.textMuted,
    },
    metaDot: { fontSize: 11, color: colors.textMuted },
    priceBand: { fontSize: 12, fontWeight: '700', color: colors.text },
    vegHint: { fontSize: 11, fontWeight: '700', color: colors.vegText },
    closedBadge: {
      backgroundColor: colors.dangerSoft,
      borderWidth: 1,
      borderColor: colors.dangerBorder,
      paddingHorizontal: 6,
      paddingVertical: 1,
      borderRadius: RADII.xs,
    },
    closedText: { fontSize: 10.5, fontWeight: '700', color: colors.dangerText },
    etaRow: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: 4,
      flexWrap: 'wrap',
    },
    etaText: { fontSize: 12.5, fontWeight: '700', color: colors.text },
    etaBasis: { fontSize: 12, color: colors.textMuted, flexShrink: 1 },
    desc: { fontSize: 13, color: colors.textMuted, lineHeight: 18 },
    flagRow: { flexDirection: 'row', alignItems: 'center', gap: 4 },
    flagNotice: { fontSize: 11, color: colors.warningText, fontWeight: '600' },
    pressed: { opacity: 0.85 },
  });
}

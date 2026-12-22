import React, { useCallback, useEffect, useMemo, useState } from 'react';
import {
  ActivityIndicator,
  FlatList,
  Pressable,
  RefreshControl,
  ScrollView,
  StyleSheet,
  Text,
  TextInput,
  View,
} from 'react-native';
import { useRouter } from 'expo-router';
import { Ionicons } from '@expo/vector-icons';
import { useApp } from '../../src/context/AppContext.tsx';
import { AllergenPromptCard } from '../../src/components/AllergenPromptCard.tsx';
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
import { RADIUS, SPACING, useThemeColors, type ThemeColors } from '../../src/theme/colors.ts';

const CUISINES = ['All', 'South Indian', 'North Indian', 'Biryani', 'Seafood', 'Chinese', 'Desserts'];
const SEARCH_RESTAURANTS_LIMIT = 10;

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

  const needsAllergenProfile = user?.allergenProfileCompleted === false;

  const listHeader = (
    <View style={styles.headerStack}>
      {needsAllergenProfile ? (
        <AllergenPromptCard onPress={() => router.push('/profile')} />
      ) : null}
      {error ? (
        <ErrorBanner error={error} onAction={() => loadRestaurants()} onDismiss={() => setError(null)} />
      ) : null}
    </View>
  );

  return (
    <View style={styles.container}>
      <View style={styles.topBar}>
        <View style={styles.searchWrap}>
          <Ionicons name="search-outline" size={18} color={colors.textMuted} />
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
            <Pressable onPress={() => setQuery('')} hitSlop={8}>
              <Ionicons name="close-circle" size={18} color={colors.textMuted} />
            </Pressable>
          ) : null}
        </View>
        <Pressable
          style={({ pressed }) => [styles.profileBtn, pressed && styles.pressed]}
          onPress={() => router.push('/profile')}
          accessibilityLabel="Open profile and diet preferences"
        >
          <Ionicons name="person-circle-outline" size={16} color={colors.primaryText} />
          <Text style={styles.profileBtnText}>{user?.diet ?? 'Profile'}</Text>
        </Pressable>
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
            <Text style={[styles.chipText, openOnly && styles.chipTextActive]}>Open now</Text>
          </Pressable>
          <Pressable
            style={({ pressed }) => [styles.chip, vegOnly && styles.chipActive, pressed && styles.pressed]}
            onPress={() => setVegOnly((v) => !v)}
          >
            <Text style={[styles.chipText, vegOnly && styles.chipTextActive]}>Veg only</Text>
          </Pressable>
          <Pressable
            style={({ pressed }) => [styles.chip, jainOnly && styles.chipActive, pressed && styles.pressed]}
            onPress={() => setJainOnly((v) => !v)}
          >
            <Text style={[styles.chipText, jainOnly && styles.chipTextActive]}>Jain</Text>
          </Pressable>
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
        <View style={styles.center}>
          {needsAllergenProfile ? (
            <View style={styles.loadingPrompt}>
              <AllergenPromptCard onPress={() => router.push('/profile')} />
            </View>
          ) : null}
          <ActivityIndicator color={colors.primaryText} size="large" />
          <Text style={styles.loadingText}>Finding nearby kitchens…</Text>
        </View>
      ) : (
        <FlatList
          data={restaurants}
          keyExtractor={(item) => item.id}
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
              <Ionicons name="restaurant-outline" size={32} color={colors.textMuted} />
              <Text style={styles.emptyTitle}>No matching kitchens</Text>
              <Text style={styles.emptyText}>Try clearing a filter or searching another cuisine.</Text>
            </View>
          }
          renderItem={({ item }) => (
            <Pressable
              style={({ pressed }) => [
                styles.card,
                !item.isOpen && styles.cardClosed,
                pressed && styles.pressed,
              ]}
              onPress={() => router.push({ pathname: '/restaurant/[id]', params: { id: item.id } })}
            >
              <View style={styles.cardHeader}>
                <Text style={styles.cardTitle}>{item.name}</Text>
                <View style={[styles.statusBadge, item.isOpen ? styles.openBadge : styles.closedBadge]}>
                  <Text style={[styles.statusText, item.isOpen ? styles.openText : styles.closedText]}>
                    {item.isOpen ? 'Open' : 'Closed'}
                  </Text>
                </View>
              </View>

              <Text style={styles.meta}>
                {item.cuisine}  •  {item.city}  •  ★ {item.rating.toFixed(1)}  •  {'₹'.repeat(Math.max(1, item.priceBand))}
              </Text>

              <Text style={styles.eta}>
                ETA {item.etaMinutes} min ({formatEtaBasis(item.etaBasis)})  •  {item.openHours}
              </Text>

              <Text style={styles.desc} numberOfLines={2}>
                {toSafePlainText(item.untrustedDescription, 140)}
              </Text>
              {item.descriptionFlagged ? (
                <View style={styles.flagRow}>
                  <Ionicons name="shield-outline" size={12} color={colors.warningText} />
                  <Text style={styles.flagNotice}>Description filtered for plain-text display</Text>
                </View>
              ) : null}
            </Pressable>
          )}
        />
      )}
    </View>
  );
}

function createStyles(colors: ThemeColors) {
  return StyleSheet.create({
    container: { flex: 1, backgroundColor: colors.bg },
    topBar: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: SPACING.sm,
      paddingHorizontal: SPACING.lg,
      paddingTop: SPACING.md,
      paddingBottom: SPACING.sm,
    },
    searchWrap: {
      flex: 1,
      flexDirection: 'row',
      alignItems: 'center',
      gap: SPACING.sm,
      backgroundColor: colors.surface,
      borderWidth: 1,
      borderColor: colors.border,
      borderRadius: RADIUS.md,
      paddingHorizontal: SPACING.md,
      minHeight: 44,
    },
    search: {
      flex: 1,
      paddingVertical: 10,
      fontSize: 15,
      color: colors.text,
    },
    profileBtn: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: 5,
      backgroundColor: colors.primarySoft,
      borderWidth: 1,
      borderColor: colors.primaryBorder,
      borderRadius: RADIUS.md,
      paddingHorizontal: 11,
      minHeight: 44,
      justifyContent: 'center',
    },
    profileBtnText: { color: colors.primaryText, fontWeight: '700', fontSize: 12 },
    filtersWrap: {
      borderBottomWidth: 1,
      borderBottomColor: colors.border,
      paddingBottom: SPACING.sm + 2,
      marginBottom: SPACING.xs,
    },
    filtersContent: {
      paddingHorizontal: SPACING.lg,
      paddingTop: 2,
      gap: SPACING.sm,
      alignItems: 'center',
    },
    chip: {
      paddingHorizontal: 13,
      paddingVertical: 7,
      borderRadius: RADIUS.pill,
      borderWidth: 1,
      borderColor: colors.border,
      backgroundColor: colors.surface,
    },
    chipActive: { backgroundColor: colors.primary, borderColor: colors.primary },
    chipText: { fontSize: 13, color: colors.text, fontWeight: '500' },
    chipTextActive: { color: colors.textInverse, fontWeight: '700' },
    headerStack: { gap: SPACING.md, marginBottom: SPACING.xs },
    listContent: { padding: SPACING.lg, gap: SPACING.md, paddingBottom: SPACING.xxl },
    center: { flex: 1, justifyContent: 'center', alignItems: 'center', padding: SPACING.xxl, gap: SPACING.md },
    loadingPrompt: { width: '100%', marginBottom: SPACING.sm },
    loadingText: { fontSize: 14, color: colors.textMuted, fontWeight: '500' },
    emptyCard: {
      backgroundColor: colors.surface,
      borderRadius: RADIUS.xl,
      borderWidth: 1,
      borderColor: colors.border,
      padding: SPACING.xxl,
      alignItems: 'center',
      gap: SPACING.sm,
    },
    emptyTitle: { fontSize: 16, fontWeight: '700', color: colors.text },
    emptyText: { fontSize: 13, color: colors.textMuted, textAlign: 'center' },
    card: {
      backgroundColor: colors.surface,
      borderRadius: RADIUS.lg,
      padding: SPACING.lg,
      borderWidth: 1,
      borderColor: colors.border,
      gap: 6,
    },
    cardClosed: { opacity: 0.72 },
    cardHeader: { flexDirection: 'row', justifyContent: 'space-between', alignItems: 'center' },
    cardTitle: { fontSize: 16, fontWeight: '700', color: colors.text, flex: 1, paddingRight: 8 },
    statusBadge: { paddingHorizontal: 9, paddingVertical: 3, borderRadius: RADIUS.pill },
    openBadge: { backgroundColor: colors.successSoft, borderWidth: 1, borderColor: colors.successBorder },
    closedBadge: { backgroundColor: colors.dangerSoft, borderWidth: 1, borderColor: colors.dangerBorder },
    statusText: { fontSize: 11, fontWeight: '700' },
    openText: { color: colors.successText },
    closedText: { color: colors.dangerText },
    meta: { fontSize: 13, color: colors.textMuted },
    eta: { fontSize: 13, fontWeight: '600', color: colors.text },
    desc: { fontSize: 13, color: colors.textMuted, lineHeight: 18 },
    flagRow: { flexDirection: 'row', alignItems: 'center', gap: 4, marginTop: 2 },
    flagNotice: { fontSize: 11, color: colors.warningText, fontWeight: '600' },
    pressed: { opacity: 0.85 },
  });
}

import React, { useCallback, useEffect, useState } from 'react';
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
import { useApp } from '../../src/context/AppContext.tsx';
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
import { COLORS } from '../../src/theme/colors.ts';

const CUISINES = ['All', 'South Indian', 'North Indian', 'Biryani', 'Seafood', 'Chinese', 'Desserts'];
const SEARCH_RESTAURANTS_LIMIT = 10;

export default function DiscoveryScreen() {
  const { client, cache, user } = useApp();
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

  return (
    <View style={styles.container}>
      <View style={styles.topBar}>
        <TextInput
          style={styles.search}
          value={query}
          onChangeText={setQuery}
          onSubmitEditing={() => loadRestaurants()}
          returnKeyType="search"
          placeholder="Search restaurants or cuisines..."
          placeholderTextColor={COLORS.textMuted}
        />
        <Pressable style={styles.profileBtn} onPress={() => router.push('/profile')}>
          <Text style={styles.profileBtnText}>{user?.diet ?? 'Profile'}</Text>
        </Pressable>
      </View>

      <ScrollView horizontal showsHorizontalScrollIndicator={false} style={styles.filtersRow} contentContainerStyle={styles.filtersContent}>
        <Pressable style={[styles.chip, openOnly && styles.chipActive]} onPress={() => setOpenOnly((v) => !v)}>
          <Text style={[styles.chipText, openOnly && styles.chipTextActive]}>Open now</Text>
        </Pressable>
        <Pressable style={[styles.chip, vegOnly && styles.chipActive]} onPress={() => setVegOnly((v) => !v)}>
          <Text style={[styles.chipText, vegOnly && styles.chipTextActive]}>Veg only</Text>
        </Pressable>
        <Pressable style={[styles.chip, jainOnly && styles.chipActive]} onPress={() => setJainOnly((v) => !v)}>
          <Text style={[styles.chipText, jainOnly && styles.chipTextActive]}>Jain</Text>
        </Pressable>
        {CUISINES.map((item) => (
          <Pressable
            key={item}
            style={[styles.chip, cuisine === item && styles.chipActive]}
            onPress={() => setCuisine(item)}
          >
            <Text style={[styles.chipText, cuisine === item && styles.chipTextActive]}>{item}</Text>
          </Pressable>
        ))}
      </ScrollView>

      {error ? (
        <View style={styles.errorWrap}>
          <ErrorBanner error={error} onAction={() => loadRestaurants()} onDismiss={() => setError(null)} />
        </View>
      ) : null}

      {loading && restaurants.length === 0 ? (
        <View style={styles.center}>
          <ActivityIndicator color={COLORS.primary} size="large" />
        </View>
      ) : (
        <FlatList
          data={restaurants}
          keyExtractor={(item) => item.id}
          refreshControl={<RefreshControl refreshing={refreshing} onRefresh={() => loadRestaurants(true)} />}
          contentContainerStyle={styles.listContent}
          ListEmptyComponent={
            <View style={styles.center}>
              <Text style={styles.emptyText}>No restaurants match your current filters.</Text>
            </View>
          }
          renderItem={({ item }) => (
            <Pressable
              style={[styles.card, !item.isOpen && styles.cardClosed]}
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
                {item.cuisine}  |  {item.city}  |  Rating {item.rating.toFixed(1)}  |  {'₹'.repeat(Math.max(1, item.priceBand))}
              </Text>

              <Text style={styles.eta}>
                ETA {item.etaMinutes} min  ({formatEtaBasis(item.etaBasis)})  |  {item.openHours}
              </Text>

              <Text style={styles.desc} numberOfLines={2}>
                {toSafePlainText(item.untrustedDescription, 140)}
              </Text>
              {item.descriptionFlagged ? (
                <Text style={styles.flagNotice}>Description filtered for plain-text display</Text>
              ) : null}
            </Pressable>
          )}
        />
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  container: { flex: 1, backgroundColor: COLORS.bg },
  topBar: { flexDirection: 'row', gap: 8, paddingHorizontal: 14, paddingTop: 12, paddingBottom: 8 },
  search: {
    flex: 1,
    backgroundColor: COLORS.surface,
    borderWidth: 1,
    borderColor: COLORS.border,
    borderRadius: 10,
    paddingHorizontal: 12,
    paddingVertical: 10,
    fontSize: 15,
    color: COLORS.text,
  },
  profileBtn: {
    backgroundColor: COLORS.primarySoft,
    borderWidth: 1,
    borderColor: COLORS.primary,
    borderRadius: 10,
    paddingHorizontal: 12,
    justifyContent: 'center',
  },
  profileBtnText: { color: COLORS.primary, fontWeight: '700', fontSize: 12 },
  filtersRow: { maxHeight: 46 },
  filtersContent: { paddingHorizontal: 14, gap: 8, alignItems: 'center', paddingBottom: 8 },
  chip: {
    paddingHorizontal: 12,
    paddingVertical: 6,
    borderRadius: 999,
    borderWidth: 1,
    borderColor: COLORS.border,
    backgroundColor: COLORS.surface,
  },
  chipActive: { backgroundColor: COLORS.primary, borderColor: COLORS.primary },
  chipText: { fontSize: 13, color: COLORS.text, fontWeight: '500' },
  chipTextActive: { color: '#FFFFFF', fontWeight: '700' },
  errorWrap: { paddingHorizontal: 14 },
  listContent: { padding: 14, gap: 12 },
  center: { flex: 1, justifyContent: 'center', alignItems: 'center', padding: 24 },
  emptyText: { fontSize: 14, color: COLORS.textMuted, textAlign: 'center' },
  card: {
    backgroundColor: COLORS.surface,
    borderRadius: 12,
    padding: 14,
    borderWidth: 1,
    borderColor: COLORS.border,
    gap: 5,
  },
  cardClosed: { opacity: 0.72 },
  cardHeader: { flexDirection: 'row', justifyContent: 'space-between', alignItems: 'center' },
  cardTitle: { fontSize: 16, fontWeight: '700', color: COLORS.text, flex: 1, paddingRight: 8 },
  statusBadge: { paddingHorizontal: 8, paddingVertical: 3, borderRadius: 999 },
  openBadge: { backgroundColor: COLORS.successSoft },
  closedBadge: { backgroundColor: COLORS.dangerSoft },
  statusText: { fontSize: 11, fontWeight: '700' },
  openText: { color: COLORS.success },
  closedText: { color: COLORS.danger },
  meta: { fontSize: 13, color: COLORS.textMuted },
  eta: { fontSize: 13, fontWeight: '600', color: COLORS.text },
  desc: { fontSize: 13, color: COLORS.textMuted, lineHeight: 18 },
  flagNotice: { fontSize: 11, color: COLORS.warning, fontWeight: '600' },
});

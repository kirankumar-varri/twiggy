import React, { useCallback, useEffect, useState } from 'react';
import {
  ActivityIndicator,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  TextInput,
  View,
} from 'react-native';
import { useApp } from '../src/context/AppContext.tsx';
import { ErrorBanner } from '../src/components/ErrorBanner.tsx';
import { formatDietLabel } from '../src/domain/format.ts';
import {
  getApiNotConfiguredPresentation,
  getErrorPresentation,
  getOfflineErrorPresentation,
  type ErrorPresentation,
} from '../src/errors/errorMap.ts';
import type { Address, Diet, User } from '../src/graphql/types.ts';
import { GraphQLClientError } from '../src/api/graphqlClient.ts';
import { COLORS } from '../src/theme/colors.ts';

const DIETS: Diet[] = ['VEG', 'JAIN', 'EGG', 'NONVEG'];
const COMMON_ALLERGENS = ['dairy', 'egg', 'gluten', 'peanut', 'shellfish', 'soy', 'tree_nut'];

export default function ProfileScreen() {
  const { client, user, setUserState } = useApp();
  const [name, setName] = useState(user?.name ?? '');
  const [diet, setDiet] = useState<Diet>(user?.diet ?? 'VEG');
  const [allergens, setAllergens] = useState<string[]>(user?.allergens ?? []);
  const [customAllergen, setCustomAllergen] = useState('');
  const [city, setCity] = useState(user?.city ?? 'Bengaluru');
  const [budgetInr, setBudgetInr] = useState(
    user?.budgetPaise != null ? String(Math.round(user.budgetPaise / 100)) : '',
  );
  const [addresses, setAddresses] = useState<Address[]>([]);
  const [addrLabel, setAddrLabel] = useState('');
  const [addrLine1, setAddrLine1] = useState('');
  const [saving, setSaving] = useState(false);
  const [savedToast, setSavedToast] = useState<string | null>(null);
  const [error, setError] = useState<ErrorPresentation | null>(null);

  const loadAddresses = useCallback(async () => {
    try {
      const data = await client.request<{ addresses: Address[] }>('Addresses');
      setAddresses(data.addresses);
    } catch {
      // Ignore transient errors on initial load.
    }
  }, [client]);

  useEffect(() => {
    loadAddresses();
  }, [loadAddresses]);

  const toggleAllergen = (token: string) => {
    setAllergens((prev) => (prev.includes(token) ? prev.filter((a) => a !== token) : [...prev, token]));
  };

  const addCustomAllergen = () => {
    const cleaned = customAllergen.trim().toLowerCase();
    if (!cleaned) return;
    if (!allergens.includes(cleaned)) {
      setAllergens((prev) => [...prev, cleaned]);
    }
    setCustomAllergen('');
  };

  const saveProfile = async () => {
    setError(null);
    setSavedToast(null);
    const trimmedBudget = budgetInr.trim();
    let budgetPaise: number | null = null;
    if (trimmedBudget.length > 0) {
      const parsed = Number(trimmedBudget);
      if (!Number.isFinite(parsed) || parsed < 0) {
        setError(getErrorPresentation('VALIDATION_ERROR', 'Enter a valid budget amount in rupees.'));
        return;
      }
      budgetPaise = Math.round(parsed * 100);
    }

    setSaving(true);
    try {
      const data = await client.request<{ updateProfile: User }>('UpdateProfile', {
        input: {
          name: name.trim() || undefined,
          diet,
          allergens,
          city: city.trim() || undefined,
          budgetPaise,
        },
      });
      setUserState(data.updateProfile);
      setSavedToast('Profile saved');
      setTimeout(() => setSavedToast(null), 2000);
    } catch (err) {
      if (err instanceof GraphQLClientError) {
        if (err.kind === 'unconfigured') {
          setError(getApiNotConfiguredPresentation());
        } else if (err.kind === 'offline') {
          setError(getOfflineErrorPresentation('write', 'You are offline. Saving profile preferences requires a live connection.'));
        } else {
          setError(getErrorPresentation(err.code, err.message));
        }
      } else {
        setError(getErrorPresentation('INTERNAL'));
      }
    } finally {
      setSaving(false);
    }
  };

  const addAddress = async () => {
    setError(null);
    if (!addrLabel.trim() || !addrLine1.trim()) {
      setError(getErrorPresentation('VALIDATION_ERROR', 'Enter both address label and street line.'));
      return;
    }
    try {
      await client.request<{ upsertAddress: Address }>('UpsertAddress', {
        input: {
          label: addrLabel.trim(),
          line1: addrLine1.trim(),
          city: city.trim() || 'Bengaluru',
          isDefault: addresses.length === 0,
        },
      });
      setAddrLabel('');
      setAddrLine1('');
      await loadAddresses();
    } catch (err) {
      if (err instanceof GraphQLClientError) {
        if (err.kind === 'unconfigured') {
          setError(getApiNotConfiguredPresentation());
        } else if (err.kind === 'offline') {
          setError(getOfflineErrorPresentation('write', 'You are offline. Adding an address requires a live connection.'));
        } else {
          setError(getErrorPresentation(err.code, err.message));
        }
      }
    }
  };

  const deleteAddress = async (id: string) => {
    try {
      await client.request('DeleteAddress', { id });
      await loadAddresses();
    } catch (err) {
      if (err instanceof GraphQLClientError) {
        if (err.kind === 'unconfigured') {
          setError(getApiNotConfiguredPresentation());
        } else if (err.kind === 'offline') {
          setError(getOfflineErrorPresentation('write', 'You are offline. Deleting an address requires a live connection.'));
        } else {
          setError(getErrorPresentation(err.code, err.message));
        }
      }
    }
  };

  const extraAllergens = allergens.filter((a) => !COMMON_ALLERGENS.includes(a));

  return (
    <ScrollView style={styles.container} contentContainerStyle={styles.content}>
      {error ? <ErrorBanner error={error} onDismiss={() => setError(null)} /> : null}
      {savedToast ? <Text style={styles.savedToast}>{savedToast}</Text> : null}

      <View style={styles.card}>
        <Text style={styles.cardTitle}>Account</Text>
        <Text style={styles.label}>Name</Text>
        <TextInput style={styles.input} value={name} onChangeText={setName} />

        <Text style={styles.label}>City</Text>
        <TextInput style={styles.input} value={city} onChangeText={setCity} />
      </View>

      <View style={styles.card}>
        <Text style={styles.cardTitle}>Diet Preference</Text>
        <View style={styles.chips}>
          {DIETS.map((option) => (
            <Pressable
              key={option}
              style={[styles.chip, diet === option && styles.chipActive]}
              onPress={() => setDiet(option)}
            >
              <Text style={[styles.chipText, diet === option && styles.chipTextActive]}>
                {formatDietLabel(option)}
              </Text>
            </Pressable>
          ))}
        </View>
        <Text style={styles.note}>
          Note: Jain is stricter than Veg — it excludes onion, garlic, and root vegetables in addition to meat and egg.
        </Text>
      </View>

      <View style={styles.card}>
        <Text style={styles.cardTitle}>Allergens</Text>
        <View style={styles.chips}>
          {COMMON_ALLERGENS.map((item) => (
            <Pressable
              key={item}
              style={[styles.chip, allergens.includes(item) && styles.chipDanger]}
              onPress={() => toggleAllergen(item)}
            >
              <Text style={[styles.chipText, allergens.includes(item) && styles.chipTextActive]}>{item}</Text>
            </Pressable>
          ))}
          {extraAllergens.map((item) => (
            <Pressable key={item} style={[styles.chip, styles.chipDanger]} onPress={() => toggleAllergen(item)}>
              <Text style={[styles.chipText, styles.chipTextActive]}>{item} x</Text>
            </Pressable>
          ))}
        </View>
        <View style={styles.inlineRow}>
          <TextInput
            style={[styles.input, styles.flex]}
            value={customAllergen}
            onChangeText={setCustomAllergen}
            placeholder="Add other allergen (e.g. sesame, fish)"
            placeholderTextColor={COLORS.textMuted}
            onSubmitEditing={addCustomAllergen}
          />
          <Pressable style={styles.smallBtn} onPress={addCustomAllergen}>
            <Text style={styles.smallBtnText}>Add</Text>
          </Pressable>
        </View>
        <Text style={styles.note}>
          When any allergen is set, dishes with unverified allergen status are also blocked for your safety.
        </Text>
      </View>

      <View style={styles.card}>
        <Text style={styles.cardTitle}>Budget</Text>
        <Text style={styles.label}>Max payable total (incl. packaging, delivery & 5% GST)</Text>
        <TextInput
          style={styles.input}
          value={budgetInr}
          onChangeText={setBudgetInr}
          keyboardType="numeric"
          placeholder="Optional amount in ₹ (e.g. 400)"
          placeholderTextColor={COLORS.textMuted}
        />
      </View>

      <Pressable style={[styles.primaryBtn, saving && styles.disabled]} disabled={saving} onPress={saveProfile}>
        {saving ? <ActivityIndicator color="#FFFFFF" /> : <Text style={styles.primaryBtnText}>Save Preferences</Text>}
      </Pressable>

      <View style={styles.card}>
        <Text style={styles.cardTitle}>Saved Addresses</Text>
        {addresses.map((addr) => (
          <View key={addr.id} style={styles.addrRow}>
            <View style={styles.flex}>
              <Text style={styles.label}>
                {addr.label}
                {addr.isDefault ? ' (Default)' : ''}
              </Text>
              <Text style={styles.meta}>
                {addr.line1}, {addr.city}
              </Text>
            </View>
            <Pressable style={styles.deleteBtn} onPress={() => deleteAddress(addr.id)}>
              <Text style={styles.deleteText}>Delete</Text>
            </Pressable>
          </View>
        ))}

        <Text style={styles.label}>Add Address</Text>
        <TextInput
          style={styles.input}
          value={addrLabel}
          onChangeText={setAddrLabel}
          placeholder="Label (e.g. Home, Office)"
          placeholderTextColor={COLORS.textMuted}
        />
        <TextInput
          style={styles.input}
          value={addrLine1}
          onChangeText={setAddrLine1}
          placeholder="Street address"
          placeholderTextColor={COLORS.textMuted}
        />
        <Pressable style={styles.secondaryBtn} onPress={addAddress}>
          <Text style={styles.secondaryBtnText}>Add Address</Text>
        </Pressable>
      </View>
    </ScrollView>
  );
}

const styles = StyleSheet.create({
  container: { flex: 1, backgroundColor: COLORS.bg },
  content: { padding: 14, gap: 12 },
  flex: { flex: 1 },
  savedToast: {
    backgroundColor: COLORS.successSoft,
    color: COLORS.success,
    fontWeight: '700',
    padding: 10,
    borderRadius: 8,
    textAlign: 'center',
  },
  card: {
    backgroundColor: COLORS.surface,
    borderRadius: 12,
    borderWidth: 1,
    borderColor: COLORS.border,
    padding: 14,
    gap: 8,
  },
  cardTitle: { fontSize: 16, fontWeight: '700', color: COLORS.text },
  label: { fontSize: 13, fontWeight: '600', color: COLORS.text },
  meta: { fontSize: 12, color: COLORS.textMuted },
  note: {
    fontSize: 12,
    color: COLORS.info,
    backgroundColor: COLORS.infoSoft,
    padding: 8,
    borderRadius: 8,
    lineHeight: 17,
  },
  input: {
    borderWidth: 1,
    borderColor: COLORS.border,
    borderRadius: 8,
    paddingHorizontal: 10,
    paddingVertical: 9,
    fontSize: 14,
    color: COLORS.text,
  },
  chips: { flexDirection: 'row', flexWrap: 'wrap', gap: 8 },
  chip: {
    paddingHorizontal: 12,
    paddingVertical: 7,
    borderRadius: 999,
    borderWidth: 1,
    borderColor: COLORS.border,
    backgroundColor: COLORS.surfaceMuted,
  },
  chipActive: { backgroundColor: COLORS.primary, borderColor: COLORS.primary },
  chipDanger: { backgroundColor: COLORS.danger, borderColor: COLORS.danger },
  chipText: { fontSize: 13, color: COLORS.text, fontWeight: '500' },
  chipTextActive: { color: '#FFFFFF', fontWeight: '700' },
  inlineRow: { flexDirection: 'row', gap: 8, alignItems: 'center' },
  smallBtn: { backgroundColor: COLORS.info, paddingHorizontal: 12, paddingVertical: 10, borderRadius: 8 },
  smallBtnText: { color: '#FFFFFF', fontWeight: '700', fontSize: 13 },
  primaryBtn: { backgroundColor: COLORS.primary, borderRadius: 10, paddingVertical: 14, alignItems: 'center' },
  primaryBtnText: { color: '#FFFFFF', fontWeight: '700', fontSize: 15 },
  secondaryBtn: { backgroundColor: COLORS.surfaceMuted, borderRadius: 8, paddingVertical: 10, alignItems: 'center' },
  secondaryBtnText: { color: COLORS.text, fontWeight: '700', fontSize: 13 },
  addrRow: {
    flexDirection: 'row',
    alignItems: 'center',
    borderBottomWidth: 1,
    borderBottomColor: COLORS.border,
    paddingBottom: 6,
    gap: 8,
  },
  deleteBtn: { backgroundColor: COLORS.dangerSoft, paddingHorizontal: 10, paddingVertical: 6, borderRadius: 6 },
  deleteText: { color: COLORS.danger, fontSize: 12, fontWeight: '700' },
  disabled: { opacity: 0.6 },
});

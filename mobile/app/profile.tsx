import React, { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  TextInput,
  View,
} from 'react-native';
import { useApp } from '../src/context/AppContext.tsx';
import { AppButton } from '../src/components/AppButton.tsx';
import { AppIcon } from '../src/components/AppIcon.tsx';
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
import { useThemeColors, type ThemeColors } from '../src/theme/colors.ts';
import { RADII, SHADOWS, SPACE, TYPOGRAPHY } from '../src/theme/tokens.ts';

const DIETS: Diet[] = ['VEG', 'JAIN', 'EGG', 'NONVEG'];
const COMMON_ALLERGENS = ['dairy', 'egg', 'gluten', 'peanut', 'shellfish', 'soy', 'tree_nut'];

function getDietAccent(colors: ThemeColors, option: Diet): { bg: string; border: string; fg: string } {
  switch (option) {
    case 'VEG':
      return { bg: colors.veg, border: colors.veg, fg: colors.textInverse };
    case 'JAIN':
      return { bg: colors.jain, border: colors.jain, fg: colors.textInverse };
    case 'EGG':
      return { bg: colors.egg, border: colors.egg, fg: colors.textInverse };
    case 'NONVEG':
      return { bg: colors.nonVeg, border: colors.nonVeg, fg: colors.textInverse };
  }
}

export default function ProfileScreen() {
  const { client, user, setUserState } = useApp();
  const colors = useThemeColors();
  const styles = useMemo(() => createStyles(colors), [colors]);

  const [name, setName] = useState(user?.name ?? '');
  const [diet, setDiet] = useState<Diet>(user?.diet ?? 'VEG');
  const [allergens, setAllergens] = useState<string[]>(user?.allergens ?? []);
  const [noKnownAllergies, setNoKnownAllergies] = useState<boolean>(
    user?.allergenProfileCompleted === true && (user?.allergens.length ?? 0) === 0,
  );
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
  const [allergenInlinePrompt, setAllergenInlinePrompt] = useState<string | null>(null);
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

  const selectNoKnownAllergies = () => {
    setNoKnownAllergies(true);
    setAllergens([]);
    setCustomAllergen('');
    setAllergenInlinePrompt(null);
  };

  const toggleAllergen = (token: string) => {
    setAllergenInlinePrompt(null);
    setAllergens((prev) => {
      const next = prev.includes(token) ? prev.filter((a) => a !== token) : [...prev, token];
      if (next.length > 0) {
        setNoKnownAllergies(false);
      }
      return next;
    });
  };

  const addCustomAllergen = () => {
    const cleaned = customAllergen.trim().toLowerCase();
    if (!cleaned) return;
    setAllergenInlinePrompt(null);
    setNoKnownAllergies(false);
    if (!allergens.includes(cleaned)) {
      setAllergens((prev) => [...prev, cleaned]);
    }
    setCustomAllergen('');
  };

  const profilePending = user?.allergenProfileCompleted === false;

  const saveProfile = async () => {
    setError(null);
    setSavedToast(null);
    setAllergenInlinePrompt(null);

    if (profilePending && allergens.length === 0 && !noKnownAllergies) {
      const msg = 'Select any allergens you avoid, or tap "No known allergies" to confirm your profile.';
      setAllergenInlinePrompt(msg);
      setError(getErrorPresentation('VALIDATION_ERROR', msg));
      return;
    }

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

    const explicitAllergens = noKnownAllergies ? [] : allergens;

    setSaving(true);
    try {
      const data = await client.request<{ updateProfile: User }>('UpdateProfile', {
        input: {
          name: name.trim() || undefined,
          diet,
          allergens: explicitAllergens,
          city: city.trim() || undefined,
          budgetPaise,
        },
      });
      setUserState(data.updateProfile);
      setAllergens(data.updateProfile.allergens);
      setNoKnownAllergies(data.updateProfile.allergens.length === 0);
      setSavedToast('Profile saved');
      setTimeout(() => setSavedToast(null), 2200);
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
    <ScrollView style={styles.container} contentContainerStyle={styles.content} keyboardShouldPersistTaps="handled">
      {profilePending ? (
        <View style={styles.warningBanner} accessibilityRole="alert">
          <AppIcon name="warning-outline" size={19} color={colors.warningText} />
          <View style={styles.flex}>
            <Text style={styles.warningBannerTitle}>Confirm your allergen profile before ordering</Text>
            <Text style={styles.warningBannerBody}>
              Choose any allergens below or tap “No known allergies”, then press Save Preferences.
            </Text>
          </View>
        </View>
      ) : null}

      {error ? <ErrorBanner error={error} onDismiss={() => setError(null)} /> : null}
      {savedToast ? (
        <View style={styles.savedToast}>
          <AppIcon name="checkmark-circle" size={16} color={colors.successText} />
          <Text style={styles.savedToastText}>{savedToast}</Text>
        </View>
      ) : null}

      <View style={styles.card}>
        <Text style={styles.cardTitle}>Account</Text>
        <Text style={styles.label}>Name</Text>
        <TextInput
          style={styles.input}
          value={name}
          onChangeText={setName}
          placeholder="Your name"
          placeholderTextColor={colors.textMuted}
        />

        <Text style={styles.label}>City</Text>
        <TextInput
          style={styles.input}
          value={city}
          onChangeText={setCity}
          placeholder="City"
          placeholderTextColor={colors.textMuted}
        />
      </View>

      <View style={styles.card}>
        <Text style={styles.cardTitle}>Diet Preference</Text>
        <View style={styles.chips}>
          {DIETS.map((option) => {
            const active = diet === option;
            const accent = getDietAccent(colors, option);
            return (
              <Pressable
                key={option}
                style={({ pressed }) => [
                  styles.chip,
                  active && { backgroundColor: accent.bg, borderColor: accent.border },
                  pressed && styles.pressed,
                ]}
                onPress={() => setDiet(option)}
              >
                <Text style={[styles.chipText, active && { color: accent.fg, fontWeight: '700' }]}>
                  {formatDietLabel(option)}
                </Text>
              </Pressable>
            );
          })}
        </View>
        <Text style={styles.note}>
          Note: Jain is stricter than Veg — it excludes onion, garlic, and root vegetables in addition to meat and egg.
        </Text>
      </View>

      <View style={styles.card}>
        <View style={styles.cardHeaderRow}>
          <Text style={styles.cardTitle}>Allergens</Text>
          <View style={[styles.statusBadge, profilePending ? styles.statusPending : styles.statusConfirmed]}>
            <AppIcon
              name={profilePending ? 'time-outline' : 'checkmark-circle-outline'}
              size={13}
              color={profilePending ? colors.warningText : colors.successText}
            />
            <Text style={[styles.statusBadgeText, profilePending ? styles.statusPendingText : styles.statusConfirmedText]}>
              {profilePending ? 'Pending confirmation' : 'Confirmed'}
            </Text>
          </View>
        </View>

        <Pressable
          style={({ pressed }) => [
            styles.noneChip,
            noKnownAllergies && styles.noneChipActive,
            pressed && styles.pressed,
          ]}
          onPress={selectNoKnownAllergies}
          accessibilityRole="checkbox"
          accessibilityState={{ checked: noKnownAllergies }}
        >
          <AppIcon
            name={noKnownAllergies ? 'checkmark-circle' : 'ellipse-outline'}
            size={18}
            color={noKnownAllergies ? colors.textInverse : colors.successText}
          />
          <Text style={[styles.noneChipText, noKnownAllergies && styles.noneChipTextActive]}>
            No known allergies
          </Text>
        </Pressable>

        <View style={styles.chips}>
          {COMMON_ALLERGENS.map((item) => {
            const selected = allergens.includes(item);
            return (
              <Pressable
                key={item}
                style={({ pressed }) => [
                  styles.chip,
                  selected && styles.chipDanger,
                  pressed && styles.pressed,
                ]}
                onPress={() => toggleAllergen(item)}
              >
                <Text style={[styles.chipText, selected && styles.chipTextActive]}>{item}</Text>
              </Pressable>
            );
          })}
          {extraAllergens.map((item) => (
            <Pressable
              key={item}
              style={({ pressed }) => [styles.chip, styles.chipDanger, pressed && styles.pressed]}
              onPress={() => toggleAllergen(item)}
            >
              <Text style={[styles.chipText, styles.chipTextActive]}>{item} ×</Text>
            </Pressable>
          ))}
        </View>

        {allergenInlinePrompt ? (
          <Text style={styles.inlinePrompt}>{allergenInlinePrompt}</Text>
        ) : null}

        <View style={styles.inlineRow}>
          <TextInput
            style={[styles.input, styles.flex]}
            value={customAllergen}
            onChangeText={setCustomAllergen}
            placeholder="Add other allergen (e.g. sesame, fish)"
            placeholderTextColor={colors.textMuted}
            onSubmitEditing={addCustomAllergen}
          />
          <AppButton label="Add" variant="secondary" size="sm" icon="add" onPress={addCustomAllergen} />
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
          placeholderTextColor={colors.textMuted}
        />
      </View>

      <AppButton
        label="Save Preferences"
        icon="checkmark-circle-outline"
        size="lg"
        loading={saving}
        onPress={saveProfile}
        fullWidth
      />

      <View style={styles.card}>
        <Text style={styles.cardTitle}>Saved Addresses</Text>
        {addresses.length === 0 ? (
          <Text style={styles.meta}>No saved addresses yet.</Text>
        ) : (
          addresses.map((addr, idx) => (
            <View
              key={addr.id}
              style={[styles.addrRow, idx === addresses.length - 1 && styles.addrRowLast]}
            >
              <View style={styles.flex}>
                <Text style={styles.label}>
                  {addr.label}
                  {addr.isDefault ? ' (Default)' : ''}
                </Text>
                <Text style={styles.meta}>
                  {addr.line1}, {addr.city}
                </Text>
              </View>
              <AppButton
                label="Delete"
                variant="ghost"
                size="sm"
                icon="trash-outline"
                onPress={() => deleteAddress(addr.id)}
              />
            </View>
          ))
        )}

        <Text style={styles.label}>Add Address</Text>
        <TextInput
          style={styles.input}
          value={addrLabel}
          onChangeText={setAddrLabel}
          placeholder="Label (e.g. Home, Office)"
          placeholderTextColor={colors.textMuted}
        />
        <TextInput
          style={styles.input}
          value={addrLine1}
          onChangeText={setAddrLine1}
          placeholder="Street address"
          placeholderTextColor={colors.textMuted}
        />
        <AppButton
          label="Add Address"
          variant="secondary"
          icon="location-outline"
          onPress={addAddress}
          fullWidth
        />
      </View>
    </ScrollView>
  );
}

function createStyles(colors: ThemeColors) {
  return StyleSheet.create({
    container: { flex: 1, backgroundColor: colors.bg },
    content: { padding: SPACE.lg, gap: SPACE.md, paddingBottom: SPACE.xxxl },
    flex: { flex: 1 },
    warningBanner: {
      flexDirection: 'row',
      alignItems: 'flex-start',
      gap: 10,
      backgroundColor: colors.warningSoft,
      borderColor: colors.warningBorder,
      borderWidth: 1,
      borderRadius: RADII.lg,
      padding: SPACE.md,
    },
    warningBannerTitle: { fontSize: 14, fontWeight: '700', color: colors.warningText },
    warningBannerBody: { fontSize: 12.5, lineHeight: 18, color: colors.text, marginTop: 2 },
    savedToast: {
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
    savedToastText: {
      color: colors.successText,
      fontWeight: '700',
      fontSize: 13,
    },
    card: {
      backgroundColor: colors.surface,
      borderRadius: RADII.lg,
      borderWidth: 1,
      borderColor: colors.border,
      padding: SPACE.lg,
      gap: 10,
      ...SHADOWS.card,
    },
    cardHeaderRow: { flexDirection: 'row', justifyContent: 'space-between', alignItems: 'center', gap: 8 },
    cardTitle: { ...TYPOGRAPHY.subheading, color: colors.text },
    statusBadge: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: 4,
      paddingHorizontal: 9,
      paddingVertical: 4,
      borderRadius: RADII.pill,
      borderWidth: 1,
    },
    statusPending: {
      backgroundColor: colors.warningSoft,
      borderColor: colors.warningBorder,
    },
    statusConfirmed: {
      backgroundColor: colors.successSoft,
      borderColor: colors.successBorder,
    },
    statusBadgeText: { fontSize: 11, fontWeight: '700' },
    statusPendingText: { color: colors.warningText },
    statusConfirmedText: { color: colors.successText },
    label: { ...TYPOGRAPHY.label, color: colors.text },
    meta: { fontSize: 12, color: colors.textMuted },
    note: {
      fontSize: 12,
      color: colors.infoText,
      backgroundColor: colors.infoSoft,
      borderWidth: 1,
      borderColor: colors.infoBorder,
      padding: 9,
      borderRadius: RADII.sm,
      lineHeight: 17,
    },
    inlinePrompt: {
      fontSize: 12.5,
      fontWeight: '600',
      color: colors.dangerText,
      backgroundColor: colors.dangerSoft,
      borderWidth: 1,
      borderColor: colors.dangerBorder,
      padding: 9,
      borderRadius: RADII.sm,
    },
    input: {
      borderWidth: 1,
      borderColor: colors.borderStrong,
      backgroundColor: colors.surfaceMuted,
      borderRadius: RADII.sm,
      paddingHorizontal: SPACE.md,
      paddingVertical: 10,
      fontSize: 14,
      color: colors.text,
    },
    noneChip: {
      flexDirection: 'row',
      alignItems: 'center',
      alignSelf: 'flex-start',
      gap: 6,
      paddingHorizontal: 13,
      paddingVertical: 9,
      borderRadius: RADII.pill,
      borderWidth: 1,
      borderColor: colors.successBorder,
      backgroundColor: colors.successSoft,
    },
    noneChipActive: {
      backgroundColor: colors.success,
      borderColor: colors.success,
    },
    noneChipText: {
      fontSize: 13,
      fontWeight: '700',
      color: colors.successText,
    },
    noneChipTextActive: {
      color: colors.textInverse,
    },
    chips: { flexDirection: 'row', flexWrap: 'wrap', gap: SPACE.sm },
    chip: {
      paddingHorizontal: 13,
      paddingVertical: 8,
      borderRadius: RADII.pill,
      borderWidth: 1,
      borderColor: colors.border,
      backgroundColor: colors.surfaceMuted,
    },
    chipDanger: { backgroundColor: colors.danger, borderColor: colors.danger },
    chipText: { fontSize: 13, color: colors.text, fontWeight: '500' },
    chipTextActive: { color: colors.textInverse, fontWeight: '700' },
    inlineRow: { flexDirection: 'row', gap: SPACE.sm, alignItems: 'center' },
    addrRow: {
      flexDirection: 'row',
      alignItems: 'center',
      borderBottomWidth: 1,
      borderBottomColor: colors.border,
      paddingBottom: 8,
      gap: SPACE.sm,
    },
    addrRowLast: {
      borderBottomWidth: 0,
      paddingBottom: 2,
    },
    pressed: { opacity: 0.85 },
  });
}

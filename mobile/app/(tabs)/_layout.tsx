import React, { memo, useMemo } from 'react';
import { Platform, StyleSheet, View } from 'react-native';
import { Tabs } from 'expo-router';
import { Ionicons } from '@expo/vector-icons';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import { useApp } from '../../src/context/AppContext.tsx';
import { AppIcon } from '../../src/components/AppIcon.tsx';
import { useThemeColors, type ThemeColors } from '../../src/theme/colors.ts';
import { RADII, SHADOWS, WEB_INTERACTIVE } from '../../src/theme/tokens.ts';

type TabIconName = React.ComponentProps<typeof Ionicons>['name'];

const TabIconPill = memo(function TabIconPill({
  name,
  focused,
  color,
  size,
  activeBg,
}: {
  name: TabIconName;
  focused: boolean;
  color: string;
  size: number;
  activeBg: string;
}) {
  return (
    <View style={[tabStyles.iconPill, focused && { backgroundColor: activeBg }]}>
      <AppIcon name={name} size={size || 23} color={color} />
    </View>
  );
});

export default function TabsLayout() {
  const { cart } = useApp();
  const colors = useThemeColors();
  const insets = useSafeAreaInsets();
  const styles = useMemo(() => createStyles(colors), [colors]);

  const itemCount = cart?.items.reduce((sum, item) => sum + item.quantity, 0) ?? 0;
  const bottomInset = Math.max(insets.bottom, Platform.OS === 'android' ? 10 : 8);
  const tabBarHeight = 58 + bottomInset;
  const badgeText = itemCount > 0 ? (itemCount > 99 ? '99+' : itemCount) : undefined;

  const screenOptions = useMemo(
    () => ({
      tabBarActiveTintColor: colors.primaryText,
      tabBarInactiveTintColor: colors.tabBarInactive,
      tabBarHideOnKeyboard: true,
      tabBarShowLabel: true,
      tabBarLabelStyle: styles.label,
      tabBarItemStyle: styles.item,
      tabBarStyle: [
        styles.tabBar,
        {
          height: tabBarHeight,
          paddingBottom: bottomInset,
        },
      ],
      tabBarBadgeStyle: styles.badge,
      headerStyle: { backgroundColor: colors.surface },
      headerTintColor: colors.text,
      headerTitleStyle: { fontWeight: '700' as const, fontSize: 18 },
      headerShadowVisible: false,
    }),
    [colors, styles, tabBarHeight, bottomInset],
  );

  return (
    <Tabs screenOptions={screenOptions}>
      <Tabs.Screen
        name="index"
        options={{
          title: 'Browse',
          tabBarLabel: 'Browse',
          tabBarIcon: ({ color, focused }) => (
            <TabIconPill
              name={focused ? 'restaurant' : 'restaurant-outline'}
              focused={focused}
              color={color}
              size={22}
              activeBg={colors.tabBarActiveBg}
            />
          ),
        }}
      />
      <Tabs.Screen
        name="chat"
        options={{
          title: 'Genie AI',
          tabBarLabel: 'Genie',
          tabBarIcon: ({ color, focused }) => (
            <TabIconPill
              name={focused ? 'chatbubble-ellipses' : 'chatbubble-ellipses-outline'}
              focused={focused}
              color={color}
              size={22}
              activeBg={colors.tabBarActiveBg}
            />
          ),
        }}
      />
      <Tabs.Screen
        name="cart"
        options={{
          title: 'Cart',
          tabBarLabel: 'Cart',
          tabBarBadge: badgeText,
          tabBarIcon: ({ color, focused }) => (
            <TabIconPill
              name={focused ? 'cart' : 'cart-outline'}
              focused={focused}
              color={color}
              size={23}
              activeBg={colors.tabBarActiveBg}
            />
          ),
        }}
      />
      <Tabs.Screen
        name="settings"
        options={{
          title: 'Settings',
          tabBarLabel: 'Settings',
          tabBarIcon: ({ color, focused }) => (
            <TabIconPill
              name={focused ? 'settings' : 'settings-outline'}
              focused={focused}
              color={color}
              size={22}
              activeBg={colors.tabBarActiveBg}
            />
          ),
        }}
      />
    </Tabs>
  );
}

const tabStyles = StyleSheet.create({
  iconPill: {
    width: 48,
    height: 30,
    borderRadius: RADII.pill,
    alignItems: 'center',
    justifyContent: 'center',
    ...WEB_INTERACTIVE,
  },
});

function createStyles(colors: ThemeColors) {
  return StyleSheet.create({
    tabBar: {
      backgroundColor: colors.tabBarBg,
      borderTopWidth: 1,
      borderTopColor: colors.tabBarBorder,
      paddingTop: 6,
      ...SHADOWS.tabBar,
    },
    item: {
      paddingVertical: 2,
    },
    label: {
      fontSize: 11.5,
      fontWeight: '700',
      marginTop: 2,
    },
    badge: {
      backgroundColor: colors.tabBarBadgeBg,
      color: colors.tabBarBadgeText,
      fontSize: 10.5,
      fontWeight: '800',
      minWidth: 18,
      height: 18,
      lineHeight: 16,
      borderRadius: 9,
    },
  });
}

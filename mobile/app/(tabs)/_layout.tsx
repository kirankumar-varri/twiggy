import React from 'react';
import { Tabs } from 'expo-router';
import { useApp } from '../../src/context/AppContext.tsx';
import { COLORS } from '../../src/theme/colors.ts';

export default function TabsLayout() {
  const { cart } = useApp();
  const itemCount = cart?.items.reduce((sum, item) => sum + item.quantity, 0) ?? 0;

  return (
    <Tabs
      screenOptions={{
        tabBarActiveTintColor: COLORS.primary,
        tabBarInactiveTintColor: COLORS.textMuted,
        tabBarStyle: {
          backgroundColor: COLORS.surface,
          borderTopColor: COLORS.border,
        },
        headerStyle: { backgroundColor: COLORS.surface },
        headerTintColor: COLORS.text,
      }}
    >
      <Tabs.Screen
        name="index"
        options={{
          title: 'Browse',
        }}
      />
      <Tabs.Screen
        name="chat"
        options={{
          title: 'AI Chat',
        }}
      />
      <Tabs.Screen
        name="cart"
        options={{
          title: itemCount > 0 ? `Cart (${itemCount})` : 'Cart',
        }}
      />
      <Tabs.Screen
        name="settings"
        options={{
          title: 'Settings',
        }}
      />
    </Tabs>
  );
}

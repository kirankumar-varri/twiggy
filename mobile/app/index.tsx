import React, { useMemo } from 'react';
import { ActivityIndicator, StyleSheet, View } from 'react-native';
import { Redirect } from 'expo-router';
import { useApp } from '../src/context/AppContext.tsx';
import { useThemeColors, type ThemeColors } from '../src/theme/colors.ts';

export default function IndexRoute() {
  const { isAuthenticated, isBootstrapping, bootstrapError } = useApp();
  const colors = useThemeColors();
  const styles = useMemo(() => createStyles(colors), [colors]);

  if (isBootstrapping || bootstrapError) {
    return (
      <View style={styles.container}>
        <ActivityIndicator size="large" color={colors.primaryText} />
      </View>
    );
  }

  return <Redirect href={isAuthenticated ? '/(tabs)' : '/(auth)/login'} />;
}

function createStyles(colors: ThemeColors) {
  return StyleSheet.create({
    container: {
      flex: 1,
      justifyContent: 'center',
      alignItems: 'center',
      backgroundColor: colors.bg,
    },
  });
}

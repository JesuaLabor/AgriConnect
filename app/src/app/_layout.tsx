import { Stack } from 'expo-router';
import { StatusBar } from 'expo-status-bar';
import { ThemeProvider, useTheme } from '@/theme/ThemeContext';
import { AuthProvider, useAuth } from '@/auth/AuthContext';
import { ActivityIndicator, Text, View } from 'react-native';
import { Button } from '@/components/ui';

function Shell() {
  const { dark, t } = useTheme();
  const { phase, user, retry, signOut } = useAuth();
  const bg = String(t.colorBg);
  if (phase === 'loading') return <View style={{ flex: 1, justifyContent: 'center', backgroundColor: bg }}><ActivityIndicator accessibilityLabel="Loading" /></View>;
  if (phase === 'reconnecting') {
    return (
      <View style={{ flex: 1, justifyContent: 'center', padding: 24, gap: 12, backgroundColor: bg }}>
        <Text accessibilityRole="header" style={{ fontSize: 22, fontWeight: '800', color: String(t.colorText) }}>Reconnecting…</Text>
        <Text style={{ color: String(t.colorTextSecondary) }}>You are still signed in. We could not reach the server yet.</Text>
        <Button label="Try again" onPress={retry} />
        <Button label="Sign in again instead" kind="secondary" onPress={() => void signOut()} />
      </View>
    );
  }
  const farmer = user?.role === 'farmer';
  return (
    <>
      <StatusBar style={dark ? 'light' : 'dark'} />
      <Stack screenOptions={{ headerShown: false, contentStyle: { backgroundColor: bg } }}>
        <Stack.Protected guard={phase === 'signedOut'}><Stack.Screen name="sign-in" /></Stack.Protected>
        <Stack.Protected guard={phase === 'signedIn' && farmer}><Stack.Screen name="index" /><Stack.Screen name="farm" /></Stack.Protected>
        <Stack.Protected guard={phase === 'signedIn' && !farmer}><Stack.Screen name="not-yet" /></Stack.Protected>
      </Stack>
    </>
  );
}

export default function RootLayout() {
  return <ThemeProvider><AuthProvider><Shell /></AuthProvider></ThemeProvider>;
}

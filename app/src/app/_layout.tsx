import { Stack } from 'expo-router';
import { StatusBar } from 'expo-status-bar';
import { ThemeProvider, useTheme } from '@/theme/ThemeContext';

function Shell() {
  const { dark, t } = useTheme();
  return (
    <>
      <StatusBar style={dark ? 'light' : 'dark'} />
      <Stack screenOptions={{ headerShown: false, contentStyle: { backgroundColor: String(t.colorBg) } }} />
    </>
  );
}

export default function RootLayout() {
  return <ThemeProvider><Shell /></ThemeProvider>;
}

import { Text, View } from 'react-native';
import { useTheme } from '@/theme/ThemeContext';

// Placeholder: proves the shared design tokens reach the app. The real screens replace it (see the plan).
export default function Home() {
  const { t, dark } = useTheme();
  return (
    <View style={{ flex: 1, alignItems: 'center', justifyContent: 'center', backgroundColor: String(t.colorBg), padding: 24 }}>
      <Text accessibilityRole="header" style={{ fontSize: 28, fontWeight: '800', color: String(t.colorPrimary) }}>AgriConnect</Text>
      <Text style={{ marginTop: 8, color: String(t.colorTextSecondary) }}>{dark ? 'Dark' : 'Light'} theme from the web design tokens</Text>
    </View>
  );
}

import { Text, View } from 'react-native';
import { useTheme } from '@/theme/ThemeContext';
import { useAuth } from '@/auth/AuthContext';
import { Button } from '@/components/ui';

// The app is being built screen by screen: for now only farmers have a screen (their farms). Everyone else is told so, and can sign out.
export default function NotYet() {
  const { t } = useTheme();
  const { signOut } = useAuth();
  return (
    <View style={{ flex: 1, justifyContent: 'center', padding: 24, gap: 12 }}>
      <Text accessibilityRole="header" style={{ fontSize: 22, fontWeight: '800', color: String(t.colorText) }}>Not available in the app yet</Text>
      <Text style={{ color: String(t.colorTextSecondary) }}>This part of AgriConnect is still on the website. Please use the website for now.</Text>
      <Button label="Sign out" kind="secondary" onPress={() => void signOut()} />
    </View>
  );
}

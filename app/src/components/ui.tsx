import React from 'react';
import { ActivityIndicator, Pressable, Text, TextInput, View, type TextInputProps } from 'react-native';
import { useTheme } from '@/theme/ThemeContext';

// 44 px minimum targets; every control has a visible label (accessibilityLabel = the visible text).
export function Button({ label, onPress, kind = 'primary', busy, disabled }: { label: string; onPress: () => void; kind?: 'primary' | 'secondary' | 'danger'; busy?: boolean; disabled?: boolean }) {
  const { t } = useTheme();
  const bg = kind === 'primary' ? t.colorPrimary : kind === 'danger' ? t.colorDanger : t.colorSurface;
  const fg = kind === 'secondary' ? t.colorText : t.colorTextInverse;
  const off = disabled || busy;
  return (
    <Pressable accessibilityRole="button" accessibilityLabel={label} accessibilityState={{ disabled: !!off, busy: !!busy }} disabled={off} onPress={onPress}
      style={{ minHeight: 48, borderRadius: 12, paddingHorizontal: 16, alignItems: 'center', justifyContent: 'center', backgroundColor: String(bg), borderWidth: kind === 'secondary' ? 1 : 0, borderColor: String(t.colorBorder), opacity: off ? 0.55 : 1 }}>
      {busy ? <ActivityIndicator color={String(fg)} /> : <Text style={{ color: String(fg), fontWeight: '700', fontSize: 16 }}>{label}</Text>}
    </Pressable>
  );
}

export function Field({ label, error, ...p }: TextInputProps & { label: string; error?: string }) {
  const { t } = useTheme();
  return (
    <View style={{ gap: 6 }}>
      <Text style={{ color: String(t.colorText), fontWeight: '600' }}>{label}</Text>
      <TextInput accessibilityLabel={label} placeholderTextColor={String(t.colorTextMuted)} {...p}
        style={{ minHeight: 48, borderRadius: 10, borderWidth: 1, borderColor: String(error ? t.colorError : t.colorBorder), paddingHorizontal: 12, color: String(t.colorText), backgroundColor: String(t.colorSurface), fontSize: 16 }} />
      {error ? <Text accessibilityLiveRegion="polite" style={{ color: String(t.colorError) }}>{error}</Text> : null}
    </View>
  );
}

export function Notice({ text, tone = 'error' }: { text: string; tone?: 'error' | 'info' }) {
  const { t } = useTheme();
  return (
    <View accessibilityRole="alert" style={{ padding: 12, borderRadius: 10, backgroundColor: String(tone === 'error' ? t.colorErrorBg : t.colorLightGreen), borderWidth: 1, borderColor: String(tone === 'error' ? t.colorErrorBorder : t.colorBorder) }}>
      <Text style={{ color: String(tone === 'error' ? t.colorError : t.colorText) }}>{text}</Text>
    </View>
  );
}

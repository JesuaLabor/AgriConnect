import { useState } from 'react';
import { KeyboardAvoidingView, Platform, ScrollView, Text, View } from 'react-native';
import { useTheme } from '@/theme/ThemeContext';
import { useAuth } from '@/auth/AuthContext';
import { errorText } from '@/api/client';
import { Button, Field, Notice } from '@/components/ui';

export default function SignIn() {
  const { t } = useTheme();
  const { signIn, verifyCode } = useAuth();
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [challenge, setChallenge] = useState('');
  const [code, setCode] = useState('');
  const [recovery, setRecovery] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [info, setInfo] = useState('');

  const run = async (fn: () => Promise<void>) => {
    setBusy(true); setError(''); setInfo('');
    try { await fn(); } catch (e) { setError(errorText(e, 'We could not sign you in.')); } finally { setBusy(false); }
  };
  const submit = () => run(async () => {
    const r = await signIn(email, password);
    if (typeof r === 'object') setChallenge(r.mfa);
    else if (r === 'enrollment') setInfo('Your account needs two-step sign-in. Set it up on the AgriConnect website first, then sign in here.');
  });

  return (
    <KeyboardAvoidingView style={{ flex: 1 }} behavior={Platform.OS === 'ios' ? 'padding' : undefined}>
      <ScrollView contentContainerStyle={{ flexGrow: 1, justifyContent: 'center', padding: 24, gap: 14 }} keyboardShouldPersistTaps="handled">
        <Text accessibilityRole="header" style={{ fontSize: 28, fontWeight: '800', color: String(t.colorPrimary) }}>AgriConnect</Text>
        <Text style={{ color: String(t.colorTextSecondary) }}>{challenge ? (recovery ? 'Enter one of your recovery codes.' : 'Enter the 6-digit code from your authenticator app.') : 'Sign in to mark and manage your farms.'}</Text>
        {error ? <Notice text={error} /> : null}
        {info ? <Notice text={info} tone="info" /> : null}
        {challenge ? (
          <View style={{ gap: 14 }}>
            <Field label={recovery ? 'Recovery code' : 'Code'} value={code} onChangeText={setCode} keyboardType={recovery ? 'default' : 'number-pad'} autoCapitalize="none" autoCorrect={false} autoComplete="one-time-code" />
            <Button label="Verify" busy={busy} disabled={!code.trim()} onPress={() => void run(() => verifyCode(challenge, code, recovery))} />
            <Button label={recovery ? 'Use my authenticator code' : 'Use a recovery code'} kind="secondary" onPress={() => { setRecovery(!recovery); setCode(''); }} />
            <Button label="Start over" kind="secondary" onPress={() => { setChallenge(''); setCode(''); setPassword(''); setError(''); }} />
          </View>
        ) : (
          <View style={{ gap: 14 }}>
            <Field label="Email" value={email} onChangeText={setEmail} keyboardType="email-address" autoCapitalize="none" autoCorrect={false} autoComplete="email" />
            <Field label="Password" value={password} onChangeText={setPassword} secureTextEntry autoCapitalize="none" autoComplete="current-password" />
            <Button label="Sign in" busy={busy} disabled={!email.trim() || !password} onPress={() => void submit()} />
          </View>
        )}
      </ScrollView>
    </KeyboardAvoidingView>
  );
}

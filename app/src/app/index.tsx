import { useCallback, useState } from 'react';
import { Alert, FlatList, RefreshControl, Text, View } from 'react-native';
import { router, useFocusEffect } from 'expo-router';
import type { Farm } from '@agri/shared/types/farm';
import { STATUS_LABEL, farmActions } from '@agri/shared/utils/farmUtils';
import { useTheme } from '@/theme/ThemeContext';
import { useAuth } from '@/auth/AuthContext';
import { errorText, farmsApi } from '@/api/client';
import { Button, Notice } from '@/components/ui';

const TONE = { draft: 'colorTextSecondary', submitted: 'colorInfo', verified: 'colorSuccess', rejected: 'colorWarning' } as const;

export default function Farms() {
  const { t } = useTheme();
  const { signOut } = useAuth();
  const [farms, setFarms] = useState<Farm[] | null>(null);
  const [error, setError] = useState('');
  const [busyId, setBusyId] = useState('');
  const [refreshing, setRefreshing] = useState(false);

  const load = useCallback(async () => {
    setError('');
    try { setFarms(await farmsApi.list()); } catch (e) { setError(errorText(e)); setFarms((f) => f ?? []); }
  }, []);
  useFocusEffect(useCallback(() => { void load(); }, [load]));

  const remove = (f: Farm) => Alert.alert('Delete this farm?', f.name, [
    { text: 'Cancel', style: 'cancel' },
    { text: 'Delete', style: 'destructive', onPress: async () => { setBusyId(f.id); try { await farmsApi.remove(f.id); await load(); } catch (e) { setError(errorText(e)); } finally { setBusyId(''); } } },
  ]);

  return (
    <View style={{ flex: 1, paddingTop: 48 }}>
      <View style={{ paddingHorizontal: 16, gap: 10, paddingBottom: 8 }}>
        <Text accessibilityRole="header" style={{ fontSize: 26, fontWeight: '800', color: String(t.colorText) }}>My Farms</Text>
        <Text style={{ color: String(t.colorTextSecondary) }}>Mark your farm on the map and send it to your municipality to be verified.</Text>
        <Button label="Mark a farm" onPress={() => router.push('/farm')} />
        {error ? <Notice text={error} /> : null}
      </View>
      <FlatList
        data={farms ?? []}
        keyExtractor={(f) => f.id}
        refreshControl={<RefreshControl refreshing={refreshing} onRefresh={async () => { setRefreshing(true); await load(); setRefreshing(false); }} />}
        contentContainerStyle={{ padding: 16, gap: 12 }}
        ListEmptyComponent={farms ? <Text style={{ color: String(t.colorTextSecondary) }}>You have not marked a farm yet.</Text> : <Text style={{ color: String(t.colorTextSecondary) }}>Loading…</Text>}
        ListFooterComponent={<View style={{ paddingTop: 12 }}><Button label="Sign out" kind="secondary" onPress={() => void signOut()} /></View>}
        renderItem={({ item: f }) => {
          const a = farmActions(f);
          return (
            <View style={{ padding: 14, gap: 8, borderRadius: 14, borderWidth: 1, borderColor: String(t.colorBorder), backgroundColor: String(t.colorSurface) }}>
              <Text style={{ fontSize: 18, fontWeight: '700', color: String(t.colorText) }}>{f.name}</Text>
              <Text style={{ fontWeight: '700', color: String(t[TONE[f.status]]) }}>{STATUS_LABEL[f.status]}</Text>
              <Text style={{ color: String(t.colorTextSecondary) }}>{f.areaHa.toFixed(2)} ha{f.crops?.length ? ` · ${f.crops.join(', ')}` : ''}</Text>
              {f.status === 'rejected' && f.decisionNote ? <Notice text={`Sent back: ${f.decisionNote}`} /> : null}
              {a.edit ? <Button label={`Edit ${f.name}`} kind="secondary" onPress={() => router.push({ pathname: '/farm', params: { id: f.id } })} /> : null}
              {a.remove ? <Button label={`Delete ${f.name}`} kind="danger" busy={busyId === f.id} onPress={() => remove(f)} /> : null}
            </View>
          );
        }}
      />
    </View>
  );
}

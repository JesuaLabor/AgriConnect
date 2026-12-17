import { useEffect, useMemo, useState } from 'react';
import { ScrollView, Switch, Text, View } from 'react-native';
import { router, useLocalSearchParams } from 'expo-router';
import type { Farm } from '@agri/shared/types/farm';
import { checkOutline, roughAreaHa, type Corner } from '@agri/shared/utils/fieldGeometry';
import { parseCrops, textProblem } from '@agri/shared/utils/farmUtils';
import { useTheme } from '@/theme/ThemeContext';
import { errorText, farmsApi } from '@/api/client';
import { Button, Field, Notice } from '@/components/ui';
import { FarmMap } from '@/components/FarmMap';
import { addCorner, moveCorner, undoCorner } from '@/map/bridge';

const AGREE = "I agree that my municipality's team may see this farm's outline and check it.";

export default function FarmEditor() {
  const { t } = useTheme();
  const { id } = useLocalSearchParams<{ id?: string }>();
  const [farm, setFarm] = useState<Farm | null>(null);
  const [loading, setLoading] = useState(!!id);
  const [name, setName] = useState('');
  const [cropsText, setCropsText] = useState('');
  const [ring, setRing] = useState<Corner[]>([]);
  const [agreed, setAgreed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  useEffect(() => {
    if (!id) return;
    farmsApi.list().then((all) => {
      const f = all.find((x) => x.id === id);
      if (f) { setFarm(f); setName(f.name); setCropsText((f.crops ?? []).join(', ')); setRing(f.ring as Corner[]); }
      else setError('This farm was not found.');
    }).catch((e) => setError(errorText(e))).finally(() => setLoading(false));
  }, [id]);

  const outline = useMemo(() => checkOutline(ring), [ring]);
  const area = outline.ok ? outline.areaHa : roughAreaHa(ring);
  const problem = textProblem(name, cropsText) || (outline.ok ? '' : outline.error);
  const payload = () => ({ name: name.trim(), ring, crops: parseCrops(cropsText) });

  const save = async (send: boolean) => {
    setBusy(true); setError('');
    try {
      const saved = farm ? await farmsApi.update(farm.id, payload()) : await farmsApi.create(payload());
      if (send) await farmsApi.submit(saved.id);
      router.back();
    } catch (e) { setError(errorText(e)); } finally { setBusy(false); }
  };

  if (loading) return <View style={{ flex: 1, justifyContent: 'center', alignItems: 'center' }}><Text>Loading…</Text></View>;
  const canSend = !farm || farm.status === 'draft' || farm.status === 'rejected';
  return (
    <ScrollView contentContainerStyle={{ padding: 16, paddingTop: 48, gap: 14 }} keyboardShouldPersistTaps="handled">
      <Text accessibilityRole="header" style={{ fontSize: 24, fontWeight: '800', color: String(t.colorText) }}>{farm ? 'Edit farm' : 'Mark a farm'}</Text>
      {error ? <Notice text={error} /> : null}
      <Field label="Farm name" value={name} onChangeText={setName} maxLength={80} />
      <Field label="Crops (separate with commas)" value={cropsText} onChangeText={setCropsText} autoCapitalize="sentences" />
      <Text style={{ color: String(t.colorTextSecondary) }}>Tap the map to place each corner of your farm; drag a numbered pin to move it. Place at least 3 corners.</Text>
      <FarmMap ring={ring} editable onEvent={(e) => {
        if (e.t === 'tap') setRing((r) => addCorner(r, e.lon, e.lat));
        else if (e.t === 'move') setRing((r) => moveCorner(r, e.i, e.lon, e.lat));
        else if (e.t === 'budget') setError('The map picture limit for this visit was reached. Close and reopen the screen to load more.');
      }} />
      <Text accessibilityLiveRegion="polite" style={{ fontWeight: '700', color: String(outline.ok ? t.colorSuccess : t.colorTextSecondary) }}>
        {ring.length} corners{ring.length >= 3 ? ` · about ${area.toFixed(2)} ha` : ''}
      </Text>
      {ring.length >= 3 && !outline.ok ? <Notice text={outline.error[0].toUpperCase() + outline.error.slice(1)} /> : null}
      <View style={{ flexDirection: 'row', gap: 10 }}>
        <View style={{ flex: 1 }}><Button label="Undo last corner" kind="secondary" disabled={!ring.length} onPress={() => setRing(undoCorner)} /></View>
        <View style={{ flex: 1 }}><Button label="Clear all" kind="secondary" disabled={!ring.length} onPress={() => setRing([])} /></View>
      </View>
      {canSend ? (
        <View style={{ flexDirection: 'row', alignItems: 'center', gap: 10 }}>
          <Switch accessibilityLabel={AGREE} value={agreed} onValueChange={setAgreed} />
          <Text style={{ flex: 1, color: String(t.colorText) }}>{AGREE}</Text>
        </View>
      ) : null}
      <Button label="Save" busy={busy} disabled={!!problem} onPress={() => void save(false)} />
      {canSend ? <Button label="Save and send for checking" busy={busy} disabled={!!problem || !agreed} onPress={() => void save(true)} /> : null}
      {problem && ring.length >= 3 ? <Text style={{ color: String(t.colorTextSecondary) }}>{problem[0].toUpperCase() + problem.slice(1)}</Text> : null}
      <Button label="Cancel" kind="secondary" onPress={() => router.back()} />
    </ScrollView>
  );
}

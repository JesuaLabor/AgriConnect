import React, { useCallback, useEffect, useState } from 'react';
import { priceWatchApi } from '../../api/priceWatch';
import { useToast } from '../../contexts/ToastContext';
import { usePlaceLists } from '../../hooks/usePlaceLists';
import type { Crop } from '../../types/crop';
import type { PriceWatch, WatchDirection } from '../../types/priceWatch';
import { MAX_WATCHES, WATCH_THRESHOLDS } from '../../types/priceWatch';
import { formatDate } from '../../utils/formatDate';
import { CropGlyph } from '../CropPicker';
import { Icon } from '../Icon';
import { FormField, Modal } from '../tenant/TenantUi';

const apiError = (e: any, fallback: string): string => e?.response?.data?.error || fallback;
const DIRECTIONS: { value: WatchDirection; label: string }[] = [
  { value: 'any', label: 'Up or down' },
  { value: 'up', label: 'Only when it rises' },
  { value: 'down', label: 'Only when it falls' },
];
const directionLabel = (d: WatchDirection): string => DIRECTIONS.find((x) => x.value === d)?.label ?? d;

/** Follow a crop, or change an alert: how big a move and in which direction. */
const WatchDialog: React.FC<{
  crop?: Crop;
  watch?: PriceWatch;
  region?: string;
  onClose: () => void;
  onSaved: () => void;
}> = ({ crop, watch, region, onClose, onSaved }) => {
  const { success } = useToast();
  const regions = usePlaceLists().regions;
  const [pct, setPct] = useState(watch?.thresholdPct ?? 10);
  const [direction, setDirection] = useState<WatchDirection>(watch?.direction ?? 'any');
  const [unit, setUnit] = useState(crop?.defaultUnit ?? watch?.unit ?? 'kg');
  const [where, setWhere] = useState(region || regions[0]);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');
  const name = watch?.cropName ?? crop?.name ?? 'this crop';

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setProblem('');
    try {
      if (watch) await priceWatchApi.update(watch.id, { thresholdPct: pct, direction });
      else await priceWatchApi.follow({ cropId: crop!.id, unit, region: where, thresholdPct: pct, direction });
      success(watch ? 'Alert updated' : 'Following', `${name}: you will be told when the price moves ${pct}% or more.`);
      onSaved();
      onClose();
    } catch (err: any) {
      setProblem(apiError(err, 'Could not save the alert.'));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      title={watch ? `Change alert for ${name}` : `Follow ${name}`}
      subtitle="You get a notification when the regional price moves by at least this much since your last alert."
      onClose={onClose}
      width={460}
      footer={(requestClose) => (
        <>
          <button type="button" className="btn btn-secondary" onClick={requestClose}>Cancel</button>
          <button type="submit" form="watch-form" className="btn btn-primary" disabled={busy}>{busy ? 'Saving…' : watch ? 'Save' : 'Follow'}</button>
        </>
      )}
    >
      <form id="watch-form" onSubmit={submit} noValidate>
        <FormField label="Tell me when the price moves by" htmlFor="pw-pct" required>
          <select id="pw-pct" className="form-input" value={pct} onChange={(e) => setPct(Number(e.target.value))}>
            {WATCH_THRESHOLDS.map((t) => <option key={t} value={t}>{t}% or more</option>)}
          </select>
        </FormField>
        <FormField label="Direction" htmlFor="pw-dir">
          <select id="pw-dir" className="form-input" value={direction} onChange={(e) => setDirection(e.target.value as WatchDirection)}>
            {DIRECTIONS.map((d) => <option key={d.value} value={d.value}>{d.label}</option>)}
          </select>
        </FormField>
        {!watch && crop && (
          <>
            <FormField label="Price per" htmlFor="pw-unit">
              <select id="pw-unit" className="form-input" value={unit} onChange={(e) => setUnit(e.target.value)}>
                {crop.units.map((u) => <option key={u} value={u}>{u}</option>)}
              </select>
            </FormField>
            <FormField label="Region" htmlFor="pw-region">
              <select id="pw-region" className="form-input" value={where} onChange={(e) => setWhere(e.target.value)}>
                {regions.map((r) => <option key={r} value={r}>{r}</option>)}
              </select>
            </FormField>
          </>
        )}
        {problem && <div role="alert" style={{ padding: '10px 12px', borderRadius: 10, background: '#FEF2F2', color: '#991B1B', fontSize: 13, fontWeight: 600 }}>{problem}</div>}
      </form>
    </Modal>
  );
};

/**
 * "Price alerts" card on the price page for farmers, buyers and suppliers: follow the crop on screen, see and change
 * the crops already followed. Alerts arrive in the notification bell.
 */
export const PriceAlertsCard: React.FC<{ crop?: Crop; region?: string }> = ({ crop, region }) => {
  const { success, error: toastError } = useToast();
  const [watches, setWatches] = useState<PriceWatch[] | null>(null);
  const [dialog, setDialog] = useState<{ crop?: Crop; watch?: PriceWatch } | null>(null);

  const load = useCallback(async () => {
    try {
      setWatches(await priceWatchApi.list());
    } catch {
      setWatches([]); // the card is optional: prices still work without it
    }
  }, []);
  useEffect(() => { load(); }, [load]);

  const following = crop && watches?.find((w) => w.cropId === crop.id && w.region === (region ?? w.region));
  const unfollow = async (w: PriceWatch) => {
    try {
      await priceWatchApi.unfollow(w.id);
      success('Unfollowed', `You will no longer get alerts for ${w.cropName}.`);
      load();
    } catch (e) {
      toastError('Could not unfollow', apiError(e, 'Please try again.'));
    }
  };

  return (
    <div className="card" style={{ padding: '20px 22px', borderRadius: 18, border: '1.5px solid var(--color-border, #E2E8F0)', marginBottom: 20 }}>
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12, flexWrap: 'wrap', marginBottom: 10 }}>
        <div>
          <h2 style={{ fontSize: 17, fontWeight: 800, margin: 0 }}><Icon name="bell" /> Price alerts</h2>
          <p style={{ fontSize: 13, color: 'var(--color-text-secondary, #64748B)', margin: '4px 0 0 0' }}>Follow a crop and get a notification when its price in your region moves.</p>
        </div>
        {crop && (
          <button type="button" className="btn btn-primary" data-guide="price-follow" disabled={!!following || (watches?.length ?? 0) >= MAX_WATCHES} onClick={() => setDialog({ crop })}>
            {following ? `Following ${crop.name}` : `Follow ${crop.name}`}
          </button>
        )}
      </div>
      {watches === null ? (
        <p role="status" style={{ margin: 0, fontSize: 13 }}>Loading…</p>
      ) : watches.length === 0 ? (
        <p style={{ margin: 0, fontSize: 13, color: 'var(--color-text-secondary, #64748B)' }}>You are not following any crop yet.</p>
      ) : (
        <ul style={{ listStyle: 'none', margin: 0, padding: 0, display: 'grid', gap: 8 }}>
          {watches.map((w) => (
            <li key={w.id} style={{ display: 'flex', alignItems: 'center', gap: 12, flexWrap: 'wrap', padding: '10px 12px', border: '1px solid var(--color-border, #E2E8F0)', borderRadius: 12 }}>
              <span style={{ fontSize: 20 }}><CropGlyph crop={{ emoji: w.cropEmoji }} /></span>
              <div style={{ flex: '1 1 220px', minWidth: 0 }}>
                <strong>{w.cropName}</strong> <span style={{ color: 'var(--color-text-secondary, #64748B)', fontSize: 12 }}>per {w.unit} · {w.region}</span>
                <div style={{ fontSize: 12, color: 'var(--color-text-secondary, #64748B)', marginTop: 2 }}>
                  Alert at {w.thresholdPct}% · {directionLabel(w.direction)}
                  {w.currentPrice !== undefined && <> · now ₱{w.currentPrice.toFixed(2)}</>}
                  {w.baselinePrice !== undefined && <> · since ₱{w.baselinePrice.toFixed(2)}</>}
                  {w.lastAlertAt && <> · last alert {formatDate(w.lastAlertAt)}</>}
                </div>
              </div>
              <button type="button" className="btn btn-secondary" style={{ padding: '5px 10px', fontSize: 12 }} onClick={() => setDialog({ watch: w })} aria-label={`Change alert for ${w.cropName}`}>Change</button>
              <button type="button" className="btn btn-secondary" style={{ padding: '5px 10px', fontSize: 12 }} onClick={() => unfollow(w)} aria-label={`Unfollow ${w.cropName}`}>Unfollow</button>
            </li>
          ))}
        </ul>
      )}
      {dialog && <WatchDialog crop={dialog.crop} watch={dialog.watch} region={region} onClose={() => setDialog(null)} onSaved={load} />}
    </div>
  );
};

import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { priceApi } from '../../api/price';
import { useToast } from '../../contexts/ToastContext';
import type { Crop } from '../../types/crop';
import type { BulkPriceItem, BulkPriceResult, MarketPrice } from '../../types/price';
import { localToday } from '../../utils/formatDate';
import { CropPicker } from '../CropPicker';
import { Icon } from '../Icon';
import { FormField, Modal } from '../tenant/TenantUi';

const MAX_ROWS = 50;

interface Row {
  key: number;
  cropId: string;
  unit: string;
  price: string;
  status?: 'saved' | 'error' | 'confirm';
  message?: string;
  reasons?: ('outlier' | 'duplicate')[];
  confirmed?: boolean; // the recorder accepted the warning; sent with the next save
}

interface Header { date: string; market: string; source: string }
interface Draft { header: Header; rows: Row[] }

const blank = (key: number): Row => ({ key, cropId: '', unit: 'kg', price: '' });
// A row with a price is data to save; a row with only a crop is a template line that stays unpriced (not an error).
const isFilled = (r: Row): boolean => r.price.trim() !== '';
const isUsed = (r: Row): boolean => r.cropId !== '' || r.price.trim() !== '';

/** The draft of an unsaved survey, kept in this browser so a closed tab or a lost connection does not erase it. */
const draftKey = (userId?: string): string => `agriconnect_bulk_prices_${userId ?? 'anon'}`;
const readDraft = (userId?: string): Draft | null => {
  try {
    const raw = localStorage.getItem(draftKey(userId));
    return raw ? (JSON.parse(raw) as Draft) : null;
  } catch {
    return null; // storage blocked or the draft is corrupt: start empty
  }
};
const writeDraft = (userId: string | undefined, draft: Draft | null) => {
  try {
    if (draft) localStorage.setItem(draftKey(userId), JSON.stringify(draft));
    else localStorage.removeItem(draftKey(userId));
  } catch {
    /* the draft is a convenience */
  }
};

/**
 * Record a market survey in one table: the date, market and source are shared, each row is a crop and its price.
 * Rows are saved, rejected or asked to be confirmed one by one, so one typo never blocks the other rows.
 */
export const BulkPriceEntry: React.FC<{
  crops: Crop[];
  region?: string;
  tenantId?: string;
  userId?: string;
  defaultMarket: string;
  defaultSource: string;
  records: MarketPrice[];
  onClose: () => void;
  onSaved: () => void;
}> = ({ crops, region, tenantId, userId, defaultMarket, defaultSource, records, onClose, onSaved }) => {
  const { success, error: toastError } = useToast();
  const nextKey = useRef(1);
  const draft = useMemo(() => readDraft(userId), [userId]);
  const [header, setHeader] = useState<Header>(draft?.header ?? { date: localToday(), market: defaultMarket, source: defaultSource });
  const [rows, setRows] = useState<Row[]>(() => {
    const restored = draft?.rows?.filter((r) => r.status !== 'saved') ?? [];
    restored.forEach((r) => { nextKey.current = Math.max(nextKey.current, r.key + 1); r.status = undefined; r.message = undefined; r.reasons = undefined; r.confirmed = false; });
    return restored.length > 0 ? restored : [blank(nextKey.current++)];
  });
  const [restored, setRestored] = useState(() => (draft?.rows?.some(isUsed) ?? false));
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');
  const focusRow = useRef<number | null>(null);
  const cropById = useMemo(() => new Map(crops.map((c) => [c.id, c])), [crops]);

  const filled = rows.filter(isFilled);
  const unsaved = filled.filter((r) => r.status !== 'saved');
  const needAttention = rows.filter((r) => r.status === 'error' || (r.status === 'confirm' && !r.confirmed)).length;
  const sendable = unsaved.filter((r) => !(r.status === 'confirm' && !r.confirmed)).length;
  const savedCount = rows.filter((r) => r.status === 'saved').length;

  // Keep the draft in step with the table (saved rows are not part of it).
  useEffect(() => {
    writeDraft(userId, rows.some((r) => isUsed(r) && r.status !== 'saved') ? { header, rows: rows.filter((r) => r.status !== 'saved') } : null);
  }, [header, rows, userId]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    if (focusRow.current !== null) {
      document.getElementById(`bulk-price-${focusRow.current}`)?.focus();
      focusRow.current = null;
    }
  });

  const patch = useCallback((key: number, p: Partial<Row>) => {
    setRows((rs) => rs.map((r) => (r.key === key ? { ...r, ...p } : r)));
  }, []);

  // Changing what a flagged row says clears its warning: it has to be judged again.
  const edit = (key: number, p: Partial<Row>) => patch(key, { ...p, status: undefined, message: undefined, reasons: undefined, confirmed: false });

  const addRow = (focus = true): number => {
    const key = nextKey.current++;
    setRows((rs) => (rs.length >= MAX_ROWS ? rs : [...rs, blank(key)]));
    if (focus) focusRow.current = key;
    return key;
  };

  const removeRow = (key: number) => setRows((rs) => (rs.length === 1 ? [blank(nextKey.current++)] : rs.filter((r) => r.key !== key)));

  // The crops this municipality recorded most recently, so a daily survey only needs the new prices typed in.
  const startFromLast = () => {
    const mine = records.filter((r) => r.cropId && (!tenantId || r.tenantId === tenantId) && cropById.has(r.cropId));
    mine.sort((a, b) => b.recordedAt.localeCompare(a.recordedAt));
    const have = new Set(rows.map((r) => r.cropId));
    const picked: Row[] = [];
    for (const r of mine) {
      const crop = cropById.get(r.cropId!)!;
      if (have.has(crop.id) || picked.length + rows.filter(isUsed).length >= MAX_ROWS) continue;
      have.add(crop.id);
      picked.push({ key: nextKey.current++, cropId: crop.id, unit: crop.units.includes(r.unit) ? r.unit : crop.defaultUnit, price: '' });
    }
    if (picked.length === 0) {
      toastError('Nothing to copy', 'Your municipality has no earlier prices for the crops in the catalog.');
      return;
    }
    setRows((rs) => [...rs.filter(isUsed), ...picked]);
    focusRow.current = picked[0].key;
  };

  const apply = (sent: Row[], results: BulkPriceResult[]) => {
    const byKey = new Map<number, BulkPriceResult>();
    results.forEach((res) => byKey.set(sent[res.index].key, res));
    setRows((rs) => rs.map((r) => {
      const res = byKey.get(r.key);
      if (!res) return r;
      if (res.status === 'saved') return { ...r, status: 'saved', message: undefined, reasons: undefined, confirmed: false };
      return { ...r, status: res.status, message: res.error, reasons: res.reasons, confirmed: false };
    }));
  };

  const save = async () => {
    setProblem('');
    if (!header.market.trim()) return setProblem('Enter the market or trading post.');
    // Rows with a crop but no usable price are reported here; the rest go to the server.
    const local = new Map<number, string>();
    const toSend = rows.filter((r) => isFilled(r) && r.status !== 'saved' && !(r.status === 'confirm' && !r.confirmed));
    const items: BulkPriceItem[] = [];
    const sent: Row[] = [];
    for (const r of toSend) {
      const n = Number(r.price);
      if (!r.cropId) local.set(r.key, 'Choose a crop.');
      else if (!(n > 0)) local.set(r.key, 'Enter a price greater than zero.');
      else {
        sent.push(r);
        items.push({ cropId: r.cropId, unit: r.unit, price: n, confirmOutlier: !!r.confirmed && !!r.reasons?.includes('outlier'), confirmDuplicate: !!r.confirmed && !!r.reasons?.includes('duplicate') });
      }
    }
    if (local.size > 0) setRows((rs) => rs.map((r) => (local.has(r.key) ? { ...r, status: 'error', message: local.get(r.key) } : r)));
    if (items.length === 0) {
      if (local.size === 0) setProblem(needAttention > 0 ? 'Confirm or fix the highlighted rows first.' : 'Add at least one crop with a price.');
      return;
    }
    setBusy(true);
    try {
      const results = await priceApi.createBulk({ recordedAt: header.date, marketLocation: header.market.trim(), source: header.source.trim(), items });
      apply(sent, results);
      const ok = results.filter((r) => r.status === 'saved').length;
      if (ok > 0) onSaved();
      const remaining = results.length - ok + local.size;
      if (remaining === 0 && !rows.some((r) => isFilled(r) && r.status !== 'saved' && !sent.includes(r))) {
        success('Survey saved', `${ok} price${ok === 1 ? '' : 's'} recorded.`);
        writeDraft(userId, null);
        onClose();
      } else if (ok > 0) {
        success('Some prices saved', `${ok} saved. Fix or confirm the rest and save again.`);
      }
    } catch (err: any) {
      setProblem(err?.response?.data?.error || 'Could not save the survey. Your table is kept; try again.');
    } finally {
      setBusy(false);
    }
  };

  const onPriceKey = (e: React.KeyboardEvent, index: number) => {
    if (e.key !== 'Enter') return;
    e.preventDefault(); // Enter moves down the column instead of submitting
    if (index + 1 < rows.length) focusRow.current = rows[index + 1].key;
    else if (rows.length < MAX_ROWS) focusRow.current = addRow(false);
    setRows((rs) => [...rs]); // re-render so the focus effect runs
  };

  const dirty = unsaved.length > 0;

  return (
    <Modal
      title="Record many prices"
      subtitle="One market, one day: enter each crop's price and save them together."
      onClose={onClose}
      confirmClose={dirty && !busy}
      width={960}
      footer={(requestClose) => (
        <>
          <span style={{ marginRight: 'auto', fontSize: 13, color: 'var(--color-text-secondary, #64748B)' }} role="status">
            {savedCount > 0 && `${savedCount} saved`}{savedCount > 0 && needAttention > 0 && ' · '}{needAttention > 0 && `${needAttention} need${needAttention === 1 ? 's' : ''} attention`}
          </span>
          <button type="button" className="btn btn-secondary" onClick={requestClose}>{savedCount > 0 && !dirty ? 'Close' : 'Cancel'}</button>
          <button type="button" className="btn btn-primary" onClick={save} disabled={busy || unsaved.length === 0}>
            {busy ? 'Saving…' : sendable > 0 ? `Save ${sendable} price${sendable === 1 ? '' : 's'}` : 'Save prices'}
          </button>
        </>
      )}
    >
      <style>{`
        .bp-head { display: grid; grid-template-columns: 170px 1fr 1fr; gap: 12px; }
        .bp-table { width: 100%; border-collapse: collapse; }
        .bp-table th { text-align: left; font-size: 11px; font-weight: 700; text-transform: uppercase; letter-spacing: 0.4px; color: var(--color-text-secondary, #64748B); padding: 6px 8px; border-bottom: 1.5px solid var(--color-border, #E2E8F0); }
        .bp-table td { padding: 8px; vertical-align: top; border-bottom: 1px solid var(--color-border, #F1F5F9); }
        .bp-table .form-input { min-height: 40px; padding: 8px 10px; font-size: 14px; }
        .bp-row-saved { background: rgba(22,163,74,0.10); }
        .bp-row-error { background: rgba(220,38,38,0.08); }
        .bp-row-confirm { background: rgba(245,158,11,0.12); }
        .bp-msg { font-size: 12px; margin-top: 4px; }
        @media (max-width: 760px) {
          .bp-head { grid-template-columns: 1fr; }
          .bp-table thead { display: none; }
          .bp-table, .bp-table tbody, .bp-table tr, .bp-table td { display: block; width: 100%; }
          .bp-table tr { border: 1px solid var(--color-border, #E2E8F0); border-radius: 12px; margin-bottom: 10px; padding: 4px 0; }
          .bp-table td { border: none; padding: 5px 12px; }
          .bp-table td[data-label]::before { content: attr(data-label); display: block; margin-bottom: 4px; font-size: 11px; font-weight: 700; text-transform: uppercase; letter-spacing: 0.4px; color: var(--color-text-secondary, #64748B); }
          .bp-table td:empty { display: none; }
        }
      `}</style>

      {restored && (
        <div role="note" style={{ marginBottom: 12, padding: '8px 12px', borderRadius: 10, background: 'rgba(100,116,139,0.12)', fontSize: 13, display: 'flex', gap: 10, alignItems: 'center', flexWrap: 'wrap' }}>
          <span>Your unsaved survey from last time was restored.</span>
          <button type="button" className="btn btn-secondary" style={{ padding: '3px 10px', fontSize: 12 }} onClick={() => { setRows([blank(nextKey.current++)]); setRestored(false); writeDraft(userId, null); }}>Start over</button>
        </div>
      )}

      <div className="bp-head">
        <FormField label="Date" htmlFor="bp-date" required>
          <input id="bp-date" className="form-input" type="date" max={localToday()} value={header.date} onChange={(e) => setHeader({ ...header, date: e.target.value })} />
        </FormField>
        <FormField label="Market / trading post" htmlFor="bp-market" required>
          <input id="bp-market" className="form-input" value={header.market} maxLength={120} onChange={(e) => setHeader({ ...header, market: e.target.value })} />
        </FormField>
        <FormField label="Data source" htmlFor="bp-source">
          <input id="bp-source" className="form-input" value={header.source} maxLength={120} onChange={(e) => setHeader({ ...header, source: e.target.value })} />
        </FormField>
      </div>

      <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', margin: '4px 0 10px 0' }}>
        <button type="button" className="btn btn-secondary" onClick={startFromLast} style={{ padding: '6px 12px', fontSize: 13 }}><Icon name="refresh" /> Start from my last survey</button>
        <button type="button" className="btn btn-secondary" onClick={() => addRow()} disabled={rows.length >= MAX_ROWS} style={{ padding: '6px 12px', fontSize: 13 }}>Add a crop</button>
      </div>

      <table className="bp-table">
        <thead><tr><th style={{ width: '38%' }}>Crop</th><th style={{ width: 130 }}>Price (₱)</th><th style={{ width: 110 }}>Unit</th><th>Status</th><th style={{ width: 44 }}><span style={{ position: 'absolute', width: 1, height: 1, overflow: 'hidden', clip: 'rect(0 0 0 0)' }}>Remove</span></th></tr></thead>
        <tbody>
          {rows.map((r, i) => {
            const crop = cropById.get(r.cropId);
            const locked = r.status === 'saved';
            return (
              <tr key={r.key} className={r.status ? `bp-row-${r.status}` : undefined}>
                <td data-label="Crop">
                  <CropPicker id={`bulk-crop-${r.key}`} crops={crops} value={r.cropId} disabled={locked || busy} onChange={(c) => edit(r.key, { cropId: c.id, unit: c.defaultUnit })} />
                </td>
                <td data-label="Price (₱)">
                  <input
                    id={`bulk-price-${r.key}`} className="form-input" type="number" step="0.01" min="0.01" inputMode="decimal" aria-label={`Price for row ${i + 1}`}
                    value={r.price} disabled={locked || busy} onChange={(e) => edit(r.key, { price: e.target.value })} onKeyDown={(e) => onPriceKey(e, i)}
                  />
                </td>
                <td data-label="Unit">
                  <select className="form-input" aria-label={`Unit for row ${i + 1}`} value={r.unit} disabled={locked || busy || !crop} onChange={(e) => edit(r.key, { unit: e.target.value })}>
                    {(crop?.units ?? [r.unit]).map((u) => <option key={u} value={u}>{u}</option>)}
                  </select>
                </td>
                <td>
                  {r.status === 'saved' && <span style={{ color: '#166534', fontWeight: 700, fontSize: 13 }}><Icon name="approved" /> Saved</span>}
                  {r.status === 'error' && <div className="bp-msg" role="alert" style={{ color: '#991B1B', fontWeight: 600 }}>{r.message}</div>}
                  {r.status === 'confirm' && (
                    <div className="bp-msg" role="alert" style={{ color: '#92400E' }}>
                      <div style={{ fontWeight: 600 }}><Icon name="warning" /> {r.message}</div>
                      {r.confirmed ? (
                        <div style={{ marginTop: 4, fontWeight: 700 }}>Confirmed. It will be saved with the others.</div>
                      ) : (
                        <button type="button" className="btn btn-secondary" style={{ marginTop: 6, padding: '4px 10px', fontSize: 12 }} onClick={() => patch(r.key, { confirmed: true })}>Save anyway</button>
                      )}
                    </div>
                  )}
                </td>
                <td>
                  <button type="button" className="btn btn-secondary" aria-label={`Remove row ${i + 1}`} disabled={locked || busy} onClick={() => removeRow(r.key)} style={{ padding: '6px 8px', minHeight: 'unset' }}><Icon name="trash" /></button>
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>

      {problem && <div role="alert" style={{ marginTop: 12, padding: '10px 12px', borderRadius: 10, background: '#FEF2F2', color: '#991B1B', fontSize: 13, fontWeight: 600 }}>{problem}</div>}
      {region && <p style={{ margin: '12px 0 0 0', fontSize: 12, color: 'var(--color-text-secondary, #64748B)' }}>Prices are recorded under your municipality in {region}. A price far from the usual one, or a crop already recorded for this day and market, asks you to confirm first.</p>}
    </Modal>
  );
};

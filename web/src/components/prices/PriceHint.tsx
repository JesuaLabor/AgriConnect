import React, { useEffect, useState } from 'react';
import { priceApi } from '../../api/price';
import type { OutlierInfo } from '../../api/price';
import type { PriceReference } from '../../types/price';
import { Icon } from '../Icon';

const peso = (n: number): string => `₱${n.toFixed(2)}`;

/**
 * Shows the usual price of a crop in the recorder's region under the price field, and an amber warning when the typed
 * price is outside the normal band. The server enforces the same rule when the price is saved.
 */
export const PriceHint: React.FC<{ cropId?: string; unit: string; region?: string; price: number }> = ({ cropId, unit, region, price }) => {
  const [ref, setRef] = useState<PriceReference | null>(null);

  useEffect(() => {
    setRef(null);
    if (!cropId || !unit || !region) return;
    let live = true;
    priceApi.reference(cropId, unit, region).then((r) => live && setRef(r)).catch(() => undefined); // a hint: the page works without it
    return () => { live = false; };
  }, [cropId, unit, region]);

  if (!cropId || !ref) return null;
  if (!ref.enough) {
    return <div style={{ fontSize: 12, color: 'var(--color-text-secondary, #64748B)', marginTop: -6, marginBottom: 12 }}>Not enough recent prices in your region to compare yet.</div>;
  }
  const far = price > 0 && (price > ref.high || price < ref.low);
  return (
    <div role="status" aria-live="polite" style={{ marginTop: -6, marginBottom: 12, fontSize: 12, color: far ? '#92400E' : 'var(--color-text-secondary, #64748B)', fontWeight: far ? 700 : 500 }}>
      {far && <Icon name="warning" />} Usual price in your region: {peso(ref.median)} per {unit} ({ref.count} records, last {ref.windowDays} days).
      {far && <> {peso(price)} is far from it; you will be asked to confirm.</>}
    </div>
  );
};

/** Asks the recorder to confirm a price the server flagged as far from the usual one. */
export const OutlierConfirm: React.FC<{ info: OutlierInfo; busy?: boolean; onConfirm: () => void; onChange: () => void }> = ({ info, busy, onConfirm, onChange }) => (
  <div role="alert" style={{ marginBottom: 12, padding: '12px', borderRadius: 10, background: '#FFFBEB', border: '1px solid #FDE68A', color: '#92400E', fontSize: 13 }}>
    <div style={{ fontWeight: 700, marginBottom: 8 }}><Icon name="warning" /> {info.message}</div>
    <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
      <button type="button" className="btn btn-secondary" onClick={onChange} style={{ padding: '6px 12px', fontSize: 12 }}>Change the price</button>
      <button type="button" className="btn btn-primary" onClick={onConfirm} disabled={busy} style={{ padding: '6px 12px', fontSize: 12 }}>{busy ? 'Saving…' : 'Save anyway'}</button>
    </div>
  </div>
);

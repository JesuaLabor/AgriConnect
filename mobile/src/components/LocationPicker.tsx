import React, { useCallback, useEffect, useState } from 'react';
import { placeChildren, namesOf } from '../api/location';
import type { Place } from '../api/location';
import { Icon } from './Icon';

interface Props {
  region: string;
  province: string;
  municipality: string;
  barangay: string;
  onChange: (names: { region: string; province: string; municipality: string; barangay: string }, code: string) => void;
  disabled?: boolean;
}

const fold = (s: string): string => s.normalize('NFD').replace(/[̀-ͯ]/g, '').toLowerCase().trim();
const isCity = (p: Place): boolean => p.level === 'city' || p.level === 'municipality';

/**
 * Picks a place from the Philippine Standard Geographic Code in a bottom sheet that drills down from the region to the
 * barangay, with search at every step. The chosen place is reported by names and by its PSGC code.
 */
export const LocationPicker: React.FC<Props> = ({ region, province, municipality, barangay, onChange, disabled }) => {
  const [open, setOpen] = useState(false);
  const [trail, setTrail] = useState<Place[]>([]);
  const [options, setOptions] = useState<Place[] | null>(null);
  const [failed, setFailed] = useState(false);
  const [query, setQuery] = useState('');

  const load = useCallback(async (parent: string) => {
    setOptions(null);
    setFailed(false);
    try {
      setOptions(await placeChildren(parent));
    } catch {
      setFailed(true);
    }
  }, []);

  useEffect(() => {
    if (open) load(trail.length > 0 ? trail[trail.length - 1].code : '');
  }, [open, trail, load]);

  const choose = (item: Place) => {
    setQuery('');
    if (item.hasChildren && item.level !== 'barangay') {
      setTrail([...trail, item]);
      return;
    }
    onChange(namesOf([...trail, item]), item.code);
    setOpen(false);
    setTrail([]);
  };

  const shown = (options ?? []).filter((o) => !query.trim() || fold(o.name).includes(fold(query)));
  const summary = [barangay, municipality, province, region].filter(Boolean);
  const heading = trail.length === 0 ? 'Choose your region' : trail[trail.length - 1].name;

  return (
    <>
      <button type="button" className="input" disabled={disabled} onClick={() => { setTrail([]); setQuery(''); setOpen(true); }} aria-haspopup="dialog" style={{ textAlign: 'left', display: 'flex', alignItems: 'center', gap: 10 }}>
        <Icon name="location" />
        <span style={{ flex: 1, minWidth: 0 }}>
          {summary.length > 0 ? (
            <>
              <strong>{[barangay, municipality].filter(Boolean).join(', ')}</strong>
              <span style={{ display: 'block', fontSize: 12, color: 'var(--color-text-muted)' }}>{[province, region].filter(Boolean).join(', ')}</span>
            </>
          ) : (
            <span style={{ color: 'var(--color-text-muted)' }}>Select region, city or municipality, barangay</span>
          )}
        </span>
        <span aria-hidden="true">›</span>
      </button>

      {open && (
        <div className="modal-backdrop" onClick={() => setOpen(false)}>
          <div className="modal-sheet" role="dialog" aria-modal="true" aria-label="Choose your place" onClick={(e) => e.stopPropagation()}>
            <div className="modal-header">
              {trail.length > 0 ? (
                <button type="button" className="modal-close" onClick={() => { setTrail(trail.slice(0, -1)); setQuery(''); }} aria-label="Back">‹</button>
              ) : <span style={{ width: 24 }} />}
              <div className="modal-title" style={{ flex: 1, textAlign: 'center', fontSize: 16 }}>{heading}</div>
              <button type="button" className="modal-close" onClick={() => setOpen(false)} aria-label="Close"><Icon name="close" /></button>
            </div>
            <input className="input" type="search" placeholder="Search…" aria-label="Search places" value={query} onChange={(e) => setQuery(e.target.value)} autoFocus />
            <div role="listbox" aria-label="Places" style={{ marginTop: 10, maxHeight: '52dvh', overflowY: 'auto' }}>
              {failed ? (
                <div role="alert" style={{ padding: 16, textAlign: 'center', fontSize: 13 }}>
                  Could not load the list. Check your connection.{' '}
                  <button type="button" className="btn-ghost" onClick={() => load(trail.length > 0 ? trail[trail.length - 1].code : '')}>Try again</button>
                </div>
              ) : options === null ? (
                <div role="status" style={{ padding: 16, textAlign: 'center', fontSize: 13 }}>Loading…</div>
              ) : shown.length === 0 ? (
                <div style={{ padding: 16, textAlign: 'center', fontSize: 13, color: 'var(--color-text-muted)' }}>{query ? 'No match.' : 'Nothing is listed here.'}</div>
              ) : (
                shown.map((item) => {
                  const final = !item.hasChildren || item.level === 'barangay';
                  const selected = (isCity(item) && item.name === municipality) || (item.level === 'barangay' && item.name === barangay) || (item.level === 'region' && item.name === region);
                  return (
                    <button type="button" key={item.code} role="option" aria-selected={selected} onClick={() => choose(item)}
                      style={{ display: 'flex', width: '100%', justifyContent: 'space-between', alignItems: 'center', padding: '13px 4px', border: 'none', borderBottom: '1px solid var(--color-border)', background: 'transparent', fontSize: 15, textAlign: 'left', color: 'inherit', fontWeight: selected ? 800 : 500 }}>
                      <span>{item.name}</span>
                      <span aria-hidden="true" style={{ color: 'var(--color-text-muted)' }}>{final ? (selected ? '✓' : '') : '›'}</span>
                    </button>
                  );
                })
              )}
            </div>
          </div>
        </div>
      )}
    </>
  );
};

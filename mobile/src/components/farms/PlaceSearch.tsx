// Copy of web/src/components/field/PlaceSearch.tsx (phone styling).
import { useRef, useState } from 'react';
import { Icon } from '../Icon';
import { placeSearchUrl } from './mapConfig';

export interface FoundPlace { name: string; where: string; lng: number; lat: number; bbox?: [number, number, number, number] }

interface Props { onPick: (p: FoundPlace) => void; disabled?: boolean }

interface Feature {
  properties?: { name?: string; place_formatted?: string; bbox?: number[]; coordinates?: { longitude?: number; latitude?: number } };
}

const isBox = (b: unknown): b is [number, number, number, number] => Array.isArray(b) && b.length === 4 && b.every((n) => Number.isFinite(n));

/** "Find a place": asks only when the farmer submits (never while typing). Hidden when the map has no token. */
export function PlaceSearch({ onPick, disabled }: Props) {
  const [text, setText] = useState('');
  const [found, setFound] = useState<FoundPlace[]>([]);
  const [msg, setMsg] = useState('');
  const [busy, setBusy] = useState(false);
  const abort = useRef<AbortController | null>(null);
  if (placeSearchUrl('x') === null) return null;

  const search = async (e: React.FormEvent) => {
    e.preventDefault();
    const q = text.trim();
    if (q.length < 3) { setMsg('Type at least 3 letters, for example a barangay or town name.'); setFound([]); return; }
    abort.current?.abort();
    const ctl = (abort.current = new AbortController());
    setBusy(true); setMsg(''); setFound([]);
    try {
      const res = await fetch(placeSearchUrl(q.slice(0, 100))!, { signal: ctl.signal });
      if (!res.ok) throw new Error('search failed');
      const data = (await res.json()) as { features?: Feature[] };
      const list: FoundPlace[] = [];
      for (const f of data.features ?? []) {
        const c = f.properties?.coordinates;
        if (!f.properties?.name || !Number.isFinite(c?.longitude) || !Number.isFinite(c?.latitude)) continue;
        list.push({ name: f.properties.name, where: f.properties.place_formatted ?? '', lng: c!.longitude!, lat: c!.latitude!, bbox: isBox(f.properties.bbox) ? f.properties.bbox : undefined });
      }
      setFound(list);
      if (list.length === 0) setMsg('No place found. Try the town name, or move the map by hand.');
    } catch (err) {
      if ((err as Error).name !== 'AbortError') setMsg('The place search is not available right now. You can still move the map by hand.');
    } finally {
      if (abort.current === ctl) setBusy(false);
    }
  };

  return (
    <div className="pf-search">
      <form onSubmit={(e) => void search(e)} role="search" className="pf-sform">
        <label htmlFor="fr-place" className="label">Find a place</label>
        <input id="fr-place" type="search" className="input" maxLength={100} value={text} disabled={disabled}
          placeholder="Barangay or town, for example Maramag" onChange={(e) => setText(e.target.value)} autoComplete="off" />
        <button type="submit" className="btn btn-secondary" disabled={disabled || busy}><Icon name="search" /> Search</button>
      </form>
      {msg && <p className="pf-meta" role="status">{msg}</p>}
      {found.length > 0 && (
        <ul className="pf-hits" aria-label="Places found">
          {found.map((p) => (
            <li key={`${p.lng},${p.lat}`}>
              <button type="button" className="pf-hit" onClick={() => { onPick(p); setFound([]); setMsg(''); }}>
                <strong>{p.name}</strong> <span>{p.where}</span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

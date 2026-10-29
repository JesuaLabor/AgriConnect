import React, { useCallback, useEffect, useRef, useState } from 'react';
import { locationApi, namesOf } from '../api/location';
import type { Place } from '../api/location';
import { Icon } from './Icon';

interface LocationSelectorProps {
  region: string;
  province: string;
  municipality: string;
  barangay: string;
  /** The place's names, from the PSGC (a level that does not apply, such as the province of a city in Metro Manila, is empty). */
  onChange: (region: string, province: string, municipality: string, barangay: string) => void;
  /** The PSGC code of the most specific place chosen; send it to the server, which fills every level from it. */
  onCodeChange?: (code: string) => void;
  disabled?: boolean;
  /** Stop at the city or municipality (a municipality's team is not tied to a barangay). */
  excludeBarangay?: boolean;
}

const fold = (s: string): string => s.normalize('NFD').replace(/[̀-ͯ]/g, '').toLowerCase().trim();

const isCity = (p: Place): boolean => p.level === 'city' || p.level === 'municipality';

const levelWord = (places: Place[]): string => {
  const levels = new Set(places.map((p) => (isCity(p) ? 'city' : p.level)));
  if (levels.has('region')) return 'region';
  if (levels.has('barangay') && levels.size === 1) return 'barangay';
  if (levels.has('submunicipality')) return 'district';
  if (levels.has('province')) return 'province, city or municipality';
  return 'city or municipality';
};

/**
 * Chooses a place from the Philippine Standard Geographic Code: one dropdown that drills down from the region to the
 * barangay, with search at every step. The levels come from the API as they are needed, so any shape works (a region
 * with provinces, Metro Manila with its cities, a city with districts). The chosen place is reported by names and by
 * its PSGC code.
 */
export const LocationSelector: React.FC<LocationSelectorProps> = ({
  region, province, municipality, barangay, onChange, onCodeChange, disabled = false, excludeBarangay = false,
}) => {
  const [isOpen, setIsOpen] = useState(false);
  const [trail, setTrail] = useState<Place[]>([]);
  const [options, setOptions] = useState<Place[] | null>(null);
  const [failed, setFailed] = useState(false);
  const [query, setQuery] = useState('');
  const rootRef = useRef<HTMLDivElement>(null);
  const searchRef = useRef<HTMLInputElement>(null);
  const seq = useRef(0);

  const isComplete = Boolean(region && municipality && (excludeBarangay || barangay));

  const load = useCallback(async (parent: string) => {
    const mine = ++seq.current;
    setOptions(null);
    setFailed(false);
    try {
      const kids = await locationApi.children(parent);
      if (mine === seq.current) setOptions(kids);
    } catch {
      if (mine === seq.current) setFailed(true);
    }
  }, []);

  const open = () => {
    if (disabled) return;
    setTrail([]);
    setQuery('');
    setIsOpen(true);
    load('');
  };

  const close = () => setIsOpen(false);

  useEffect(() => {
    if (!isOpen) return;
    const away = (e: MouseEvent | TouchEvent) => {
      if (rootRef.current && !rootRef.current.contains(e.target as Node)) close();
    };
    document.addEventListener('mousedown', away);
    document.addEventListener('touchstart', away);
    return () => {
      document.removeEventListener('mousedown', away);
      document.removeEventListener('touchstart', away);
    };
  }, [isOpen]);

  useEffect(() => {
    if (!isOpen) return;
    const t = setTimeout(() => searchRef.current?.focus(), 50);
    return () => clearTimeout(t);
  }, [isOpen, trail.length]);

  const choose = (item: Place) => {
    const final = !item.hasChildren || item.level === 'barangay' || (excludeBarangay && isCity(item));
    setQuery('');
    if (!final) {
      setTrail([...trail, item]);
      load(item.code);
      return;
    }
    const names = namesOf([...trail, item]);
    onChange(names.region, names.province, names.municipality, excludeBarangay ? '' : names.barangay);
    onCodeChange?.(item.code);
    close();
  };

  const back = () => {
    const next = trail.slice(0, -1);
    setTrail(next);
    setQuery('');
    load(next.length > 0 ? next[next.length - 1].code : '');
  };

  const shown = (options ?? []).filter((o) => !query.trim() || fold(o.name).includes(fold(query)));
  const parentName = trail.length > 0 ? trail[trail.length - 1].name : '';
  const word = options && options.length > 0 ? levelWord(options) : 'place';
  const totalSteps = excludeBarangay ? 3 : 4;
  const step = Math.min(trail.length + 1, totalSteps);
  const summary = [barangay, municipality, province, region].filter(Boolean);

  return (
    <div ref={rootRef} className="single-hierarchical-dropdown">
      {isComplete ? (
        <div
          className={`location-summary-card ${isOpen ? 'is-active' : ''}`}
          onClick={() => (isOpen ? close() : open())}
          role="button"
          tabIndex={0}
          onKeyDown={(e) => {
            if (e.key === 'Enter' || e.key === ' ') {
              e.preventDefault();
              if (isOpen) close();
              else open();
            }
          }}
        >
          <div className="location-summary-top">
            <div className="location-summary-badge">
              <span className="location-summary-dot" />
              <span>Registered Location</span>
            </div>
            <button type="button" className="location-summary-change-btn" onClick={(e) => { e.stopPropagation(); open(); }}>
              <span>Change</span>
              <Icon name="edit" />
            </button>
          </div>
          <div className="location-summary-content">
            <div className="location-summary-primary">
              <span className="location-summary-icon"><Icon name="location" /></span>
              <div className="location-summary-city-prov">
                <span>{municipality}</span>
                {province && <span style={{ color: 'var(--color-text-secondary, #64748B)', fontWeight: 600 }}>, {province}</span>}
              </div>
            </div>
            <div className="location-summary-meta-grid">
              {!excludeBarangay && barangay && (
                <div className="location-summary-meta-item">
                  <span className="location-meta-label">Barangay:</span>
                  <span className="location-meta-val">{barangay}</span>
                </div>
              )}
              <div className="location-summary-meta-item">
                <span className="location-meta-label">Region:</span>
                <span className="location-meta-val">{region}</span>
              </div>
            </div>
          </div>
        </div>
      ) : (
        <button type="button" className={`hierarchical-trigger ${isOpen ? 'is-open' : ''}`} onClick={() => (isOpen ? close() : open())} disabled={disabled} aria-expanded={isOpen}>
          <div className="hierarchical-icon-badge"><Icon name="location" /></div>
          <div className="hierarchical-val-container">
            <div className="hierarchical-placeholder">
              {summary.length > 0 ? [...summary].reverse().join(' › ') : 'Select Location (Region › Province › City › Barangay)...'}
            </div>
          </div>
          <span style={{ marginLeft: 'auto', transform: isOpen ? 'rotate(180deg)' : 'none', transition: 'transform 0.2s ease', color: 'var(--color-text-secondary, #64748B)' }}>
            <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.5" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><polyline points="6 9 12 15 18 9" /></svg>
          </span>
        </button>
      )}

      {isOpen && (
        <div className="hierarchical-menu">
          <div className="hierarchical-nav">
            {trail.length > 0 ? (
              <button type="button" className="hierarchical-back-btn" onClick={back}>‹ Back</button>
            ) : (
              <span style={{ color: 'var(--color-text)', fontWeight: 700, fontSize: '12px' }}>Select Location</span>
            )}
            <span style={{ fontSize: '12px', fontWeight: 600, color: 'var(--color-text)', textAlign: 'center', flex: 1, padding: '0 8px', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
              {trail.length === 0 ? '1. Region' : `${trail.length + 1}. ${parentName}`}
            </span>
            <span className="hierarchical-step-badge">Step {step} of {totalSteps}</span>
          </div>

          <div className="hierarchical-progress-bar">
            {Array.from({ length: totalSteps }, (_, i) => <div key={i} className={`hierarchical-progress-seg ${step >= i + 1 ? 'is-active' : ''}`} />)}
          </div>

          <div className="hierarchical-search-wrap">
            <input
              ref={searchRef}
              type="text"
              className="hierarchical-search-input"
              aria-label={`Search ${word}`}
              placeholder={trail.length === 0 ? 'Search region...' : `Search ${word} in ${parentName}...`}
              value={query}
              onChange={(e) => setQuery(e.target.value)}
            />
          </div>

          <div className="hierarchical-list" role="listbox" aria-label={`Choose a ${word}`}>
            {failed ? (
              <div role="alert" style={{ padding: '18px', textAlign: 'center', fontSize: '12.5px', color: '#B91C1C' }}>
                Could not load the list.{' '}
                <button type="button" className="hierarchical-back-btn" onClick={() => load(trail.length > 0 ? trail[trail.length - 1].code : '')}>Try again</button>
              </div>
            ) : options === null ? (
              <div role="status" style={{ padding: '18px', textAlign: 'center', color: '#94A3B8', fontSize: '12.5px' }}>Loading…</div>
            ) : shown.length === 0 ? (
              <div style={{ padding: '18px', textAlign: 'center', color: '#94A3B8', fontSize: '12.5px' }}>
                {query ? <>No matching {word} found for &quot;{query}&quot;</> : <>Nothing is listed here.</>}
              </div>
            ) : (
              shown.map((item) => {
                const final = !item.hasChildren || item.level === 'barangay' || (excludeBarangay && isCity(item));
                const selected = (item.level === 'region' && item.name === region) || (isCity(item) && item.name === municipality) || (item.level === 'barangay' && item.name === barangay);
                const note = item.cityClass === 'huc' ? 'Highly urbanized city' : item.level === 'province' ? 'Province' : item.level === 'submunicipality' ? 'District' : '';
                return (
                  <button type="button" key={item.code} role="option" aria-selected={selected} className={`hierarchical-item ${selected ? 'is-selected' : ''}`} onClick={() => choose(item)}>
                    <span>{item.name}{note && trail.length > 0 && <span style={{ marginLeft: 8, fontSize: 11, color: '#94A3B8', fontWeight: 600 }}>{note}</span>}</span>
                    <span style={{ fontSize: final ? '14px' : '13px', color: selected ? '#16A34A' : '#94A3B8', fontWeight: 700 }}>
                      {final ? (selected ? '✓' : '') : '›'}
                    </span>
                  </button>
                );
              })
            )}
          </div>
        </div>
      )}
    </div>
  );
};

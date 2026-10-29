import React, { useEffect, useId, useMemo, useRef, useState } from 'react';
import type { Crop } from '../types/crop';
import { categoryLabel, CROP_CATEGORIES } from '../types/crop';
import { Icon } from './Icon';

/** A crop's emoji when it has one, otherwise a plain icon. */
export const CropGlyph: React.FC<{ crop?: Pick<Crop, 'emoji'> | null }> = ({ crop }) =>
  crop?.emoji ? <span aria-hidden="true">{crop.emoji}</span> : <Icon name="crop" />;

const fold = (s: string): string => s.normalize('NFD').replace(/[̀-ͯ]/g, '').toLowerCase().trim();

const matches = (c: Crop, q: string): boolean => !q || [c.name, ...c.localNames].some((n) => fold(n).includes(q));

/**
 * Searchable crop list. Staff must pick a crop of the catalog; "Request it" is offered when what they typed
 * matches nothing. Arrow keys, Enter and Escape work as in a native combobox.
 */
export const CropPicker: React.FC<{
  id: string;
  crops: Crop[];
  value: string; // crop id, or ''
  onChange: (crop: Crop) => void;
  onRequest?: (typed: string) => void;
  disabled?: boolean;
  invalid?: boolean;
}> = ({ id, crops, value, onChange, onRequest, disabled, invalid }) => {
  const listId = useId();
  const selected = crops.find((c) => c.id === value) ?? null;
  const [text, setText] = useState('');
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(0);
  const root = useRef<HTMLDivElement>(null);

  const q = fold(text);
  const shown = useMemo(() => {
    const list = crops.filter((c) => matches(c, q));
    const order = (c: Crop) => CROP_CATEGORIES.findIndex((x) => x.value === c.category);
    return list.sort((a, b) => order(a) - order(b) || a.name.localeCompare(b.name));
  }, [crops, q]);

  useEffect(() => setActive(0), [q]);
  useEffect(() => {
    const away = (e: MouseEvent) => {
      if (root.current && !root.current.contains(e.target as Node)) {
        setOpen(false);
        setText('');
      }
    };
    document.addEventListener('mousedown', away);
    return () => document.removeEventListener('mousedown', away);
  }, []);

  const choose = (c: Crop) => {
    onChange(c);
    setText('');
    setOpen(false);
  };

  const onKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === 'ArrowDown') {
      e.preventDefault();
      setOpen(true);
      setActive((a) => Math.min(a + 1, shown.length - 1));
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      setActive((a) => Math.max(a - 1, 0));
    } else if (e.key === 'Enter' && open && shown[active]) {
      e.preventDefault();
      choose(shown[active]);
    } else if (e.key === 'Escape' && open) {
      e.stopPropagation(); // do not also close a dialog this picker sits in
      setOpen(false);
      setText('');
    }
  };

  return (
    <div ref={root} style={{ position: 'relative' }}>
      <style>{`
        .cp-list { position: absolute; z-index: 20; left: 0; right: 0; top: calc(100% + 4px); max-height: 280px; overflow-y: auto; margin: 0; padding: 4px; list-style: none; background: var(--color-surface, #FFFFFF); border: 1.5px solid var(--color-border, #CBD5E1); border-radius: 12px; box-shadow: 0 12px 30px rgba(0,0,0,0.18); }
        .cp-group { padding: 8px 10px 4px; font-size: 11px; font-weight: 700; letter-spacing: 0.4px; text-transform: uppercase; color: var(--color-text-secondary, #64748B); }
        .cp-opt { display: flex; align-items: center; gap: 10px; padding: 9px 10px; border-radius: 8px; cursor: pointer; font-size: 14px; }
        .cp-opt[aria-selected='true'] { background: rgba(22,101,52,0.12); }
        .cp-empty { padding: 12px; font-size: 13px; color: var(--color-text-secondary, #64748B); }
      `}</style>
      <input
        id={id}
        className="form-input"
        role="combobox"
        aria-expanded={open}
        aria-controls={listId}
        aria-autocomplete="list"
        aria-invalid={invalid || undefined}
        aria-activedescendant={open && shown[active] ? `${listId}-${shown[active].id}` : undefined}
        autoComplete="off"
        disabled={disabled}
        placeholder="Search a crop (name or local name)"
        value={open ? text : selected?.name ?? ''}
        onFocus={() => setOpen(true)}
        onChange={(e) => {
          setText(e.target.value);
          setOpen(true);
        }}
        onKeyDown={onKeyDown}
        style={selected && !open ? { fontWeight: 700 } : undefined}
      />
      {open && (
        <ul id={listId} role="listbox" className="cp-list" aria-label="Crops">
          {shown.length === 0 ? (
            <li className="cp-empty" role="presentation">
              No crop matches “{text.trim()}”.
              {onRequest && (
                <>
                  {' '}
                  <button type="button" className="btn btn-secondary" style={{ marginTop: '8px', display: 'block' }} onClick={() => { setOpen(false); onRequest(text.trim()); }}>
                    Request “{text.trim() || 'a new crop'}”
                  </button>
                </>
              )}
            </li>
          ) : (
            shown.map((c, i) => (
              <React.Fragment key={c.id}>
                {(i === 0 || shown[i - 1].category !== c.category) && (
                  <li className="cp-group" role="presentation">{categoryLabel(c.category)}</li>
                )}
                <li
                  id={`${listId}-${c.id}`}
                  role="option"
                  aria-selected={i === active}
                  className="cp-opt"
                  onMouseEnter={() => setActive(i)}
                  onMouseDown={(e) => { e.preventDefault(); choose(c); }}
                >
                  <CropGlyph crop={c} />
                  <span style={{ flex: 1, minWidth: 0 }}>
                    <strong>{c.name}</strong>
                    {c.localNames.length > 0 && <span style={{ color: 'var(--color-text-secondary, #64748B)' }}> · {c.localNames.join(', ')}</span>}
                  </span>
                </li>
              </React.Fragment>
            ))
          )}
          {shown.length > 0 && onRequest && (
            <li className="cp-empty" role="presentation">
              Not listed?{' '}
              <button type="button" className="btn btn-secondary" style={{ padding: '4px 10px', fontSize: '12px' }} onClick={() => { setOpen(false); onRequest(text.trim()); }}>
                Request a crop
              </button>
            </li>
          )}
        </ul>
      )}
    </div>
  );
};

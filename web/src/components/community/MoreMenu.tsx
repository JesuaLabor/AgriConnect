import React, { useEffect, useId, useRef, useState } from 'react';
import { Icon } from '../Icon';
import type { IconName } from '../Icon';

export interface MenuEntry {
  key: string;
  label: string;
  icon?: IconName;
  danger?: boolean;
  onSelect: () => void;
}

/**
 * A small action menu: a button that opens a list. Keyboard: Enter or Space opens it, the arrow keys, Home and End move, Escape closes and
 * returns to the button, Tab closes. Clicking outside closes it.
 */
export const MoreMenu: React.FC<{
  entries: MenuEntry[];
  trigger: { label: string; className: string; content: React.ReactNode; disabled?: boolean };
}> = ({ entries, trigger }) => {
  const [open, setOpen] = useState(false);
  const wrap = useRef<HTMLDivElement>(null);
  const button = useRef<HTMLButtonElement>(null);
  const items = useRef<(HTMLButtonElement | null)[]>([]);
  const menuId = useId();

  useEffect(() => {
    if (!open) return undefined;
    items.current[0]?.focus();
    const onDown = (e: MouseEvent) => {
      if (!wrap.current?.contains(e.target as Node)) setOpen(false);
    };
    document.addEventListener('mousedown', onDown);
    return () => document.removeEventListener('mousedown', onDown);
  }, [open]);

  const close = (returnFocus: boolean) => {
    setOpen(false);
    if (returnFocus) button.current?.focus();
  };

  const onKeyDown = (e: React.KeyboardEvent) => {
    const n = entries.length;
    const at = items.current.findIndex((el) => el === document.activeElement);
    const go = (i: number) => { e.preventDefault(); items.current[(i + n) % n]?.focus(); };
    if (e.key === 'ArrowDown') go(at + 1);
    else if (e.key === 'ArrowUp') go(at - 1);
    else if (e.key === 'Home') go(0);
    else if (e.key === 'End') go(n - 1);
    else if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); close(true); }
    else if (e.key === 'Tab') setOpen(false);
  };

  return (
    <div className="pf-menu-wrap" ref={wrap}>
      <button
        ref={button}
        type="button"
        className={trigger.className}
        aria-haspopup="menu"
        aria-expanded={open}
        aria-controls={open ? menuId : undefined}
        aria-label={trigger.label}
        disabled={trigger.disabled}
        onClick={() => setOpen((v) => !v)}
      >
        {trigger.content}
      </button>
      {open && (
        <div id={menuId} role="menu" aria-label={trigger.label} className="pf-menu" onKeyDown={onKeyDown}>
          {entries.map((e, i) => (
            <button
              key={e.key}
              ref={(el) => { items.current[i] = el; }}
              type="button"
              role="menuitem"
              className={`pf-menu-item${e.danger ? ' danger' : ''}`}
              onClick={() => { close(false); e.onSelect(); }}
            >
              {e.icon && <Icon name={e.icon} />}
              {e.label}
            </button>
          ))}
        </div>
      )}
    </div>
  );
};

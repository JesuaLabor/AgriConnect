import React, { useEffect, useId, useRef, useState } from 'react';
import { Icon } from '../Icon';
import { CloseButton } from '../CloseButton';

/**
 * The seller's "manage" screens (a farmer's My Crop Listings, a supplier's Manage Products) are built from these pieces so that
 * they look and behave the same on every screen size. Styles live in index.css under "Manage lists"; the phone layout is there too.
 * A page decides the words, the data and what the buttons do; it never styles these pieces itself.
 */

/** True while the element's content is wider than the element: only then does it need keyboard focus to be scrolled. */
function useScrollsSideways<T extends HTMLElement>(watch: unknown) {
  const ref = useRef<T>(null);
  const [scrolls, setScrolls] = useState(false);
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const check = () => setScrolls(el.scrollWidth > el.clientWidth + 1);
    check();
    const ro = new ResizeObserver(check);
    ro.observe(el);
    return () => ro.disconnect();
  }, [watch]);
  return { ref, scrolls };
}

export const ManageHeader: React.FC<{
  eyebrow?: React.ReactNode;
  title: React.ReactNode;
  subtitle?: React.ReactNode;
  primary: { label: string; compactLabel: string; onClick: () => void };
  secondary?: { icon: React.ReactNode; label: string; compactLabel: string; onClick: () => void };
}> = ({ eyebrow, title, subtitle, primary, secondary }) => (
  <header className="manage-header-wrap">
    <div className="manage-header-inner">
      <div className="manage-header-text">
        {eyebrow && <div className="manage-eyebrow">{eyebrow}</div>}
        <h1 className="manage-title">{title}</h1>
        {subtitle && <p className="manage-subtitle">{subtitle}</p>}
      </div>
      <div className={`manage-header-actions${secondary ? ' has-secondary' : ''}`}>
        {secondary && (
          <button type="button" onClick={secondary.onClick} className="btn btn-secondary manage-secondary-btn">
            {secondary.icon}
            <span className="manage-add-btn-full">{secondary.label}</span>
            <span className="manage-add-btn-compact">{secondary.compactLabel}</span>
          </button>
        )}
        <button type="button" onClick={primary.onClick} className="btn btn-primary btn-large manage-add-btn">
          <span className="manage-add-btn-full">{primary.label}</span>
          <span className="manage-add-btn-compact">{primary.compactLabel}</span>
        </button>
      </div>
    </div>
  </header>
);

export interface ManageStat {
  label: string;
  icon: React.ReactNode;
  value: React.ReactNode;
  hint: string;
  warn?: boolean;
}

/** A row of small numbers above the list (the supplier's stock summary). A card with a warning comes first for everyone; under 600px the row is a swipeable strip. */
export const ManageStats: React.FC<{ items: ManageStat[]; label: string }> = ({ items, label }) => {
  const { ref, scrolls } = useScrollsSideways<HTMLElement>(items.length);
  const ordered = [...items.filter((s) => s.warn), ...items.filter((s) => !s.warn)];
  return (
    <section ref={ref} className="manage-stats" aria-label={label} role={scrolls ? 'region' : undefined} tabIndex={scrolls ? 0 : undefined}>
      {ordered.map((s) => (
        <div key={s.label} className={`manage-stat-card${s.warn ? ' warn' : ''}`}>
          <div className="manage-stat-top">
            <span>{s.label}</span>
            <span className="manage-stat-icon" aria-hidden="true">{s.icon}</span>
          </div>
          <div className="manage-stat-value">{s.value}</div>
          <div className="manage-stat-hint">{s.hint}</div>
        </div>
      ))}
    </section>
  );
};

export interface ManageChip {
  key: string;
  icon?: React.ReactNode;
  label: string;
  count: number;
}

export const ManageToolbar: React.FC<{
  query: string;
  onQuery: (v: string) => void;
  placeholder: string;
  searchLabel: string;
  countText: string;
  /** an optional control shown beside the count (the supplier's sort menu) */
  extra?: React.ReactNode;
  chips: ManageChip[];
  active: string;
  onPick: (key: string) => void;
  chipsLabel: string;
}> = ({ query, onQuery, placeholder, searchLabel, countText, extra, chips, active, onPick, chipsLabel }) => {
  const id = useId();
  const chipRow = useScrollsSideways<HTMLDivElement>(chips.length);
  return (
    <section className="manage-search-card" aria-label="Find and filter">
      <div className="manage-search-row">
        <div className="manage-search-box">
          <span className="manage-search-icon" aria-hidden="true"><Icon name="search" /></span>
          <input
            id={id}
            type="text"
            value={query}
            onChange={(e) => onQuery(e.target.value)}
            placeholder={placeholder}
            aria-label={searchLabel}
            className="form-input manage-search-input"
          />
          {query && <CloseButton onClick={() => onQuery('')} label="Clear search" size="xs" variant="plain" className="manage-search-clear" />}
        </div>
        <div className="manage-meta">
          <span className="manage-count-label" role="status" aria-live="polite">{countText}</span>
          {extra}
        </div>
      </div>
      <div ref={chipRow.ref} className="manage-categories-scroll" role="region" aria-label={chipsLabel} tabIndex={chipRow.scrolls ? 0 : undefined}>
        {chips.map((c) => (
          <button
            key={c.key}
            type="button"
            onClick={() => onPick(c.key)}
            aria-pressed={active === c.key}
            className={`manage-category-chip${active === c.key ? ' active' : ''}`}
          >
            {c.icon}
            <span>{c.label}</span>
            <span className="manage-chip-count">({c.count})</span>
          </button>
        ))}
      </div>
    </section>
  );
};

/** The small "Sort" menu next to the count. */
export const ManageSort: React.FC<{
  value: string;
  onChange: (v: string) => void;
  options: { value: string; label: string }[];
}> = ({ value, onChange, options }) => {
  const id = useId();
  return (
    <div className="manage-sort">
      <label htmlFor={id} className="manage-sort-label">Sort</label>
      <select id={id} value={value} onChange={(e) => onChange(e.target.value)} className="form-input manage-select">
        {options.map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
      </select>
    </div>
  );
};

export const ManageList: React.FC<{ children: React.ReactNode }> = ({ children }) => <div className="manage-list">{children}</div>;

export const ManageCard: React.FC<{
  image?: string;
  imageAlt: string;
  fallbackIcon?: React.ReactNode;
  title: string;
  badge?: { icon?: React.ReactNode; label: string; warm?: boolean };
  price: React.ReactNode;
  meta: React.ReactNode;
  tags?: string[];
  description?: string;
  status: { tone: 'verified' | 'warning' | 'danger'; label: React.ReactNode };
  actions: React.ReactNode;
}> = ({ image, imageAlt, fallbackIcon, title, badge, price, meta, tags, description, status, actions }) => (
  <article className="card manage-listing-card">
    <div className="manage-listing-main">
      {image ? (
        <img src={image} alt={imageAlt} className="manage-listing-img" />
      ) : (
        <div className="manage-listing-img manage-listing-img-fallback" aria-hidden="true">{fallbackIcon || <Icon name="package" />}</div>
      )}
      <div className="manage-listing-info">
        <div className="manage-listing-headline">
          <h3 className="manage-listing-title">{title}</h3>
          {badge && (
            <span className={`manage-listing-cat-badge${badge.warm ? ' warm' : ''}`}>
              {badge.icon && <span aria-hidden="true">{badge.icon}</span>}
              <span>{badge.label}</span>
            </span>
          )}
        </div>
        <div className="manage-listing-price">{price}</div>
        <div className="manage-listing-meta">{meta}</div>
        {tags && tags.length > 0 && (
          <div className="manage-listing-tags">
            {tags.map((t) => <span key={t} className="manage-listing-tag">✓ {t}</span>)}
          </div>
        )}
        {description && <p className="manage-listing-desc">{description}</p>}
      </div>
    </div>
    <div className="manage-listing-actions">
      <span className={`manage-listing-status-badge badge badge-${status.tone}`}>{status.label}</span>
      {actions}
    </div>
  </article>
);

export const ManageDeleteButton: React.FC<{ label: string; onClick: () => void }> = ({ label, onClick }) => (
  <button type="button" onClick={onClick} aria-label={label} title={label} className="manage-btn-delete">
    <Icon name="trash" />
  </button>
);

export const ManageEmpty: React.FC<{
  icon: React.ReactNode;
  title: string;
  text: string;
  action: { label: string; onClick: () => void; primary?: boolean };
  dashed?: boolean;
}> = ({ icon, title, text, action, dashed }) => (
  <div className={`card manage-empty${dashed ? ' dashed' : ''}`}>
    <div className="manage-empty-icon" aria-hidden="true">{icon}</div>
    <h2 className="manage-empty-title">{title}</h2>
    <p className="manage-empty-text">{text}</p>
    <button type="button" onClick={action.onClick} className={`btn ${action.primary ? 'btn-primary' : 'btn-secondary'} manage-empty-btn`}>
      {action.label}
    </button>
  </div>
);

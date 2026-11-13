import React, { useEffect, useState } from 'react';
import { createPortal } from 'react-dom';
import { CloseButton } from '../CloseButton';
import { Icon } from '../Icon';

/**
 * The big picture of a listing: the whole photo is shown (never cropped) over a soft blurred copy of itself, with arrows
 * and thumbnails when there are several, and a full-screen view on click. Remount it (key) for each listing.
 */
export const ListingGallery: React.FC<{ photos: string[]; alt: string; fallback: string; badge?: string; emptyEmoji?: string }> = ({ photos, alt, fallback, badge, emptyEmoji }) => {
  const list = photos.length ? photos : [fallback];
  const [i, setI] = useState(0);
  const [full, setFull] = useState(false);
  const [broken, setBroken] = useState<Record<number, boolean>>({});
  const at = (n: number) => (n + list.length) % list.length;
  const src = broken[i] ? fallback : list[i];

  useEffect(() => {
    if (!full) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') { e.stopPropagation(); setFull(false); }
      else if (e.key === 'ArrowLeft') setI((n) => at(n - 1));
      else if (e.key === 'ArrowRight') setI((n) => at(n + 1));
    };
    document.addEventListener('keydown', onKey, true);
    return () => document.removeEventListener('keydown', onKey, true);
  }, [full, list.length]); // eslint-disable-line react-hooks/exhaustive-deps

  // No photo and a crop emoji to stand in: a plain tile, never a photo of some other crop
  if (!photos.length && emptyEmoji) {
    return (
      <div>
        <style>{`.lg-empty { position: relative; height: clamp(190px, 27vh, 320px); border-radius: 14px; display: flex; align-items: center; justify-content: center; font-size: 120px; background: linear-gradient(135deg, #EAF6EE, #FDF3D6); border: 1px solid var(--color-border, #E2E8F0); }`}</style>
        <div className="lg-empty" role="img" aria-label={`${alt}, no photo yet`}>
          <span aria-hidden="true">{emptyEmoji}</span>
          {badge && <span className="lg-chip" style={{ left: 10, bottom: 10, position: 'absolute', display: 'flex', alignItems: 'center', gap: 6, padding: '5px 10px', borderRadius: 999, background: 'rgba(15,23,42,0.65)', color: '#fff', fontSize: 12, fontWeight: 700 }}>{badge}</span>}
        </div>
      </div>
    );
  }

  const arrow = (side: 'previous' | 'next', label: string, style: React.CSSProperties) => (
    <button type="button" className="lg-btn" aria-label={label} onClick={(e) => { e.stopPropagation(); setI((n) => at(n + (side === 'next' ? 1 : -1))); }} style={style}>
      <Icon name={side} size={20} />
    </button>
  );

  return (
    <div>
      <style>{`
        .lg-stage { position: relative; height: clamp(190px, 27vh, 320px); border-radius: 14px; overflow: hidden; background: #0F172A; cursor: zoom-in; border: 1px solid var(--color-border, #E2E8F0); }
        .lg-blur { position: absolute; inset: -20px; background-size: cover; background-position: center; filter: blur(22px) brightness(0.7); }
        .lg-img { position: relative; width: 100%; height: 100%; object-fit: contain; display: block; }
        .lg-btn { position: absolute; top: 50%; transform: translateY(-50%); width: 38px; height: 38px; min-width: 0; min-height: 0; padding: 0; aspect-ratio: 1 / 1; flex: 0 0 auto; border-radius: 50%; border: none; background: rgba(15,23,42,0.6); color: #fff; display: flex; align-items: center; justify-content: center; cursor: pointer; }
        .lg-btn:hover, .lg-btn:focus-visible { background: rgba(15,23,42,0.85); outline: 2px solid #22C55E; }
        .lg-chip { position: absolute; display: flex; align-items: center; gap: 6px; padding: 5px 10px; border-radius: 999px; background: rgba(15,23,42,0.65); color: #fff; font-size: 12px; font-weight: 700; }
        .lg-thumbs { display: flex; gap: 8px; margin-top: 8px; overflow-x: auto; padding-bottom: 2px; }
        .lg-thumb { flex: 0 0 auto; width: 56px; height: 56px; border-radius: 10px; overflow: hidden; padding: 0; border: 2px solid transparent; background: #0F172A; cursor: pointer; opacity: 0.75; }
        .lg-thumb[aria-current="true"] { border-color: #22C55E; opacity: 1; }
        .lg-thumb img { width: 100%; height: 100%; object-fit: cover; display: block; }
        .lg-full { position: fixed; inset: 0; z-index: 10050; background: rgba(2,6,23,0.94); display: flex; align-items: center; justify-content: center; }
        .lg-full img { max-width: 96vw; max-height: 92vh; object-fit: contain; }
        @media (max-width: 640px) { .lg-stage { height: clamp(200px, 34vh, 320px); } }
      `}</style>

      <div className="lg-stage" role="button" tabIndex={0} aria-label={`View ${alt} photo full screen`} onClick={() => setFull(true)}
        onKeyDown={(e) => (e.key === 'Enter' || e.key === ' ') && (e.preventDefault(), setFull(true))}>
        <div className="lg-blur" style={{ backgroundImage: `url("${src}")` }} aria-hidden="true" />
        <img className="lg-img" src={src} alt={alt} onError={() => setBroken((b) => ({ ...b, [i]: true }))} />
        {badge && <span className="lg-chip" style={{ left: 10, bottom: 10 }}>{badge}</span>}
        <span className="lg-chip" style={{ right: 10, bottom: 10 }} aria-hidden="true"><Icon name="expand" size={14} /> {list.length > 1 ? `${i + 1} / ${list.length}` : 'Enlarge'}</span>
        {list.length > 1 && arrow('previous', 'Previous photo', { left: 10 })}
        {list.length > 1 && arrow('next', 'Next photo', { right: 10 })}
      </div>

      {list.length > 1 && (
        <div className="lg-thumbs">
          {list.map((p, n) => (
            <button key={n} type="button" className="lg-thumb" aria-label={`Show photo ${n + 1}`} aria-current={n === i} onClick={() => setI(n)}>
              <img src={broken[n] ? fallback : p} alt="" onError={() => setBroken((b) => ({ ...b, [n]: true }))} />
            </button>
          ))}
        </div>
      )}

      {full && createPortal(
        <div className="lg-full" role="dialog" aria-modal="true" aria-label={`${alt} photo`} onClick={() => setFull(false)}>
          <img src={src} alt={alt} onClick={(e) => e.stopPropagation()} />
          <CloseButton onClick={() => setFull(false)} label="Close full screen photo" size="lg" variant="onDark" style={{ position: 'absolute', top: 16, right: 16 }} />
          {list.length > 1 && arrow('previous', 'Previous photo', { left: 16 })}
          {list.length > 1 && arrow('next', 'Next photo', { right: 16 })}
        </div>,
        document.body,
      )}
    </div>
  );
};

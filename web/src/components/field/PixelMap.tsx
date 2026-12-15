import React from 'react';
import type { FieldPixels } from '../../types/fieldReport';
import { pixelSharesText } from './reportUtils';

// What each letter of the server's picture means. The colours are never the only clue: the legend names them and the picture has a text label.
const PIXEL_KEY: Record<string, { label: string; className: string }> = {
  r: { label: 'Rice', className: 'fr-px--rice' },
  c: { label: 'Corn-like', className: 'fr-px--corn' },
  s: { label: 'Long-season (sugarcane-like)', className: 'fr-px--cane' },
  u: { label: 'Read, no crop named', className: 'fr-px--none' },
  '.': { label: 'Too few clear photos', className: 'fr-px--unread' },
};

/** The field's pixels, north at the top, one square each. It shows the SHAPE and what each pixel read as, not where on Earth. */
export function PixelMap({ pixels }: { pixels: FieldPixels }) {
  const rows = pixels.map?.rows ?? [];
  const w = Math.max(0, ...rows.map((r) => r.length));
  if (rows.length === 0 || w === 0) return null;
  const used = new Set<string>();
  const cells: React.ReactElement[] = [];
  rows.forEach((row, y) => {
    [...row].forEach((ch, x) => {
      const k = PIXEL_KEY[ch];
      if (!k) return; // a space is outside the outline
      used.add(ch);
      cells.push(<rect key={`${x}-${y}`} x={x} y={y} width={1} height={1} className={k.className} />);
    });
  });
  const label = `Map of your field's pixels, north at the top. ${pixelSharesText(pixels) || 'No crop was named'}.`;
  return (
    <figure className="fr-pixmap">
      <svg viewBox={`0 0 ${w} ${rows.length}`} role="img" aria-label={label} preserveAspectRatio="xMidYMid meet" style={{ aspectRatio: `${w} / ${rows.length}` }}>
        {cells}
      </svg>
      <figcaption>
        <ul className="fr-pixkey">
          {Object.keys(PIXEL_KEY).filter((c) => used.has(c)).map((c) => (
            <li key={c}><span className={`fr-pxswatch ${PIXEL_KEY[c].className}`} aria-hidden="true" /> {PIXEL_KEY[c].label}</li>
          ))}
        </ul>
        <span className="fr-help">Each square is one 20 m pixel, read on its own and then checked against its neighbours. North is at the top.</span>
      </figcaption>
    </figure>
  );
}

import type { FieldConfidence, FieldCrop, FieldHealthStatus, FieldAnalysis, FieldPixels, FieldReport, FieldWatchStatus } from '../../types/fieldReport';

export const CROP_LABEL: Record<FieldCrop, string> = { rice: 'Rice (palay)', corn: 'Corn', sugarcane: 'Sugarcane', unclear: 'Could not tell the crop' };
export const CONFIDENCE_LABEL: Record<Exclude<FieldConfidence, ''>, string> = { high: 'High confidence', medium: 'Medium confidence', low: 'Low confidence' };
export const HEALTH_LABEL: Record<FieldHealthStatus, string> = {
  good: 'Looks healthy',
  needs_a_look: 'Needs a look',
  stressed: 'Looks stressed',
  resting: 'Resting: no crop growing now',
  unknown: 'Too early to tell',
};
export const WATCH_LABEL: Record<FieldWatchStatus, string> = { none: 'Nothing unusual', watch: 'Keep an eye on it', alert: 'Please check the field', no_data: 'Not enough photos' };
export const watchLabel = (a: FieldAnalysis): string => (a.crop.crop === 'unclear' && a.watch.status === 'none' ? 'No crop to compare' : WATCH_LABEL[a.watch.status]);

/** "12 Mar 2026" from a "2026-03-12" day, without letting the time zone move it. */
export const dayText = (iso: string): string => {
  const [y, m, d] = iso.split('-').map(Number);
  if (!y || !m || !d) return iso;
  return new Date(Date.UTC(y, m - 1, d)).toLocaleDateString('en-PH', { day: 'numeric', month: 'short', year: 'numeric', timeZone: 'UTC' });
};

const cell = (v: string | number): string => {
  let s = String(v);
  if (/^[=+\-@\t\r]/.test(s)) s = `'${s}`; // a spreadsheet must never read a cell as a formula
  return /[",\n\r]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s;
};

/** The take-away spreadsheet: a summary, then the photos behind it. No coordinates: the report never had any. */
/** "Rice 70%, corn-like 30%" from the pixel shares (largest first), or '' when the field was read as a whole. */
export const sharesText = (a: FieldAnalysis | null): string => pixelSharesText(a?.pixels);

export const pixelSharesText = (p?: FieldPixels): string => {
  const sh = p?.shares;
  if (!sh) return '';
  const name: Record<string, string> = { rice: 'Rice', corn: 'Corn-like', sugarcane: 'Long-season (sugarcane-like)' };
  return Object.entries(sh).filter(([, v]) => (v ?? 0) > 0).sort((x, y) => (y[1] ?? 0) - (x[1] ?? 0)).map(([k, v]) => `${name[k] ?? k} ${Math.round((v ?? 0) * 100)}%`).join(', ');
};

export const reportCsv = (r: FieldReport): string => {
  const a = r.analysis;
  const rows: (string | number)[][] = [
    ['AgriConnect Field Report (pilot estimate, not an official advisory)'],
    ['Field area (ha)', r.areaHa.toFixed(2)],
    ['Photos from', r.from, 'to', r.to],
    ['Crop', a ? CROP_LABEL[a.crop.crop] : 'not read', a?.crop.confidence ?? ''],
    ['Health', a ? HEALTH_LABEL[a.health.status] : '', a?.health.basis ?? ''],
    ['Growth stage now', a?.stage?.current ?? ''],
    ['30-day watch', a ? watchLabel(a) : '', a?.watch.message ?? ''],
    ['Outline', a ? a.outline.status : '', a?.outline.message ?? ''],
    ['Pixels per photo', a?.outline.pixels ?? ''],
    ['Share of the field by crop', sharesText(a)],
    ['Harvest window', a?.harvest ? `${a.harvest.from} to ${a.harvest.to}` : '', a?.harvest?.note ?? ''],
    ['Clear photos used', r.scenesUsed],
    [],
    ['Photo date', 'Greenness (NDVI)', 'Clear %', 'Water %', 'Bare soil %'],
    ...r.observations.map((o) => [o.date, o.ndvi, Math.round(o.clearPct), Math.round(o.waterPct), Math.round(o.barePct)]),
    [],
    ['Note', r.disclaimer],
  ];
  return '﻿' + rows.map((row) => row.map(cell).join(',')).join('\r\n') + '\r\n';
};

/** The line chart's points: x by date across the period, y by NDVI (0 to 1), in a width x height box with padding. */
export const chartPoints = (r: FieldReport, w: number, h: number, pad = 28): { x: number; y: number; date: string; ndvi: number }[] => {
  const t0 = Date.parse(r.from);
  const t1 = Date.parse(r.to);
  const span = Math.max(1, t1 - t0);
  return r.observations.map((o) => ({
    date: o.date,
    ndvi: o.ndvi,
    x: pad + ((Date.parse(o.date) - t0) / span) * (w - 2 * pad),
    y: h - pad - Math.max(0, Math.min(1, o.ndvi)) * (h - 2 * pad),
  }));
};

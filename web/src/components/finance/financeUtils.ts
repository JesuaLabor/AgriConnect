import type { EntryType, FinancialCategory, FinancialEntry } from '../../types/financial';

/** The categories a record can have, by side of the books (the server enforces the same table). */
export const CATEGORY_LABEL: Record<FinancialCategory, string> = {
  produce_sale: 'Produce sale',
  seeds: 'Seeds',
  fertilizer: 'Fertilizer',
  labor: 'Labor',
  equipment: 'Equipment',
  other: 'Other',
};
export const CATEGORIES_FOR: Record<EntryType, FinancialCategory[]> = {
  income: ['produce_sale', 'other'],
  expense: ['seeds', 'fertilizer', 'labor', 'equipment', 'other'],
};
/** A record written by an older app may carry a category this page does not know: it is shown as "Other". */
export const categoryLabel = (c: string): string => CATEGORY_LABEL[c as FinancialCategory] ?? 'Other';

export const MAX_TITLE = 120;
export const MAX_NOTES = 500;
export const MAX_CROP = 80;
export const MAX_AMOUNT = 100_000_000;

/** ₱1,234.50 (always two decimals, a minus sign for a loss). */
export const pesos = (n: number): string => {
  const v = Math.round((Number.isFinite(n) ? n : 0) * 100) / 100;
  return `${v < 0 ? '-' : ''}₱${Math.abs(v).toLocaleString('en-PH', { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;
};

export type PeriodKey = 'month' | 'last-month' | 'year' | 'all';
export const PERIODS: { key: PeriodKey; label: string }[] = [
  { key: 'month', label: 'This month' },
  { key: 'last-month', label: 'Last month' },
  { key: 'year', label: 'This year' },
  { key: 'all', label: 'All time' },
];
export interface Range { startDate?: string; endDate?: string }

const ymd = (d: Date): string => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
export const todayYmd = (now = new Date()): string => ymd(now);

/** The date range of a period, and of the period before it (to compare with); both in the farmer's own calendar. */
export function periodRanges(key: PeriodKey, now = new Date()): { current: Range; previous: Range | null; previousName: string } {
  const y = now.getFullYear();
  const m = now.getMonth();
  const month = (year: number, mon: number): Range => ({ startDate: ymd(new Date(year, mon, 1)), endDate: ymd(new Date(year, mon + 1, 0)) });
  // A period that is still running is compared with the SAME DAYS of the one before (3 days into November against 3 days of October,
  // not against all of October); a day that the earlier month does not have is clamped (31 March against 29 February).
  const sameDay = (year: number, mon: number): string => ymd(new Date(year, mon, Math.min(now.getDate(), new Date(year, mon + 1, 0).getDate())));
  switch (key) {
    case 'month': return { current: month(y, m), previous: { startDate: ymd(new Date(y, m - 1, 1)), endDate: sameDay(y, m - 1) }, previousName: 'the same days last month' };
    case 'last-month': return { current: month(y, m - 1), previous: month(y, m - 2), previousName: 'the month before' };
    case 'year': return { current: { startDate: `${y}-01-01`, endDate: `${y}-12-31` }, previous: { startDate: `${y - 1}-01-01`, endDate: sameDay(y - 1, m) }, previousName: 'the same days last year' };
    default: return { current: {}, previous: null, previousName: '' };
  }
}

/** The day of a record. The server keeps a date as midnight UTC; reading it in UTC gives the day the farmer chose in any time zone. */
export function entryDay(iso: string): { y: number; m: number; d: number } {
  const t = new Date(iso);
  const midnight = t.getUTCHours() === 0 && t.getUTCMinutes() === 0 && t.getUTCSeconds() === 0;
  return midnight ? { y: t.getUTCFullYear(), m: t.getUTCMonth(), d: t.getUTCDate() } : { y: t.getFullYear(), m: t.getMonth(), d: t.getDate() };
}

/** "Today", "Yesterday", else "Aug 29, 2026". */
export function dayLabel(iso: string, now = new Date()): string {
  const { y, m, d } = entryDay(iso);
  const same = (a: Date) => a.getFullYear() === y && a.getMonth() === m && a.getDate() === d;
  if (same(now)) return 'Today';
  const yesterday = new Date(now.getFullYear(), now.getMonth(), now.getDate() - 1);
  if (same(yesterday)) return 'Yesterday';
  return new Date(y, m, d).toLocaleDateString('en-PH', { month: 'short', day: 'numeric', year: 'numeric' });
}

/** Percent change from `before` to `now`, only when there is something real to compare with. */
export function percentChange(now: number, before: number): number | null {
  if (!(before > 0)) return null;
  return Math.round(((now - before) / before) * 1000) / 10;
}

/** The category with the most money spent, from the loaded records. */
export function topExpenseCategory(entries: FinancialEntry[]): { label: string; amount: number } | null {
  const sums = new Map<string, number>();
  for (const e of entries) if (e.type === 'expense') sums.set(categoryLabel(e.category), (sums.get(categoryLabel(e.category)) ?? 0) + e.amount);
  let best: { label: string; amount: number } | null = null;
  for (const [label, amount] of sums) if (!best || amount > best.amount) best = { label, amount };
  return best;
}

/** What is wrong with the amount typed, or '' when it is fine (more than 2 decimals is refused, not silently rounded). */
export function amountProblem(text: string): string {
  const t = text.trim();
  if (t === '') return 'Enter the amount in pesos.';
  // a comma is only a thousands separator in the right place: "2,50" is refused, not read as 250
  if (!/^(\d+|\d{1,3}(,\d{3})+)(\.\d{1,2})?$/.test(t)) return 'Use numbers only, with at most 2 decimals and commas only for thousands (for example 2500, 2,500 or 2500.50).';
  const n = Number(t.replace(/,/g, ''));
  if (n <= 0) return 'The amount must be more than zero.';
  if (n > MAX_AMOUNT) return 'That amount is too large.';
  return '';
}

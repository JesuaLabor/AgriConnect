import type { ActivityKind, FarmActivity } from '../../types/farmCalendar';
import type { IconName } from '../Icon';
import { entryDay } from '../finance/financeUtils.ts';

/** The kinds of work, with the icon and the title a template starts from. */
export const KINDS: { key: ActivityKind; label: string; icon: IconName; title: string }[] = [
  { key: 'planting', label: 'Planting', icon: 'seedling', title: 'Planting' },
  { key: 'irrigation', label: 'Irrigation and watering', icon: 'water', title: 'Irrigation and watering' },
  { key: 'fertilizing', label: 'Fertilizing', icon: 'flask', title: 'Fertilizing' },
  { key: 'pest_control', label: 'Pest and disease control', icon: 'bug', title: 'Pest and disease control' },
  { key: 'harvest', label: 'Harvest', icon: 'basket', title: 'Harvest' },
  { key: 'other', label: 'Other', icon: 'calendar', title: '' },
];
export const kindInfo = (k: string) => KINDS.find((x) => x.key === k) ?? KINDS[KINDS.length - 1];

export const MAX_TITLE = 120;
export const MAX_NOTES = 500;
export const MAX_CROP = 80;

export interface Day { y: number; m: number; d: number } // m is 0 to 11

const pad = (n: number) => String(n).padStart(2, '0');
/** "2026-11-05" */
export const dayKey = ({ y, m, d }: Day): string => `${y}-${pad(m + 1)}-${pad(d)}`;
export const todayDay = (now = new Date()): Day => ({ y: now.getFullYear(), m: now.getMonth(), d: now.getDate() });
/** A day of an activity (the server keeps midnight UTC; the day the farmer chose is read back in any time zone). */
export const activityDay = (a: Pick<FarmActivity, 'date'>): Day => entryDay(a.date);
export const activityKey = (a: Pick<FarmActivity, 'date'>): string => dayKey(activityDay(a));
/** Whole days since 1970, so two days can be subtracted without time zones or daylight saving getting in. */
const dayNumber = ({ y, m, d }: Day): number => Math.round(Date.UTC(y, m, d) / 86_400_000);
export const daysBetween = (from: Day, to: Day): number => dayNumber(to) - dayNumber(from);
export const parseKey = (k: string): Day => ({ y: Number(k.slice(0, 4)), m: Number(k.slice(5, 7)) - 1, d: Number(k.slice(8, 10)) });

export type Status = 'done' | 'overdue' | 'today' | 'upcoming';
export function statusOf(a: FarmActivity, today: Day): Status {
  if (a.done) return 'done';
  const diff = daysBetween(today, activityDay(a));
  return diff < 0 ? 'overdue' : diff === 0 ? 'today' : 'upcoming';
}
export const STATUS_LABEL: Record<Status, string> = { done: 'Done', overdue: 'Overdue', today: 'Today', upcoming: 'Upcoming' };

const MONTHS = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December'];
const WEEKDAYS = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'];
export const monthName = (m: number): string => MONTHS[m];
export const WEEKDAY_SHORT = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];
export const monthTitle = (y: number, m: number): string => `${MONTHS[m]} ${y}`;
/** "Thursday, November 12" */
export const longDay = (day: Day): string => `${WEEKDAYS[new Date(day.y, day.m, day.d).getDay()]}, ${MONTHS[day.m]} ${day.d}`;
/** "Nov 12, 2026" */
export const shortDay = (day: Day): string => `${MONTHS[day.m].slice(0, 3)} ${day.d}, ${day.y}`;

/** "Today", "Tomorrow", "In 3 days", "2 days overdue", "Yesterday", else the date. A finished activity just shows its date. */
export function relativeLabel(a: FarmActivity, today: Day): string {
  const day = activityDay(a);
  const diff = daysBetween(today, day);
  if (a.done) return shortDay(day);
  if (diff === 0) return 'Today';
  if (diff === 1) return 'Tomorrow';
  if (diff > 1 && diff <= 14) return `In ${diff} days`;
  if (diff === -1) return 'Yesterday, overdue';
  if (diff < 0 && diff >= -14) return `${-diff} days overdue`;
  return shortDay(day);
}

export interface Cell extends Day { key: string; inMonth: boolean }
/** The weeks (Sunday first) that show a month: whole weeks, 5 or 6 of them, with the days of the months next to it marked. */
export function monthGrid(year: number, month: number): Cell[][] {
  const first = new Date(year, month, 1);
  const start = new Date(year, month, 1 - first.getDay());
  const lastDay = new Date(year, month + 1, 0);
  const weeks = Math.ceil((first.getDay() + lastDay.getDate()) / 7);
  const out: Cell[][] = [];
  for (let w = 0; w < weeks; w++) {
    const row: Cell[] = [];
    for (let i = 0; i < 7; i++) {
      const d = new Date(start.getFullYear(), start.getMonth(), start.getDate() + w * 7 + i);
      const day = { y: d.getFullYear(), m: d.getMonth(), d: d.getDate() };
      row.push({ ...day, key: dayKey(day), inMonth: d.getMonth() === month });
    }
    out.push(row);
  }
  return out;
}

/** The first and last day shown by the grid of a month (both included). */
export function gridRange(year: number, month: number): { startDate: string; endDate: string } {
  const grid = monthGrid(year, month);
  return { startDate: grid[0][0].key, endDate: grid[grid.length - 1][6].key };
}

export interface DayGroup { key: string; day: Day; items: FarmActivity[] }
/** Activities by day, days oldest first, activities of a day in the order given. */
export function groupByDay(list: FarmActivity[]): DayGroup[] {
  const map = new Map<string, DayGroup>();
  for (const a of list) {
    const key = activityKey(a);
    if (!map.has(key)) map.set(key, { key, day: parseKey(key), items: [] });
    map.get(key)!.items.push(a);
  }
  return [...map.values()].sort((a, b) => (a.key < b.key ? -1 : a.key > b.key ? 1 : 0));
}

/** The next not-done activities from today on, soonest first. */
export function comingUp(list: FarmActivity[], today: Day, max: number): FarmActivity[] {
  const t = dayKey(today);
  return list.filter((a) => !a.done && activityKey(a) >= t).sort((a, b) => (activityKey(a) < activityKey(b) ? -1 : activityKey(a) > activityKey(b) ? 1 : 0)).slice(0, max);
}

/** The month and year before or after, however far. */
export const shiftMonth = (y: number, m: number, by: number): { y: number; m: number } => {
  const d = new Date(y, m + by, 1);
  return { y: d.getFullYear(), m: d.getMonth() };
};

/** The day `by` days from `day` (negative goes back), month ends and leap days included. */
export const addDays = (day: Day, by: number): Day => {
  const d = new Date(day.y, day.m, day.d + by);
  return { y: d.getFullYear(), m: d.getMonth(), d: d.getDate() };
};

/** The same day `by` years from `day`; 29 February moves to 1 March in a year without one (as the server's calendar does). */
export const addYears = (day: Day, by: number): Day => {
  const d = new Date(day.y + by, day.m, day.d);
  return { y: d.getFullYear(), m: d.getMonth(), d: d.getDate() };
};

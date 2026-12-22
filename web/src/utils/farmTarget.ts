import type { TeamFarm } from '../types/farm';

const DAY = 86_400_000;

/** Whole days since a farm was sent (0 for today); null when it has no send date. */
export function daysWaiting(submittedAt: string | undefined, now: number): number | null {
  if (!submittedAt) return null;
  const t = Date.parse(submittedAt);
  return Number.isNaN(t) ? null : Math.max(0, Math.floor((now - t) / DAY));
}

/** "Waiting 7 days, target 5" once a farm is past the target; null while it is within it. */
export function pastTargetLabel(days: number | null, target: number | undefined): string | null {
  if (days == null || !target || days <= target) return null;
  return `Waiting ${days} ${days === 1 ? 'day' : 'days'}, target ${target}`;
}

/** Oldest sent first, so the farm that has waited longest is on top. Farms without a date go last. */
export function oldestFirst(farms: TeamFarm[]): TeamFarm[] {
  const t = (f: TeamFarm) => (f.submittedAt ? Date.parse(f.submittedAt) : Infinity);
  return [...farms].sort((a, b) => t(a) - t(b));
}

/** The median time against the target, in words. */
export function medianVsTarget(medianHours: number | null | undefined, target: number | undefined): string | null {
  if (medianHours == null || !target) return null;
  const days = medianHours / 24;
  return days <= target ? `within the ${target}-day target` : `over the ${target}-day target`;
}

/** Whole number from 1 to 30, or null. */
export function targetProblem(text: string): string {
  const n = Number(text);
  return text.trim() !== '' && Number.isInteger(n) && n >= 1 && n <= 30 ? '' : 'Enter a whole number of days from 1 to 30.';
}

import type { FarmFunnel } from '../types/farm';

/** "3.5 hours", "1 hour" or "No decisions yet" for the median time from sending a farm to the team's decision. */
export function medianText(f: FarmFunnel): string {
  const h = f.medianDecisionHours;
  if (h == null) return 'No decisions yet';
  return `${h} ${h === 1 ? 'hour' : 'hours'}`;
}

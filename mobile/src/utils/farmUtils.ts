// Copy of packages/shared/src/utils/farmUtils.ts (team-only helpers kept: unused ones are harmless).
import type { CheckResult, Farm, FarmCheck, FarmStatus } from '../types/farm';

export const MAX_FARM_NAME = 80;
export const MAX_FARM_CROPS = 5;
export const MAX_FARM_CROP = 40;
export const MAX_FARMS = 20;

export const STATUS_LABEL: Record<FarmStatus, string> = {
  draft: 'Draft',
  submitted: 'Sent for checking',
  verified: 'Verified',
  rejected: 'Sent back',
};

export type Tone = 'neutral' | 'info' | 'good' | 'warn';

export const statusTone = (s: FarmStatus): Tone => ({ draft: 'neutral', submitted: 'info', verified: 'good', rejected: 'warn' } as const)[s];

/** "Rice, corn" -> ["Rice", "Corn"]: split on commas, trimmed, no blanks, no repeats (any case), first letter up. */
export function parseCrops(text: string): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const raw of text.split(',')) {
    const c = raw.trim();
    if (!c || seen.has(c.toLowerCase())) continue;
    seen.add(c.toLowerCase());
    out.push(c.charAt(0).toUpperCase() + c.slice(1));
  }
  return out;
}

/** The first problem with the typed name and crops, in the server's words, or ''. */
export function textProblem(name: string, cropsText: string): string {
  const n = name.trim();
  if (!n) return 'Give the farm a name.';
  if ([...n].length > MAX_FARM_NAME) return `The name can have at most ${MAX_FARM_NAME} characters.`;
  const crops = parseCrops(cropsText);
  if (crops.length > MAX_FARM_CROPS) return `List at most ${MAX_FARM_CROPS} crops.`;
  if (crops.some((c) => [...c].length > MAX_FARM_CROP)) return `A crop name can have at most ${MAX_FARM_CROP} characters.`;
  return '';
}

/** What a farmer may do with a farm in each status (the server decides in the end). */
export function farmActions(f: Pick<Farm, 'status'>): { edit: boolean; send: boolean; remove: boolean; locked: boolean } {
  switch (f.status) {
    case 'draft':
    case 'rejected':
      return { edit: true, send: true, remove: true, locked: false };
    case 'verified':
      return { edit: true, send: false, remove: false, locked: false };
    default:
      return { edit: false, send: false, remove: false, locked: true };
  }
}

export const CHECK_LABEL: Record<FarmCheck['key'], string> = {
  valid_shape: 'Shape of the outline',
  overlap: 'Overlap with other farms',
  size: 'Size against the application',
  shape: 'Size and form',
  boundary: 'Inside the municipality',
};

export const RESULT_LABEL: Record<CheckResult, string> = { ok: 'Looks fine', flag: 'Look at this', unavailable: 'Not available' };

export const flaggedCount = (checks: FarmCheck[]): number => checks.filter((c) => c.result === 'flag').length;

/** The visit day a verifier typed is not in the future (a day of room for time zones), like the server. */
export function visitProblem(day: string, now: Date = new Date()): string {
  if (!day) return '';
  const d = new Date(`${day}T00:00:00`);
  if (Number.isNaN(d.getTime()) || d.getFullYear() < 2000) return 'Choose a real day.';
  if (d.getTime() > now.getTime() + 24 * 3600 * 1000) return 'The visit day cannot be in the future.';
  return '';
}

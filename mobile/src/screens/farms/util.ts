import type { Farm } from '../../types/farm';

/** What the phone may keep of a farm list: never the outline and never a (signed) file link. */
export const slimFarms = (farms: Farm[]): Farm[] =>
  farms.map((f) => ({ ...f, ring: [], evidence: (f.evidence ?? []).map((e) => ({ ...e, url: '' })) }));

export const sentSentence = (s: string): string => (s ? s.charAt(0).toUpperCase() + s.slice(1) + (/[.!?]$/.test(s) ? '' : '.') : s);

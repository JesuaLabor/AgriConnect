/** A date for tables and badges, in the Philippine style; "—" when there is no date. */
export const formatDate = (iso?: string): string => (iso ? new Date(iso).toLocaleDateString('en-PH', { dateStyle: 'medium' }) : '—');

/** A date-only value (a price's recorded date is stored as midnight UTC) shown as the same calendar day everywhere. */
export const formatDay = (iso?: string): string => (iso ? new Date(iso).toLocaleDateString('en-PH', { dateStyle: 'medium', timeZone: 'UTC' }) : '—');

/** The user's own calendar day as YYYY-MM-DD (toISOString would give the UTC day, which differs for part of the day in Manila). */
export const localToday = (): string => new Date().toLocaleDateString('en-CA');

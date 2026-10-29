/** A date for tables and badges, in the Philippine style; "—" when there is no date. */
export const formatDate = (iso?: string): string => (iso ? new Date(iso).toLocaleDateString('en-PH', { dateStyle: 'medium' }) : '—');

/** A date-only value (a price's recorded date is stored as midnight UTC) shown as the same calendar day everywhere. */
export const formatDay = (iso?: string): string => (iso ? new Date(iso).toLocaleDateString('en-PH', { dateStyle: 'medium', timeZone: 'UTC' }) : '—');

import type { MarketPriceRecord } from '../types/app';

const day = (iso: string): string => new Date(iso).toLocaleDateString('en-PH', { dateStyle: 'medium' });

/** "was ₱50.00 per kg when first published, edited 2 times" for a price that was changed; empty otherwise. */
export const editedSentence = (r: MarketPriceRecord): string => {
  if (!r.edited) return '';
  const parts: string[] = [];
  if (r.originalPrice !== undefined) {
    const unit = r.originalUnit || r.unit;
    if (r.originalPrice !== r.price || unit !== r.unit) parts.push(`was ₱${r.originalPrice.toFixed(2)} per ${unit} when first published`);
    if (r.editCount) parts.push(`edited ${r.editCount} time${r.editCount === 1 ? '' : 's'}`);
  }
  return parts.join(', ') || 'edited after it was published';
};

/** A recorded date is stored as midnight UTC; show the same calendar day everywhere. */
export const recordedDay = (iso: string): string => new Date(iso).toLocaleDateString('en-PH', { dateStyle: 'medium', timeZone: 'UTC' });
export { day as formatDay };

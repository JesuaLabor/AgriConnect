import React from 'react';
import type { MarketPrice } from '../../types/price';
import { formatDate } from '../../utils/formatDate';

type Edited = Pick<MarketPrice, 'edited' | 'originalPrice' | 'originalUnit' | 'editCount' | 'lastEditedAt' | 'price' | 'unit'>;

/** The sentence that says what changed (used as the text and for screen readers). Empty for a record never edited. */
const editedSentence = (r: Edited): string => {
  if (!r.edited) return '';
  const parts: string[] = [];
  if (r.originalPrice !== undefined) {
    const unit = r.originalUnit || r.unit;
    if (r.originalPrice !== r.price || unit !== r.unit) parts.push(`was ₱${r.originalPrice.toFixed(2)} per ${unit} when first published`);
    if (r.editCount) parts.push(`edited ${r.editCount} time${r.editCount === 1 ? '' : 's'}`);
  }
  if (r.lastEditedAt) parts.push(`last on ${formatDate(r.lastEditedAt)}`);
  return parts.join(', ');
};

/**
 * "Edited" badge with the history written out beside it (not in a hover tooltip, so it works on touch and with
 * screen readers). Only the original price and the count are public; who edited is in the private audit trail.
 */
export const EditedNote: React.FC<{ record: Edited }> = ({ record }) => {
  if (!record.edited) return null;
  const text = editedSentence(record);
  return (
    <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
      <span style={{ fontSize: 11, fontWeight: 700, padding: '1px 6px', borderRadius: 6, background: '#FEF3C7', color: '#92400E' }}>Edited</span>
      {text && <span style={{ fontSize: 11, color: 'var(--color-text-secondary, #64748B)' }}>{text}</span>}
    </span>
  );
};

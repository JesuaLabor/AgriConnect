import React from 'react';
import { getImageUrl } from '../api';

/** A row of photos you can swipe; keyboard users reach it with Tab. */
export const Gallery: React.FC<{ photos?: string[]; label: string }> = ({ photos, label }) => {
  if (!photos?.length) return null;
  return (
    <div style={{ display: 'flex', gap: 8, overflowX: 'auto', margin: '8px 0' }} role="region" aria-label={`${label} photos`} tabIndex={0}>
      {photos.map((p, i) => <img key={i} src={getImageUrl(p)} alt={`${label}, photo ${i + 1} of ${photos.length}`} style={{ height: 150, borderRadius: 10 }} />)}
    </div>
  );
};

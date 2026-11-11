import React from 'react';
import { getImageUrl } from '../../api';

/** A round photo of a person, with their initial when there is no photo (or it fails to load). */
export const PersonAvatar: React.FC<{ name: string; photoUrl?: string; size?: number }> = ({ name, photoUrl, size = 40 }) => (
  <span style={{ position: 'relative', width: size, height: size, borderRadius: '50%', overflow: 'hidden', background: '#16A34A', color: '#FFFFFF', display: 'inline-flex', alignItems: 'center', justifyContent: 'center', fontWeight: 800, fontSize: size * 0.42, flexShrink: 0 }}>
    <span aria-hidden="true">{name.charAt(0).toUpperCase() || 'U'}</span>
    {photoUrl && <img loading="lazy" decoding="async" src={getImageUrl(photoUrl)} alt="" onError={(e) => { e.currentTarget.style.display = 'none'; }} style={{ position: 'absolute', inset: 0, width: '100%', height: '100%', objectFit: 'cover' }} />}
  </span>
);

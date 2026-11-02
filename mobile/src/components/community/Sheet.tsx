import React from 'react';
import { Icon } from '../Icon';

/** A bottom sheet (the phone's dialog): tap outside or the round close button to dismiss. */
export const Sheet: React.FC<{ title: string; onClose: () => void; children: React.ReactNode }> = ({ title, onClose, children }) => (
  <div className="modal-backdrop" onClick={onClose}>
    <div className="modal-sheet" role="dialog" aria-modal="true" aria-label={title} onClick={(e) => e.stopPropagation()}>
      <div className="modal-header">
        <div className="modal-title">{title}</div>
        <button className="modal-close" type="button" aria-label="Close" onClick={onClose}><Icon name="close" /></button>
      </div>
      {children}
    </div>
  </div>
);

const API_URL = import.meta.env.VITE_API_URL || '';
export const img = (p?: string) => {
  if (!p) return '';
  if (/^https?:\/\//i.test(p) || /^data:image\/(png|jpe?g|webp|gif|svg\+xml)[;,]/i.test(p)) return p;
  if (p.startsWith('//') || /^[a-z][a-z0-9+.-]*:/i.test(p)) return ''; // "javascript:", "data:text/html", a host without a scheme: not a picture address
  return `${API_URL}${p}`;
};

export const Avatar: React.FC<{ name: string; photoUrl?: string; size?: number }> = ({ name, photoUrl, size = 38 }) => (
  <div className="author-avatar" style={{ width: size, height: size, position: 'relative', overflow: 'hidden' }}>
    <span aria-hidden="true">{name?.[0]?.toUpperCase() || 'U'}</span>
    {photoUrl && <img src={img(photoUrl)} alt="" style={{ position: 'absolute', inset: 0, width: '100%', height: '100%', objectFit: 'cover' }} onError={(e) => { e.currentTarget.style.display = 'none'; }} />}
  </div>
);

export const ago = (iso: string): string => {
  const s = Math.max(0, (Date.now() - new Date(iso).getTime()) / 1000);
  if (s < 60) return 'just now';
  if (s < 3600) return `${Math.floor(s / 60)} min ago`;
  if (s < 86400) return `${Math.floor(s / 3600)} h ago`;
  if (s < 7 * 86400) return `${Math.floor(s / 86400)} d ago`;
  return new Date(iso).toLocaleDateString('en-PH', { month: 'short', day: 'numeric' });
};

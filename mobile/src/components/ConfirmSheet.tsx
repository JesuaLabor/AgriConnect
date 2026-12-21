import React from 'react';
import { Sheet } from './Sheet';
import { Spinner } from './Spinner';

/** "Are you sure?" before something that cannot be undone. The confirm button has its own wording, so it is never confused with the button that opened it. */
export const ConfirmSheet: React.FC<{ title: string; text: string; confirmLabel: string; cancelLabel?: string; busy?: boolean; onConfirm: () => void; onClose: () => void }> = ({ title, text, confirmLabel, cancelLabel = 'Go back', busy, onConfirm, onClose }) => (
  <Sheet title={title} onClose={onClose}>
    <div style={{ padding: '0 16px 16px' }}>
      <p className="empty-desc" style={{ fontSize: 14, marginBottom: 12 }}>{text}</p>
      <button type="button" className="btn btn-primary" disabled={busy} onClick={onConfirm}>{busy ? <Spinner size={20} /> : confirmLabel}</button>
      <button type="button" className="btn btn-secondary" onClick={onClose}>{cancelLabel}</button>
    </div>
  </Sheet>
);

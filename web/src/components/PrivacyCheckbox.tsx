import React from 'react';

/** "I have read and accept the privacy notice" with a link to it. Required by sign-up and by accepting an invitation. */
export const PrivacyCheckbox: React.FC<{ id: string; checked: boolean; onChange: (v: boolean) => void }> = ({ id, checked, onChange }) => (
  // The box is 22 px and the whole row is at least 44 px tall, so it is easy to hit with a thumb.
  <div style={{ display: 'flex', gap: 10, alignItems: 'flex-start', margin: '0 0 8px', fontSize: 13, lineHeight: 1.5, minHeight: 44 }}>
    <input id={id} type="checkbox" checked={checked} onChange={(e) => onChange(e.target.checked)} style={{ width: 22, height: 22, margin: '11px 0 0', flexShrink: 0, cursor: 'pointer' }} />
    <label htmlFor={id} style={{ padding: '10px 0', cursor: 'pointer' }}>
      I have read and accept the{' '}
      <a href="/privacy" target="_blank" rel="noopener noreferrer">privacy notice</a>
    </label>
  </div>
);

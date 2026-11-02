import React from 'react';

/** "I have read and accept the privacy notice" with a link to it. Required by sign-up and by accepting an invitation. */
export const PrivacyCheckbox: React.FC<{ id: string; checked: boolean; onChange: (v: boolean) => void }> = ({ id, checked, onChange }) => (
  <div style={{ display: 'flex', gap: 10, alignItems: 'flex-start', margin: '4px 0 16px', fontSize: 14, lineHeight: 1.5 }}>
    <input id={id} type="checkbox" checked={checked} onChange={(e) => onChange(e.target.checked)} style={{ marginTop: 3, width: 20, height: 20, flex: '0 0 auto' }} />
    <label htmlFor={id}>
      I have read and accept the{' '}
      <a href="/privacy" target="_blank" rel="noopener noreferrer">privacy notice</a>
    </label>
  </div>
);

import React from 'react';

/** "I have read and accept the privacy notice" with a link to it. Required by sign-up and by accepting an invitation. */
export const PrivacyCheckbox: React.FC<{ id: string; checked: boolean; onChange: (v: boolean) => void }> = ({ id, checked, onChange }) => (
  <div style={{ display: 'flex', gap: 10, alignItems: 'center', margin: '4px 0 16px', minHeight: 44, fontSize: 14, lineHeight: 1.5 }}>
    <input id={id} type="checkbox" checked={checked} onChange={(e) => onChange(e.target.checked)} style={{ width: 24, height: 24, flex: '0 0 auto' }} />
    <label htmlFor={id} style={{ flex: 1, minHeight: 44, display: 'flex', alignItems: 'center' }}><span>
      I have read and accept the{' '}
      <a href="/privacy" target="_blank" rel="noopener noreferrer"><span style={{ display: 'inline-block', padding: '12px 0' }}>privacy notice</span></a></span>
    </label>
  </div>
);

import React from 'react';

/** Shown when a load failed, so a failure never looks like "nothing there". */
export const LoadError: React.FC<{ message?: string; onRetry: () => void }> = ({ message, onRetry }) => (
  <div
    role="alert"
    style={{
      border: '1px solid var(--color-error-border)', background: 'var(--color-error-bg)', color: 'var(--color-text)',
      borderRadius: 14, padding: '16px 18px', display: 'flex', gap: 12, alignItems: 'center',
      flexWrap: 'wrap', justifyContent: 'space-between', margin: '12px 0',
    }}
  >
    <p style={{ margin: 0, fontWeight: 600 }}>{message || 'We could not load this. Check your connection and try again.'}</p>
    <button type="button" className="btn btn-secondary" style={{ minHeight: 44 }} onClick={onRetry}>Try again</button>
  </div>
);

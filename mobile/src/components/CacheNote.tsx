import React from 'react';

/** Says so when what is on screen is a saved copy, and from when. */
export const CacheNote: React.FC<{ savedAt: number | null }> = ({ savedAt }) => savedAt === null ? null : (
  <div className="empty-desc" role="status" style={{ padding: '6px 16px' }}>
    Saved copy from {new Date(savedAt).toLocaleString('en-PH', { month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit' })}. You are offline or the server did not answer.
  </div>
);

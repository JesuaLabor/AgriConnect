import React from 'react';

const TONES: Record<string, string> = { good: '#166534', warn: '#854d0e', bad: '#991b1b', info: '#1e40af' };

/** Status as words (colour is only a hint, so it is never the only signal). */
export const StatusPill: React.FC<{ text: string; tone?: keyof typeof TONES }> = ({ text, tone = 'info' }) => (
  <span className="badge" style={{ color: TONES[tone], border: `1px solid ${TONES[tone]}`, background: 'transparent', fontSize: 12 }}>{text}</span>
);

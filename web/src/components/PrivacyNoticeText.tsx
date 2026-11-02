import React from 'react';

/** The privacy notice from the server: lines starting with "# " are headings, the rest are paragraphs (plain text, never HTML). */
export const PrivacyNoticeText: React.FC<{ text: string }> = ({ text }) => (
  <div style={{ fontSize: 14, lineHeight: 1.6 }}>
    {text.split('\n').filter((l) => l.trim()).map((line, i) =>
      line.startsWith('# ')
        ? <h2 key={i} style={{ fontSize: 16, fontWeight: 800, margin: '18px 0 6px' }}>{line.slice(2)}</h2>
        : <p key={i} style={{ margin: '0 0 8px' }}>{line}</p>)}
  </div>
);

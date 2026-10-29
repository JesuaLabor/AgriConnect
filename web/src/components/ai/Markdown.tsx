import React from 'react';

// A small markdown renderer for the assistant's answers. It builds React elements and never sets HTML, so nothing the
// model (or text it was shown) writes can become markup. Links must be http(s) and open in a new tab; images are not loaded.

const SAFE_LINK = /^https?:\/\/[^\s]+$/i;

const inline = (text: string, keyBase: string): React.ReactNode[] => {
  const out: React.ReactNode[] = [];
  const re = /(\*\*([^*]+)\*\*|`([^`]+)`|\*([^*\s][^*]*)\*|\[([^\]]+)\]\(([^)\s]+)\))/g;
  let last = 0;
  let m: RegExpExecArray | null;
  let i = 0;
  while ((m = re.exec(text)) !== null) {
    if (m.index > last) out.push(text.slice(last, m.index));
    const key = `${keyBase}-${i++}`;
    if (m[2] !== undefined) out.push(<strong key={key}>{m[2]}</strong>);
    else if (m[3] !== undefined) out.push(<code key={key} style={{ background: 'rgba(100,116,139,0.18)', padding: '1px 5px', borderRadius: 5, fontSize: '0.92em' }}>{m[3]}</code>);
    else if (m[4] !== undefined) out.push(<em key={key}>{m[4]}</em>);
    else if (SAFE_LINK.test(m[6])) out.push(<a key={key} href={m[6]} target="_blank" rel="noopener noreferrer">{m[5]}</a>);
    else out.push(m[5]); // an unsafe link is shown as its text only
    last = m.index + m[0].length;
  }
  if (last < text.length) out.push(text.slice(last));
  return out;
};

export const Markdown: React.FC<{ text: string }> = ({ text }) => {
  const lines = text.replace(/\r/g, '').split('\n');
  const blocks: React.ReactNode[] = [];
  let i = 0;
  let n = 0;
  while (i < lines.length) {
    const line = lines[i];
    if (line.trim() === '') {
      i++;
      continue;
    }
    if (line.startsWith('```')) {
      const code: string[] = [];
      i++;
      while (i < lines.length && !lines[i].startsWith('```')) code.push(lines[i++]);
      i++;
      blocks.push(<pre key={n++} style={{ background: 'rgba(100,116,139,0.15)', padding: 10, borderRadius: 8, overflowX: 'auto', fontSize: 12.5, margin: '6px 0' }}><code>{code.join('\n')}</code></pre>);
      continue;
    }
    const heading = /^(#{1,3})\s+(.*)$/.exec(line);
    if (heading) {
      blocks.push(<div key={n++} style={{ fontWeight: 800, margin: '8px 0 2px', fontSize: heading[1].length === 1 ? 16 : 14.5 }}>{inline(heading[2], `h${n}`)}</div>);
      i++;
      continue;
    }
    if (/^\s*([-*]|\d+\.)\s+/.test(line)) {
      const ordered = /^\s*\d+\./.test(line);
      const items: string[] = [];
      while (i < lines.length && /^\s*([-*]|\d+\.)\s+/.test(lines[i])) items.push(lines[i++].replace(/^\s*([-*]|\d+\.)\s+/, ''));
      const Tag = ordered ? 'ol' : 'ul';
      blocks.push(<Tag key={n++} style={{ margin: '4px 0', paddingLeft: 22 }}>{items.map((it, k) => <li key={k}>{inline(it, `l${n}-${k}`)}</li>)}</Tag>);
      continue;
    }
    const para: string[] = [];
    while (i < lines.length && lines[i].trim() !== '' && !lines[i].startsWith('```') && !/^(#{1,3})\s+/.test(lines[i]) && !/^\s*([-*]|\d+\.)\s+/.test(lines[i])) para.push(lines[i++]);
    blocks.push(<p key={n++} style={{ margin: '4px 0', lineHeight: 1.55, overflowWrap: 'anywhere' }}>{para.map((p, k) => <React.Fragment key={k}>{k > 0 && <br />}{inline(p, `p${n}-${k}`)}</React.Fragment>)}</p>);
  }
  return <div>{blocks}</div>;
};

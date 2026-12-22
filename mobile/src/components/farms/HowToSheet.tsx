import React, { useState } from 'react';
import { Sheet } from '../Sheet';
import { Icon } from '../Icon';
import { F } from '../../screens/farms/strings';

const SEEN = 'agri_farm_howto_seen'; // per phone, not personal data
export const howToSeen = (): boolean => { try { return localStorage.getItem(SEEN) === '1'; } catch { return false; } };
export const markHowToSeen = (): void => { try { localStorage.setItem(SEEN, '1'); } catch { /* storage blocked: it will show again */ } };

const G = 'var(--green-700, #15803d)';
const L = 'var(--color-border, #cbd5e1)';
const P = ({ children }: { children: React.ReactNode }) => (
  <svg viewBox="0 0 160 90" width="160" height="90" aria-hidden="true" focusable="false" style={{ display: 'block', margin: '0 auto 8px' }}>
    <rect x="1" y="1" width="158" height="88" rx="12" fill="var(--color-surface, #f8fafc)" stroke={L} strokeWidth="2" />{children}
  </svg>
);
const PICTURES = [
  <P key="1"><circle cx="70" cy="40" r="22" fill="none" stroke={G} strokeWidth="5" /><path d="M86 56l22 20" stroke={G} strokeWidth="6" strokeLinecap="round" /><circle cx="70" cy="40" r="5" fill={G} /></P>,
  <P key="2"><path d="M40 62l18-36 52 8 12 34z" fill="none" stroke={G} strokeWidth="4" strokeDasharray="6 5" />{[[40, 62], [58, 26], [110, 34], [122, 68]].map(([x, y]) => <circle key={x} cx={x} cy={y} r="7" fill={G} />)}</P>,
  <P key="3"><path d="M40 62l18-36 52 8 12 34z" fill="var(--green-100, #dcfce7)" stroke={G} strokeWidth="4" /><path d="M70 44l8 8 16-18" fill="none" stroke={G} strokeWidth="6" strokeLinecap="round" strokeLinejoin="round" /></P>,
];

/** Three plain steps with a picture each. Skip and Next both count as seen. */
export const HowToSheet: React.FC<{ onClose: () => void }> = ({ onClose }) => {
  const [i, setI] = useState(0);
  const last = i === F.howSteps.length - 1;
  const finish = () => { markHowToSeen(); onClose(); };
  const step = F.howSteps[i];
  return (
    <Sheet title={F.howTitle} onClose={finish}>
      <div style={{ padding: '0 16px 16px' }}>
        {PICTURES[i]}
        <p className="pf-meta" role="status" aria-live="polite" style={{ margin: 0 }}>{F.howStep(i + 1, F.howSteps.length)}</p>
        <h2 className="pf-title" style={{ marginTop: 2 }}>{step.title}</h2>
        <p className="empty-desc" style={{ fontSize: 15 }}>{step.text}</p>
        {last
          ? <button type="button" className="btn btn-primary" onClick={finish}>{F.howDone}</button>
          : <button type="button" className="btn btn-primary" onClick={() => setI(i + 1)}>{F.howNext} <Icon name="next" /></button>}
        {!last && <button type="button" className="btn btn-secondary" onClick={finish}>{F.howSkip}</button>}
      </div>
    </Sheet>
  );
};

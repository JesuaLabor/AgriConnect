import React, { useState } from 'react';
import { Modal } from '../tenant/TenantUi';

const STEPS: { title: string; text: string; picture: React.ReactNode }[] = [
  {
    title: 'Find your place',
    text: 'Type your barangay or town in the place search, then move the map until you see your farm.',
    picture: (
      <>
        <rect x="14" y="14" width="132" height="22" rx="11" fill="none" stroke="currentColor" strokeWidth="3" />
        <circle cx="128" cy="25" r="6" fill="none" stroke="currentColor" strokeWidth="3" />
        <path d="M30 90 L60 60 L90 80 L120 52 L150 88 Z" fill="var(--color-primary)" opacity="0.35" />
        <path d="M80 58 a10 10 0 1 1 20 0 c0 9 -10 20 -10 20 s-10 -11 -10 -20z" fill="var(--color-primary)" />
      </>
    ),
  },
  {
    title: 'Mark each corner',
    text: 'Mark each corner of your farm on the map, going around the edge in order. Drag a corner to move it. Undo takes the last one back.',
    picture: (
      <>
        <path d="M40 90 L52 36 L120 28 L134 84 Z" fill="var(--color-primary)" opacity="0.3" stroke="var(--color-primary)" strokeWidth="3" strokeLinejoin="round" />
        {[[40, 90], [52, 36], [120, 28], [134, 84]].map(([x, y]) => <circle key={`${x}${y}`} cx={x} cy={y} r="7" fill="var(--color-surface)" stroke="var(--color-primary)" strokeWidth="4" />)}
      </>
    ),
  },
  {
    title: 'Check the size and save',
    text: 'The size in hectares shows under the map. Give the farm a name and save it. It stays private until you choose to send it to your municipality.',
    picture: (
      <>
        <path d="M24 70 L34 30 L84 24 L94 64 Z" fill="var(--color-primary)" opacity="0.3" stroke="var(--color-primary)" strokeWidth="3" strokeLinejoin="round" />
        <text x="110" y="46" fontSize="16" fontWeight="800" fill="currentColor">0.8 ha</text>
        <rect x="100" y="62" width="50" height="26" rx="13" fill="var(--color-primary)" />
        <path d="M113 75 l7 7 l13 -14" fill="none" stroke="var(--color-surface)" strokeWidth="3.5" strokeLinecap="round" strokeLinejoin="round" />
      </>
    ),
  },
];

/** The 3-step "how to mark your farm" walkthrough. `onDone` runs on finish and on skip, so the caller can remember it was seen. */
export const HowToDialog: React.FC<{ onDone: () => void; /** First visit: the last button starts marking. */ first?: boolean }> = ({ onDone, first }) => {
  const [step, setStep] = useState(0);
  const s = STEPS[step];
  const last = step === STEPS.length - 1;
  return (
    <Modal
      title="How to mark your farm"
      subtitle={`Step ${step + 1} of ${STEPS.length}`}
      onClose={onDone}
      width={460}
      footer={() => (
        <>
          {step > 0 && <button type="button" className="btn btn-secondary" onClick={() => setStep(step - 1)}>Back</button>}
          {!last && <button type="button" className="btn btn-secondary" onClick={onDone}>Skip</button>}
          <button type="button" className="btn btn-primary" onClick={() => (last ? onDone() : setStep(step + 1))}>{last ? (first ? 'Start marking' : 'Got it') : 'Next'}</button>
        </>
      )}
    >
      <div className="farms-howto">
        <svg className="farms-howto-pic" viewBox="0 0 160 100" aria-hidden="true" focusable="false" style={{ color: 'var(--color-text)' }}>{s.picture}</svg>
        <div aria-live="polite">
          <h3 className="farms-label">{s.title}</h3>
          <p>{s.text}</p>
        </div>
      </div>
    </Modal>
  );
};

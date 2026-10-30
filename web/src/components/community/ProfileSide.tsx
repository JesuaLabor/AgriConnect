import React from 'react';
import { OPEN_TO_LABEL } from '../../types/profile';
import type { PublicProfile } from '../../types/profile';
import { Icon } from '../Icon';

/** The left column of a profile: what the person wrote about themselves, what they are open to, what they grow or sell, and where they are. */
export const ProfileAboutCard: React.FC<{ profile: PublicProfile; staff: boolean; offersLabel?: string; onEdit: () => void }> = ({ profile, staff, offersLabel, onEdit }) => {
  const place = [profile.barangay, profile.municipality, profile.province].filter(Boolean).join(', ');
  const since = new Date(profile.memberSince).toLocaleDateString('en-PH', { month: 'long', year: 'numeric' });
  return (
    <section className="pf-card pf-side-card" aria-label="About">
      <h2 className="pf-side-title">About</h2>
      {staff ? (
        <p className="pf-muted" style={{ margin: 0 }}>Staff profiles show only a name, photo, job title and municipality.</p>
      ) : profile.bio ? (
        <p style={{ margin: 0, whiteSpace: 'pre-wrap', overflowWrap: 'anywhere', lineHeight: 1.55 }}>{profile.bio}</p>
      ) : (
        <>
          <p className="pf-muted" style={{ margin: 0 }}>{profile.isMe ? 'Tell other members about yourself.' : 'Nothing written yet.'}</p>
          {profile.isMe && <button type="button" className="btn btn-secondary" style={{ marginTop: 10 }} onClick={onEdit}>Write about yourself</button>}
        </>
      )}

      {!staff && profile.openTo && profile.openTo.length > 0 && (
        <>
          <h3 className="pf-side-title" style={{ marginTop: 16 }}>Open to</h3>
          <div aria-label="Open to">{profile.openTo.map((c) => <span key={c} className="pf-open"><Icon name="approved" /> {OPEN_TO_LABEL[c] ?? c}</span>)}</div>
        </>
      )}

      {!staff && profile.crops && profile.crops.length > 0 && (
        <>
          <h3 className="pf-side-title" style={{ marginTop: 16 }}>{offersLabel ?? 'Crops'}</h3>
          <div>{profile.crops.map((c) => <span key={c} className="pf-chip">{c}</span>)}</div>
        </>
      )}

      {place && (
        <>
          <h3 className="pf-side-title" style={{ marginTop: 16 }}>Based in</h3>
          <div style={{ display: 'flex', gap: 8, alignItems: 'flex-start' }}><Icon name="government" /> <span>{place}</span></div>
        </>
      )}
      <div className="pf-muted" style={{ marginTop: 14 }}>Member since {since}</div>
    </section>
  );
};

/** For your own profile only, until it is complete: three things worth adding and a progress bar. */
export const FinishProfileCard: React.FC<{ profile: PublicProfile; onEdit: () => void; onPickCover: () => void }> = ({ profile, onEdit, onPickCover }) => {
  const todo = [
    { key: 'headline', label: 'Add a headline', done: !!(profile.settings?.headline || profile.headline), run: onEdit },
    { key: 'cover', label: 'Add a cover picture', done: !!profile.coverUrl, run: onPickCover },
    { key: 'bio', label: 'Write about yourself', done: !!(profile.settings?.bio || profile.bio), run: onEdit },
  ];
  const done = todo.filter((t) => t.done).length;
  if (done === todo.length) return null;
  return (
    <section className="pf-card pf-side-card" aria-label="Finish your profile">
      <h2 className="pf-side-title">Finish your profile</h2>
      <div style={{ fontWeight: 800 }}>{done} of {todo.length} done</div>
      <div className="pf-progress" role="progressbar" aria-valuemin={0} aria-valuemax={todo.length} aria-valuenow={done} aria-label="Profile progress"><span style={{ width: `${(done / todo.length) * 100}%` }} /></div>
      {todo.map((t) => (
        <div key={t.key} className="pf-todo">
          <span style={{ color: t.done ? '#16A34A' : 'var(--color-text-secondary, #64748B)', display: 'inline-flex' }}><Icon name={t.done ? 'approved' : 'dot'} /></span>
          <span style={{ textDecoration: t.done ? 'line-through' : 'none' }}>{t.label}</span>
          {!t.done && <button type="button" className="btn btn-secondary" style={{ padding: '4px 12px', fontSize: 13, minHeight: 36 }} onClick={t.run}>Add</button>}
        </div>
      ))}
    </section>
  );
};

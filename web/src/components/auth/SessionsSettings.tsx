import React, { useEffect, useState } from 'react';
import { api } from '../../api';
import type { SessionInfo } from '../../types/auth';

const when = (iso: string): string => new Date(iso).toLocaleString('en-PH', { dateStyle: 'medium', timeStyle: 'short' });

/** Settings box: the places the person is signed in, with sign-out for one of them or all the others. */
export const SessionsSettings: React.FC = () => {
  const [sessions, setSessions] = useState<SessionInfo[] | null>(null);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');

  const load = () => api.listSessions().then(setSessions).catch(() => setSessions(null));
  useEffect(() => { load(); }, []);

  const run = async (fn: () => Promise<void>) => {
    setBusy(true);
    setProblem('');
    try {
      await fn();
      await load();
    } catch {
      setProblem('Could not sign that device out. Please try again.');
    } finally {
      setBusy(false);
    }
  };

  if (!sessions) return null;
  const others = sessions.filter((s) => !s.current);
  return (
    <div className="settings-subbox" style={{ marginTop: 24, padding: 24, borderRadius: 16, backgroundColor: '#F7FAF7', border: '1.5px solid #D1E5D9' }}>
      <h3 className="settings-subbox-title" style={{ fontSize: 20, fontWeight: 800, color: '#0E4A27', margin: '0 0 8px' }}>Where you are signed in</h3>
      <ul aria-label="Signed-in devices" style={{ listStyle: 'none', padding: 0, margin: '0 0 12px' }}>
        {sessions.map((s) => (
          <li key={s.id} style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12, padding: '10px 0', borderBottom: '1px solid #D1E5D9' }}>
            <span>
              <strong>{s.device}</strong>{s.current ? ' (this device)' : ''}
              <span style={{ display: 'block', fontSize: 13 }}>Last active {when(s.lastUsedAt)}{s.ip ? ` · ${s.ip}` : ''}</span>
            </span>
            {!s.current && (
              <button type="button" className="btn btn-secondary" disabled={busy} aria-label={`Sign out ${s.device}`} onClick={() => run(() => api.revokeSession(s.id))}>Sign out</button>
            )}
          </li>
        ))}
      </ul>
      {problem && <div role="alert" style={{ color: '#DC2626', fontSize: 13, marginBottom: 8 }}>{problem}</div>}
      {others.length > 0 && <button type="button" className="btn btn-secondary" disabled={busy} onClick={() => run(api.revokeOtherSessions)}>Sign out everywhere else</button>}
    </div>
  );
};

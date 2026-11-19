import React, { useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { profileApi } from '../../api/profile';
import type { PersonResult } from '../../types/profile';
import { Modal } from '../tenant/TenantUi';
import { PersonAvatar } from './PersonAvatar';

const ROLE: Record<string, string> = { farmer: 'Farmer', buyer: 'Buyer', supplier: 'Supplier' };

/** Find a member by the start of their first or last name (at least 3 letters). */
export const FindPeopleModal: React.FC<{ onClose: () => void }> = ({ onClose }) => {
  const [q, setQ] = useState('');
  const [results, setResults] = useState<PersonResult[] | null>(null);
  const [problem, setProblem] = useState('');

  useEffect(() => {
    const text = q.trim();
    if (text.length < 3) {
      setResults(null);
      setProblem('');
      return;
    }
    let live = true;
    const timer = setTimeout(() => {
      profileApi.people(text)
        .then((r) => { if (live) { setResults(r); setProblem(''); } })
        .catch((e) => { if (live) { setResults(null); setProblem(e?.response?.data?.error || 'Could not search right now.'); } });
    }, 300);
    return () => { live = false; clearTimeout(timer); };
  }, [q]);

  return (
    <Modal title="Find people" subtitle="Type at least 3 letters of a first or last name." onClose={onClose} width={520}>
      <label htmlFor="fp-q" style={{ position: 'absolute', width: 1, height: 1, overflow: 'hidden', clip: 'rect(0 0 0 0)' }}>Name</label>
      <input id="fp-q" className="form-input" autoFocus value={q} maxLength={40} placeholder="Name" onChange={(e) => setQ(e.target.value)} />
      {problem && <p role="alert" style={{ color: '#991B1B', fontSize: 13 }}>{problem}</p>}
      {results && results.length === 0 && <p role="status" style={{ marginTop: 12 }}>Nobody found with that name.</p>}
      <ul style={{ listStyle: 'none', margin: '12px 0 0', padding: 0, display: 'grid', gap: 10 }}>
        {(results ?? []).map((p) => (
          <li key={p.id}>
            <Link to={`/community/profile/${p.id}`} onClick={onClose} style={{ display: 'flex', alignItems: 'center', gap: 12, textDecoration: 'none', color: 'inherit', padding: 6, borderRadius: 12 }}>
              <PersonAvatar name={p.name} photoUrl={p.photoUrl} size={44} userId={p.id} />
              <span style={{ minWidth: 0 }}>
                <span style={{ display: 'block', fontWeight: 800 }}>{p.name}</span>
                <span style={{ display: 'block', fontSize: 13, color: 'var(--color-text-secondary, #64748B)' }}>
                  {ROLE[p.role] ?? p.role}{p.municipality ? ` · ${p.municipality}` : ''}{p.headline ? ` · ${p.headline}` : ''}
                </span>
              </span>
            </Link>
          </li>
        ))}
      </ul>
    </Modal>
  );
};

import React, { useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { communityApi } from '../api/community';
import { Avatar } from '../components/community/Sheet';
import { Icon } from '../components/Icon';
import { Spinner } from '../components/Spinner';
import type { PersonResult } from '../types/app';

const ROLE: Record<string, string> = { farmer: 'Farmer', buyer: 'Buyer', supplier: 'Supplier' };

/** Find members by name (three letters or more). Blocked people and profiles limited to another municipality never show. */
export const PeopleScreen: React.FC = () => {
  const navigate = useNavigate();
  const [q, setQ] = useState('');
  const [results, setResults] = useState<PersonResult[] | null>(null);
  const [failed, setFailed] = useState(false);
  const term = q.trim();

  useEffect(() => {
    if (term.length < 3) { setResults(null); setFailed(false); return; }
    let live = true;
    const t = setTimeout(() => {
      communityApi.people(term).then((r) => { if (live) { setResults(r); setFailed(false); } }).catch(() => { if (live) setFailed(true); });
    }, 300);
    return () => { live = false; clearTimeout(t); };
  }, [term]);

  return (
    <div>
      <div className="top-bar">
        <button className="back-btn" onClick={() => navigate(-1)}><span aria-hidden="true">←</span> Back</button>
        <div className="top-bar-title">Find people</div>
        <span style={{ width: 60 }} />
      </div>
      <div className="scroll-content">
        <input className="input" type="search" aria-label="Search people by name" placeholder="Search by name (3 letters or more)" value={q} onChange={(e) => setQ(e.target.value)} autoFocus />
        <div style={{ height: 12 }} />
        {failed ? (
          <div className="empty-card"><div className="empty-title">The search could not be completed</div></div>
        ) : term.length < 3 ? (
          <div className="mp-muted">Type at least three letters of a name.</div>
        ) : results === null ? (
          <Spinner />
        ) : results.length === 0 ? (
          <div className="empty-card"><div className="empty-icon"><Icon name="search" /></div><div className="empty-title">No one found</div></div>
        ) : (
          results.map((r) => (
            <button key={r.id} type="button" className="community-card person-row" onClick={() => navigate(`/people/${r.id}`)}>
              <Avatar name={r.name} photoUrl={r.photoUrl} size={44} />
              <div style={{ textAlign: 'left' }}>
                <div className="author-name">{r.name}</div>
                <div className="author-role">{ROLE[r.role] ?? r.role}{r.municipality ? ` · ${r.municipality}` : ''}</div>
                {r.headline && <div className="mp-muted">{r.headline}</div>}
              </div>
            </button>
          ))
        )}
      </div>
    </div>
  );
};

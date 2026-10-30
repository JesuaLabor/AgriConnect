import React, { useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { api } from '../api';
import type { FieldGuide } from '../types/app';
import { Spinner } from '../components/Spinner';
import { Icon } from '../components/Icon';

const TOPICS: Record<string, string> = { pest: 'Pest & disease', crop: 'Crop care', soil: 'Soil & fertilizer', water: 'Water & irrigation', postharvest: 'Post-harvest' };
const API_URL = import.meta.env.VITE_API_URL || '';
const img = (p?: string) => (!p ? '' : p.startsWith('http') || p.startsWith('data:') ? p : `${API_URL}${p}`);

/** Learn & Field Guides, read-only (writing and publishing are on the web app). */
export const GuidesScreen: React.FC = () => {
  const navigate = useNavigate();
  const [guides, setGuides] = useState<FieldGuide[] | null>(null);
  const [failed, setFailed] = useState(false);
  const [open, setOpen] = useState<FieldGuide | null>(null);
  const [q, setQ] = useState('');

  useEffect(() => {
    api.listGuides().then((l) => setGuides(l.filter((g) => g.status === 'published'))).catch(() => setFailed(true));
  }, []);

  const needle = q.trim().toLowerCase();
  const shown = (guides ?? []).filter((g) => !needle || g.title.toLowerCase().includes(needle) || g.summary.toLowerCase().includes(needle));

  return (
    <div>
      <div className="top-bar">
        <button className="back-btn" onClick={() => (open ? setOpen(null) : navigate(-1))}><span aria-hidden="true">←</span> Back</button>
        <div className="top-bar-title">{open ? 'Guide' : 'Field Guides'}</div>
        <span style={{ width: 60 }} />
      </div>

      <div className="scroll-content">
        {open ? (
          <div className="mp-card" style={{ padding: 16 }}>
            {open.coverUrl && <img src={img(open.coverUrl)} alt="" style={{ width: '100%', borderRadius: 12, marginBottom: 12 }} />}
            <h1 className="mp-name">{open.title}</h1>
            <div className="mp-muted">{TOPICS[open.topic] ?? open.topic} · {open.readMinutes} min · By {open.authorName}{open.authorPosition ? `, ${open.authorPosition}` : ''}</div>
            <p style={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{open.overview}</p>
            {open.materials.length > 0 && (<><div className="mp-section">What you need</div><ul>{open.materials.map((m, i) => <li key={i}>{m}</li>)}</ul></>)}
            <div className="mp-section">Steps</div>
            {open.steps.map((s, i) => (
              <div key={i} style={{ margin: '10px 0' }}>
                <strong>{i + 1}. {s.title}</strong>
                <div style={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{s.details}</div>
              </div>
            ))}
            {open.warning && <div style={{ marginTop: 12, padding: 12, borderRadius: 12, background: '#FEF2F2', color: '#7F1D1D' }}><strong><Icon name="warning" /> Safety warning</strong><div>{open.warning}</div></div>}
          </div>
        ) : failed ? (
          <div className="empty-card"><div className="empty-title">Guides could not be loaded</div></div>
        ) : guides === null ? (
          <Spinner />
        ) : (
          <>
            <input className="form-input" style={{ marginBottom: 12 }} value={q} onChange={(e) => setQ(e.target.value)} placeholder="Search guides" aria-label="Search guides" />
            {shown.length === 0 && <div className="empty-card"><div className="empty-title">No guides found</div></div>}
            {shown.map((g) => (
              <button key={g.id} className="community-card" style={{ width: '100%', textAlign: 'left' }} onClick={() => setOpen(g)}>
                <div className="mp-muted">{TOPICS[g.topic] ?? g.topic} · {g.readMinutes} min</div>
                <div className="post-title">{g.title}</div>
                <div>{g.summary}</div>
                <div className="mp-muted" style={{ marginTop: 4 }}>By {g.authorName}</div>
              </button>
            ))}
          </>
        )}
      </div>
    </div>
  );
};

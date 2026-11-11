import React, { useCallback, useEffect, useMemo, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Icon } from '../../Icon';
import { getImageUrl } from '../../../api';
import { guidesApi } from '../../../api/guides';
import { useAuth } from '../../../contexts/AuthContext';
import { useToast } from '../../../contexts/ToastContext';
import { hasPermission, PERM } from '../../../utils/roles';
import { GUIDE_TOPICS, languageLabel, topicLabel } from '../../../types/guide';
import type { Guide } from '../../../types/guide';
import { GuideReader } from './GuideReader';

const STATUS_LABEL = { draft: 'Draft', published: 'Published', archived: 'Archived' } as const;

/** The "Learn & Field Guides" tab: search, filter, read; and, for people who may publish, write and manage. */
export const GuidesPanel: React.FC = () => {
  const { user } = useAuth();
  const toast = useToast();
  const navigate = useNavigate();
  const canWrite = hasPermission(user, PERM.guidesManage);
  const [guides, setGuides] = useState<Guide[] | null>(null);
  const [failed, setFailed] = useState(false);
  const [q, setQ] = useState('');
  const [topic, setTopic] = useState('all');
  const [view, setView] = useState<'published' | 'mine'>('published');
  const [reading, setReading] = useState<Guide | null>(null);

  const load = useCallback(async () => {
    try {
      setGuides(await guidesApi.list());
      setFailed(false);
    } catch {
      setFailed(true);
    }
  }, []);
  useEffect(() => { load(); }, [load]);

  const shown = useMemo(() => {
    const needle = q.trim().toLowerCase();
    return (guides ?? []).filter((g) =>
      (view === 'published' ? g.status === 'published' : g.canEdit) &&
      (topic === 'all' || g.topic === topic) &&
      (!needle || [g.title, g.summary, g.authorName].some((s) => s.toLowerCase().includes(needle))));
  }, [guides, q, topic, view]);

  const act = async (fn: () => Promise<Guide>, done: string) => {
    try {
      await fn();
      toast.success(done, '');
      load();
    } catch (e) {
      toast.error('Could not save', (e as { response?: { data?: { error?: string } } }).response?.data?.error ?? 'Please try again.');
    }
  };

  return (
    <div>
      <div className="card" style={{ padding: 20, marginBottom: 24, display: 'grid', gap: 14 }}>
        <div style={{ display: 'flex', gap: 12, flexWrap: 'wrap', alignItems: 'center' }}>
          <div style={{ position: 'relative', flex: '1 1 260px' }}>
            <span style={{ position: 'absolute', left: 14, top: '50%', transform: 'translateY(-50%)', color: '#94a3b8' }}><Icon name="search" /></span>
            <input className="form-input" style={{ paddingLeft: 40 }} value={q} onChange={(e) => setQ(e.target.value)} placeholder="Search guides, pests, crops..." aria-label="Search guides" />
          </div>
          {canWrite && (
            <button type="button" className="btn btn-primary" data-guide="write-guide" onClick={() => navigate('/community/guides/new')}><Icon name="plus" /> Write a guide</button>
          )}
        </div>
        <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
          {[{ key: 'all', label: 'All topics' }, ...GUIDE_TOPICS].map((t) => (
            <button key={t.key} type="button" aria-pressed={topic === t.key} onClick={() => setTopic(t.key)} className={`guides-category-chip ${topic === t.key ? 'active' : ''}`}>{t.label}</button>
          ))}
        </div>
        {canWrite && (
          <div className="community-feed-switch" role="group" aria-label="Which guides">
            <button type="button" aria-pressed={view === 'published'} onClick={() => setView('published')}>All guides</button>
            <button type="button" aria-pressed={view === 'mine'} onClick={() => setView('mine')}>Manage</button>
          </div>
        )}
      </div>

      {failed ? (
        <div className="card" style={{ padding: 32, textAlign: 'center' }}>
          <p>The guides could not be loaded.</p>
          <button type="button" className="btn btn-secondary" onClick={load}>Try again</button>
        </div>
      ) : guides === null ? (
        <div className="card" role="status" style={{ padding: 32, textAlign: 'center' }}>Loading guides...</div>
      ) : shown.length === 0 ? (
        <div className="card" style={{ padding: 40, textAlign: 'center' }}>
          <div style={{ fontSize: 20, fontWeight: 800, marginBottom: 6 }}>{view === 'mine' ? 'No guides to manage yet' : 'No guides found'}</div>
          <p style={{ margin: 0 }}>{canWrite ? 'Write the first guide for your municipality.' : 'Try another search or topic.'}</p>
        </div>
      ) : (
        <div className="guides-grid">
          {shown.map((g) => (
            <article key={g.id} className="card guide-catalog-card" style={{ padding: 0, overflow: 'hidden', display: 'flex', flexDirection: 'column' }}>
              {g.coverUrl && <img loading="lazy" decoding="async" src={getImageUrl(g.coverUrl)} alt="" style={{ width: '100%', height: 150, objectFit: 'cover' }} />}
              <div style={{ padding: 20, display: 'flex', flexDirection: 'column', gap: 10, flex: 1 }}>
                <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', fontSize: 13, fontWeight: 700 }}>
                  <span>{topicLabel(g.topic)}</span>
                  <span aria-hidden="true">·</span>
                  <span>{languageLabel(g.language)}</span>
                  <span aria-hidden="true">·</span>
                  <span><Icon name="timer" /> {g.readMinutes} min</span>
                  {g.status !== 'published' && <span className="badge">{STATUS_LABEL[g.status]}</span>}
                </div>
                <h3 style={{ margin: 0, fontSize: 20 }}>{g.title}</h3>
                <div style={{ fontSize: 13, color: 'var(--color-text-secondary, #525450)' }}>
                  By {g.authorName}{g.authorPosition ? `, ${g.authorPosition}` : ''}{g.scope === 'municipality' && g.municipality ? ` · ${g.municipality}` : ''}
                </div>
                <p style={{ margin: 0, flex: 1 }}>{g.summary}</p>
                <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                  <button type="button" className="btn btn-primary" onClick={() => setReading(g)}>Read guide</button>
                  {view === 'mine' && g.canEdit && (
                    <>
                      {g.status !== 'archived' && <button type="button" className="btn btn-secondary" onClick={() => navigate(`/community/guides/${g.id}/edit`)}><Icon name="edit" /> Edit</button>}
                      {g.status !== 'published' && <button type="button" className="btn btn-secondary" onClick={() => act(() => guidesApi.publish(g.id), 'Guide published')}>Publish</button>}
                      {g.status !== 'archived' && <button type="button" className="btn btn-secondary" onClick={() => act(() => guidesApi.archive(g.id), 'Guide archived')}><Icon name="archive" /> Archive</button>}
                    </>
                  )}
                </div>
              </div>
            </article>
          ))}
        </div>
      )}

      {reading && <GuideReader guide={reading} onClose={() => setReading(null)} />}
    </div>
  );
};

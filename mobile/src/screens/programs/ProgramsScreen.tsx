import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useNavigate, useParams } from 'react-router-dom';
import { useAuth } from '../../contexts/AuthContext';
import { useOffline } from '../../contexts/OfflineContext';
import { CacheNote } from '../../components/CacheNote';
import { Spinner } from '../../components/Spinner';
import { StatusPill } from '../../components/StatusPill';
import { Icon } from '../../components/Icon';
import { programsApi, reasonOf } from '../../api/programs';
import type { GovernmentProgram, ProgramApplication } from '../../types/program';
import { FarmerOnly } from '../FarmerOnly';
import { loadApplications, loadPrograms } from './data';
import { STATUS_WORDS, T } from './strings';
import { closingSoon, deadlineLine, forMyTown, isOpen, isPast, statusIcon, tone } from './util';
import '../pf.css';

type Chip = 'open' | 'applied' | 'soon';
const CHIPS: { id: Chip; label: string }[] = [{ id: 'open', label: 'Open' }, { id: 'applied', label: 'Applied' }, { id: 'soon', label: 'Closing in 14 days' }];

export const AppliedPill: React.FC<{ app: ProgramApplication }> = ({ app }) => (
  <span style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}><Icon name={statusIcon(app.status)} /><StatusPill text={STATUS_WORDS[app.status]} tone={tone(app.status)} /></span>
);

function useProgramsData() {
  const [programs, setPrograms] = useState<GovernmentProgram[] | null>(null);
  const [apps, setApps] = useState<ProgramApplication[]>([]);
  const [savedAt, setSavedAt] = useState<number | null>(null);
  const [error, setError] = useState('');
  const load = useCallback(() => {
    setError(''); setPrograms(null);
    Promise.all([loadPrograms(), loadApplications().catch(() => null)])
      .then(([p, a]) => { setPrograms(p.data); setSavedAt(p.savedAt ?? a?.savedAt ?? null); setApps(a?.data ?? []); })
      .catch(async (e) => setError((await reasonOf(e)) || T.loadFailed));
  }, []);
  useEffect(load, [load]);
  return { programs, apps, savedAt, error, load };
}

const Card: React.FC<{ p: GovernmentProgram; app?: ProgramApplication; canList: boolean; onOpen: () => void }> = ({ p, app, canList, onOpen }) => {
  const navigate = useNavigate();
  const isList = p.type === 'beneficiary_list';
  return (
    <li className="pf-card" style={{ listStyle: 'none' }}>
      <h2 className="pf-title">{p.title}</h2>
      <div className="pf-meta">{p.agency}{p.municipality ? ` · ${p.municipality}` : ''}</div>
      {deadlineLine(p) && <div className="pf-meta">{deadlineLine(p)}</div>}
      <div className="pf-row">
        {isList ? (
          canList && p.list ? <button type="button" className="btn btn-primary" onClick={onOpen}><Icon name="list" /> {T.viewList}</button>
            : <span className="pf-meta">{T.listNotPosted}</span>
        ) : app ? (
          <><span className="pf-meta">Applied:</span> <AppliedPill app={app} /></>
        ) : isOpen(p) ? (
          <button type="button" className="btn btn-primary" onClick={() => navigate(`/programs/${p.id}/apply`)}>{T.apply}</button>
        ) : <StatusPill text={T.closed} tone="warn" />}
        <button type="button" className="btn btn-secondary" aria-label={`Details of ${p.title}`} onClick={onOpen}>Details</button>
      </div>
    </li>
  );
};

const ListViewer: React.FC<{ p: GovernmentProgram }> = ({ p }) => {
  const { isOnline } = useOffline();
  const [state, setState] = useState<'idle' | 'loading' | 'ready' | 'error'>('idle');
  const [msg, setMsg] = useState('');
  const [url, setUrl] = useState('');
  const urlRef = useRef('');
  const live = useRef(true);
  useEffect(() => { live.current = true; return () => { live.current = false; if (urlRef.current) URL.revokeObjectURL(urlRef.current); }; }, []); // release the file when leaving
  const fetchList = async () => {
    setState('loading'); setMsg('');
    try {
      const blob = await programsApi.downloadList(p.id);
      if (!live.current) return; // left while it downloaded: nothing was made, nothing to release
      if (urlRef.current) URL.revokeObjectURL(urlRef.current);
      const u = URL.createObjectURL(blob);
      urlRef.current = u; setUrl(u); setState('ready');
    } catch (e) { const m = (await reasonOf(e)) || T.listFailed; if (live.current) { setMsg(m); setState('error'); } }
  };
  return (
    <div className="pf-card">
      <h2 className="pf-title">Beneficiary list</h2>
      {p.list && <div className="pf-meta">{p.list.fileName} · updated {new Date(p.list.uploadedAt).toLocaleDateString('en-PH')}</div>}
      {state !== 'ready' && <button type="button" className="btn btn-primary" disabled={!isOnline || state === 'loading'} onClick={() => void fetchList()}>{T.viewList}</button>}
      {!isOnline && <p className="pf-meta" role="status">{T.offlineList}</p>}
      {state === 'loading' && <p className="pf-meta" role="status">{T.listLoading}</p>}
      {state === 'error' && <div className="pf-note pf-note--bad" role="alert">{msg}</div>}
      {state === 'ready' && (
        <div className="pf-actions">
          <a className="btn btn-primary" href={url} target="_blank" rel="noopener noreferrer" style={{ textDecoration: 'none' }}>Open</a>
          <a className="btn btn-secondary" href={url} download={p.list?.fileName || 'list.pdf'} style={{ textDecoration: 'none' }}>Download</a>
        </div>
      )}
    </div>
  );
};

const Detail: React.FC<{ p: GovernmentProgram; app?: ProgramApplication }> = ({ p, app }) => {
  const navigate = useNavigate();
  const isList = p.type === 'beneficiary_list';
  return (
    <>
      <div className="pf-card">
        <h1 className="pf-title">{p.title}</h1>
        <div className="pf-meta">{p.agency}{p.municipality ? ` · ${p.municipality}` : ''}</div>
        {deadlineLine(p) && <div className="pf-meta">{deadlineLine(p)}</div>}
        <p style={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere', fontSize: 14 }}>{p.description}</p>
        {!isList && p.eligibilityCriteria?.length > 0 && <><div className="mp-section">Who can apply</div><ul className="pf-list">{p.eligibilityCriteria.map((c, i) => <li key={i}>{c}</li>)}</ul></>}
        {!isList && p.requiredDocuments?.length > 0 && <><div className="mp-section">What to bring</div><ul className="pf-list">{p.requiredDocuments.map((c, i) => <li key={i}>{c}</li>)}</ul></>}
        {p.requireVerifiedFarm && !isList && (
          <div className="pf-note pf-note--warn">{T.needsFarm} <button type="button" className="pf-link" onClick={() => navigate('/farms')}>{T.myFarms}</button></div>
        )}
        {!isList && (app ? (
          <div className="pf-row"><AppliedPill app={app} /><button type="button" className="btn btn-secondary" onClick={() => navigate('/programs/applications', { state: { id: app.id } })}>{T.seeApplication}</button></div>
        ) : isOpen(p) ? (
          <button type="button" className="btn btn-primary" onClick={() => navigate(`/programs/${p.id}/apply`)}>{T.apply}</button>
        ) : <StatusPill text={T.closed} tone="warn" />)}
        {isPast(p) && !app && !isList && <p className="pf-meta">The deadline has passed.</p>}
      </div>
      {isList && (p.list ? <ListViewer key={p.id} p={p} /> : <div className="pf-note" role="status">{T.listNotPosted}</div>)}
    </>
  );
};

const Inner: React.FC = () => {
  const { id } = useParams();
  const navigate = useNavigate();
  const { user } = useAuth();
  const { programs, apps, savedAt, error, load } = useProgramsData();
  const [q, setQ] = useState('');
  const [chip, setChip] = useState<Chip | null>(null);
  const appOf = useMemo(() => new Map(apps.map((a) => [a.programId, a])), [apps]);
  const mine = useMemo(() => (programs ?? []).filter((p) => forMyTown(p, user?.municipalityCode)), [programs, user?.municipalityCode]);
  const needle = q.trim().toLowerCase();
  const shown = mine.filter((p) => {
    if (needle && !`${p.title} ${p.agency} ${p.municipality ?? ''} ${p.description}`.toLowerCase().includes(needle)) return false;
    if (chip === 'open') return isOpen(p) || p.type === 'beneficiary_list';
    if (chip === 'applied') return appOf.has(p.id);
    if (chip === 'soon') return closingSoon(p);
    return true;
  });
  const one = id ? mine.find((p) => p.id === id) : undefined; // another town's program is "not available", same as an unknown id

  return (
    <div>
      <div className="top-bar">
        <button className="back-btn" onClick={() => (id ? navigate('/programs') : navigate('/dashboard'))}><span aria-hidden="true">←</span> {id ? 'Programs' : 'Home'}</button>
        <div className="top-bar-title">{id ? 'Program' : T.title}</div>
        <button className="back-btn" style={{ justifyContent: 'flex-end' }} onClick={() => navigate('/programs/applications')}>My applications</button>
      </div>
      <CacheNote savedAt={savedAt} />
      <div className="scroll-content">
        {error ? (
          <div className="pf-note pf-note--bad" role="alert">{error} <button type="button" className="pf-link" onClick={load}>{T.tryAgain}</button></div>
        ) : programs === null ? <Spinner /> : id ? (
          one ? <Detail p={one} app={appOf.get(one.id)} /> : <div className="empty-card" role="status"><div className="empty-title">{T.notAvailable}</div></div>
        ) : (
          <>
            <input className="input pf-search" type="search" aria-label={T.search} placeholder={T.search} value={q} onChange={(e) => setQ(e.target.value)} autoComplete="off" />
            <div className="chips-scroll" role="group" aria-label="Filter programs" style={{ padding: '0 0 10px' }}>
              {CHIPS.map((c) => <button key={c.id} type="button" className={`chip ${chip === c.id ? 'active' : ''}`} style={{ minHeight: 44 }} aria-pressed={chip === c.id} onClick={() => setChip(chip === c.id ? null : c.id)}>{c.label}</button>)}
            </div>
            <div className="sr-only" role="status" aria-live="polite">{shown.length} programs</div>
            {mine.length === 0 ? <div className="empty-card"><div className="empty-title">{T.empty}</div></div>
              : shown.length === 0 ? <div className="empty-card"><div className="empty-title">{T.noMatch}</div></div>
              : <ul style={{ margin: 0, padding: 0 }} aria-label="Programs">{shown.map((p) => <Card key={p.id} p={p} app={appOf.get(p.id)} canList onOpen={() => navigate(`/programs/${p.id}`)} />)}</ul>}
          </>
        )}
      </div>
    </div>
  );
};

export const ProgramsScreen: React.FC = () => <FarmerOnly title={T.title}><Inner /></FarmerOnly>;

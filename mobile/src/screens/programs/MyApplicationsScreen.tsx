import React, { useEffect, useState } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import { CacheNote } from '../../components/CacheNote';
import { Spinner } from '../../components/Spinner';
import { getImageUrl } from '../../api';
import { reasonOf } from '../../api/programs';
import type { ProgramApplication } from '../../types/program';
import { FarmerOnly } from '../FarmerOnly';
import { loadApplications } from './data';
import { AppliedPill } from './ProgramsScreen';
import { T } from './strings';
import { isCardLink, newestFirst } from './util';
import '../pf.css';

const Card: React.FC<{ a: ProgramApplication; open: boolean; online: boolean; onReload: () => void }> = ({ a, open, online, onReload }) => {
  const [expired, setExpired] = useState(false);
  const link = (a.submittedDocs ?? []).find(isCardLink);
  const remark = (a.submittedDocs ?? []).find((d) => d.startsWith('Farmer Remarks: '));
  return (
    <li className="pf-card" style={{ listStyle: 'none' }} id={`app-${a.id}`} aria-current={open ? 'true' : undefined}>
      <h2 className="pf-title">{a.programTitle || 'Program'}</h2>
      <div className="pf-meta">Sent {new Date(a.submittedAt || a.createdAt).toLocaleDateString('en-PH', { month: 'long', day: 'numeric', year: 'numeric' })}</div>
      <div className="pf-row"><AppliedPill app={a} /></div>
      {a.rsbsaNumber && <div className="pf-meta">RSBSA number: {a.rsbsaNumber}</div>}
      <div className="pf-meta">{a.farmSizeHectares} ha{a.cropsGrown?.length ? `, ${a.cropsGrown.join(', ')}` : ''}</div>
      {remark && <div className="pf-meta">Your remarks: {remark.slice('Farmer Remarks: '.length)}</div>}
      {a.remarks && <div className="pf-note"><strong>{T.noteFromMunicipality}</strong><br />{a.remarks}</div>}
      {a.status === 'approved' && <div className="pf-note">{T.approvedNext}</div>}
      {link ? (expired ? <div className="pf-note pf-note--warn" role="alert">{T.photoExpired} <button type="button" className="pf-link" onClick={onReload}>{T.reload}</button></div>
        : <img src={getImageUrl(link)} alt="Your RSBSA card photo" style={{ maxWidth: '100%', borderRadius: 12, marginTop: 8 }} onError={() => setExpired(true)} />)
        : !online && <div className="pf-meta">{T.photoOffline}</div>}
    </li>
  );
};

const Inner: React.FC = () => {
  const navigate = useNavigate();
  const openId = (useLocation().state as { id?: string } | null)?.id;
  const [apps, setApps] = useState<ProgramApplication[] | null>(null);
  const [savedAt, setSavedAt] = useState<number | null>(null);
  const [error, setError] = useState('');
  const load = () => {
    setError(''); setApps(null);
    loadApplications().then((r) => { setApps(newestFirst(r.data)); setSavedAt(r.savedAt); }).catch(async (e) => setError((await reasonOf(e)) || T.loadFailed));
  };
  useEffect(load, []);
  return (
    <div>
      <div className="top-bar">
        <button className="back-btn" onClick={() => navigate('/programs')}><span aria-hidden="true">←</span> Programs</button>
        <div className="top-bar-title">{T.applicationsTitle}</div>
        <span style={{ width: 70 }} />
      </div>
      <CacheNote savedAt={savedAt} />
      <div className="scroll-content">
        {error ? <div className="pf-note pf-note--bad" role="alert">{error} <button type="button" className="pf-link" onClick={load}>{T.tryAgain}</button></div>
          : apps === null ? <Spinner />
          : apps.length === 0 ? <div className="empty-card"><div className="empty-title">{T.noApplications}</div></div>
          : <ul style={{ margin: 0, padding: 0 }} aria-label="My applications">{apps.map((a) => <Card key={a.id} a={a} open={a.id === openId} online={savedAt === null} onReload={load} />)}</ul>}
      </div>
    </div>
  );
};

export const MyApplicationsScreen: React.FC = () => <FarmerOnly title={T.applicationsTitle}><Inner /></FarmerOnly>;

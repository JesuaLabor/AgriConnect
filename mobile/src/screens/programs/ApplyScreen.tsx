import React, { useEffect, useRef, useState } from 'react';
import { useNavigate, useParams } from 'react-router-dom';
import { useAuth } from '../../contexts/AuthContext';
import { useOffline } from '../../contexts/OfflineContext';
import { api } from '../../api';
import { farmsApi } from '../../api/farms';
import { programsApi, reasonOf } from '../../api/programs';
import { withRetryHint } from '../../utils/retryAfter';
import { ConfirmSheet } from '../../components/ConfirmSheet';
import { Spinner } from '../../components/Spinner';
import { Icon } from '../../components/Icon';
import type { GovernmentProgram, ProgramApplication } from '../../types/program';
import { FarmerOnly } from '../FarmerOnly';
import { AppliedPill } from './ProgramsScreen';
import { T } from './strings';
import { forMyTown, isOpen } from './util';
import '../pf.css';

interface FarmChoice { id: string; name: string; areaHa: number; status: 'submitted' | 'verified' }
const MAX_REMARKS = 980;
const MAX_CARD = 10 * 1024 * 1024;

const Inner: React.FC = () => {
  const { id = '' } = useParams();
  const navigate = useNavigate();
  const { user } = useAuth();
  const { isOnline } = useOffline();
  const [program, setProgram] = useState<GovernmentProgram | null | undefined>(undefined); // undefined = loading, null = not available
  const [loadErr, setLoadErr] = useState('');
  const [farms, setFarms] = useState<FarmChoice[]>([]);
  const [rsbsa, setRsbsa] = useState('');
  const [farmId, setFarmId] = useState('');
  const [size, setSize] = useState('');
  const [crops, setCrops] = useState('');
  const [remarks, setRemarks] = useState('');
  const [card, setCard] = useState<File | null>(null);
  const cardUrl = useRef(''); // the uploaded address is kept for a retry, so a second try never uploads (or counts) a second card
  const unsure = useRef(false); // the last send got no answer: it may have reached the server
  const [problem, setProblem] = useState('');
  const [busy, setBusy] = useState(false);
  const [done, setDone] = useState<ProgramApplication | null>(null);
  const [leaving, setLeaving] = useState(false);

  useEffect(() => {
    let live = true;
    (async () => {
      try {
        const [list, mine] = await Promise.all([programsApi.list(), farmsApi.list().catch(() => [])]);
        if (!live) return;
        const p = list.find((x) => x.id === id);
        setProgram(p && forMyTown(p, user?.municipalityCode) ? p : null);
        // only what the form needs; the outline stays out of this screen
        setFarms(mine.filter((f) => f.status === 'submitted' || f.status === 'verified').map((f) => ({ id: f.id, name: f.name, areaHa: f.areaHa, status: f.status as 'submitted' | 'verified' })));
      } catch (e) { if (live) { setLoadErr((await reasonOf(e)) || T.loadFailed); setProgram(null); } }
    })();
    return () => { live = false; };
  }, [id, user?.municipalityCode]);

  const dirty = !done && (rsbsa !== '' || size !== '' || crops !== '' || remarks !== '' || card !== null || farmId !== '');
  useEffect(() => {
    if (!dirty) return undefined;
    const warn = (e: BeforeUnloadEvent) => { e.preventDefault(); };
    window.addEventListener('beforeunload', warn);
    return () => window.removeEventListener('beforeunload', warn);
  }, [dirty]);

  const back = () => (dirty ? setLeaving(true) : navigate(`/programs/${id}`));
  const header = (
    <div className="top-bar">
      <button className="back-btn" onClick={back}><span aria-hidden="true">←</span> Back</button>
      <div className="top-bar-title">Apply</div>
      <span style={{ width: 70 }} />
    </div>
  );

  if (program === undefined) return <div>{header}<Spinner /></div>;
  if (program === null || !isOpen(program) || program.type === 'beneficiary_list') {
    return <div>{header}<div className="scroll-content">{loadErr ? <div className="pf-note pf-note--bad" role="alert">{loadErr}</div> : <div className="empty-card" role="status"><div className="empty-title">{program === null ? T.notAvailable : T.closed}</div></div>}</div></div>;
  }

  const need = !!program.requireVerifiedFarm;
  const usable = farms.filter((f) => !need || f.status === 'verified');
  const blockedByFarm = need && usable.length === 0;
  const chosen = farms.find((f) => f.id === farmId);

  const check = (): string => {
    if (!rsbsa.trim()) return T.rsbsaNeeded;
    if (need && !farmId) return T.farmRequired;
    if (!farmId) {
      if (!(parseFloat(size) > 0)) return T.sizeNeeded;
      if (crops.split(',').every((c) => !c.trim())) return T.cropsNeeded;
    }
    if (!card && !cardUrl.current) return T.cardNeeded;
    return '';
  };

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (busy || !isOnline || blockedByFarm) return;
    const bad = check();
    setProblem(bad);
    if (bad) return;
    setBusy(true);
    try {
      if (unsure.current) { // the last try may have arrived: look before sending a second one
        const existing = (await programsApi.myApplications().catch(() => [])).find((a) => a.programId === id);
        if (existing) { setDone(existing); return; }
      }
      if (!cardUrl.current && card) {
        try { cardUrl.current = (await api.uploadPrivateImage(card, 'rsbsa_card')).url; }
        catch (err) { setProblem((await reasonOf(err)) || T.uploadFailed); return; }
      }
      const docs = ['RSBSA Card / Stub Photo', cardUrl.current];
      if (remarks.trim()) docs.push(`Farmer Remarks: ${remarks.trim()}`);
      try {
        const app = await programsApi.apply(id, {
          rsbsaNumber: rsbsa.trim(),
          farmSizeHectares: farmId ? 0 : parseFloat(size),
          cropsGrown: farmId ? [] : crops.split(',').map((c) => c.trim()).filter(Boolean),
          submittedDocs: docs,
          ...(farmId ? { farmId } : {}),
        });
        unsure.current = false;
        setDone(app);
      } catch (err) {
        const res = (err as { response?: { status?: number; headers?: Record<string, unknown> } }).response;
        unsure.current = !res; // no answer: the server may have saved it
        setProblem(withRetryHint(await reasonOf(err), res?.status, res?.headers?.['retry-after']) || T.sendFailed);
      }
    } finally { setBusy(false); }
  };

  if (done) {
    return (
      <div>{header}
        <div className="scroll-content">
          <div className="pf-card" role="status">
            <h1 className="pf-title">{T.sentTitle}</h1>
            <p className="pf-meta">{program.title}</p>
            <AppliedPill app={done} />
            <div className="pf-actions"><button type="button" className="btn btn-primary" onClick={() => navigate('/programs/applications', { state: { id: done.id } })}>{T.seeApplication}</button></div>
          </div>
        </div>
      </div>
    );
  }

  return (
    <div>
      {header}
      <form className="scroll-content" onSubmit={(e) => void submit(e)} noValidate aria-label={`Apply to ${program.title}`}>
        <h1 className="pf-title" style={{ marginBottom: 12 }}>{program.title}</h1>
        {blockedByFarm && <div className="pf-note pf-note--warn" role="status">{T.noVerified} <button type="button" className="pf-link" onClick={() => navigate('/farms')}>{T.myFarms}</button></div>}
        <div className="pf-field">
          <label className="label" htmlFor="pa-rsbsa">{T.rsbsaLabel}</label>
          <input id="pa-rsbsa" className="input" value={rsbsa} onChange={(e) => setRsbsa(e.target.value)} autoComplete="off" maxLength={40} />
        </div>
        {(farms.length > 0 || need) && (
          <div className="pf-field">
            <label className="label" htmlFor="pa-farm">{T.farmLabel}{need ? ' (required)' : ''}</label>
            <select id="pa-farm" className="input" value={farmId} onChange={(e) => setFarmId(e.target.value)}>
              <option value="">{need ? 'Choose a verified farm' : 'No farm: I will type the details'}</option>
              {usable.map((f) => <option key={f.id} value={f.id}>{f.name} ({f.areaHa.toFixed(2)} ha{f.status === 'submitted' ? ', being checked' : ''})</option>)}
            </select>
            {chosen && <p className="pf-meta">The size and crops of this farm are used for your application.</p>}
          </div>
        )}
        {!farmId && (
          <>
            <div className="pf-field">
              <label className="label" htmlFor="pa-size">{T.sizeLabel}</label>
              <input id="pa-size" className="input" inputMode="decimal" value={size} onChange={(e) => setSize(e.target.value)} autoComplete="off" />
            </div>
            <div className="pf-field">
              <label className="label" htmlFor="pa-crops">{T.cropsLabel}</label>
              <input id="pa-crops" className="input" value={crops} onChange={(e) => setCrops(e.target.value)} autoComplete="off" />
            </div>
          </>
        )}
        <div className="pf-field">
          <label className="label" htmlFor="pa-card">{T.cardLabel}</label>
          <input id="pa-card" type="file" accept="image/*" onChange={(e) => {
            const f = e.target.files?.[0] ?? null;
            if (f && (!f.type.startsWith('image/') || f.size > MAX_CARD)) { setProblem('Choose a photo (JPG, PNG or WebP) of up to 10 MB.'); e.target.value = ''; return; }
            setCard(f); cardUrl.current = ''; setProblem('');
          }} />
          <p className="pf-meta">{card ? `Chosen: ${card.name}` : T.cardHelp}</p>
        </div>
        <div className="pf-field">
          <label className="label" htmlFor="pa-remarks">{T.remarksLabel}</label>
          <textarea id="pa-remarks" className="input input-textarea" value={remarks} maxLength={MAX_REMARKS} onChange={(e) => setRemarks(e.target.value)} />
        </div>
        {problem && <div className="pf-note pf-note--bad" role="alert">{problem}</div>}
        {!isOnline && <div className="pf-note" role="status"><Icon name="warning" /> {T.offlineWrite}</div>}
        <button type="submit" className="btn btn-primary" disabled={busy || !isOnline || blockedByFarm}>{busy ? T.sending : T.submit}</button>
      </form>
      {leaving && <ConfirmSheet title={T.leaveTitle} text={T.leaveText} confirmLabel={T.leaveYes} onConfirm={() => navigate(`/programs/${id}`)} onClose={() => setLeaving(false)} />}
    </div>
  );
};

export const ApplyScreen: React.FC = () => <FarmerOnly title="Apply"><Inner /></FarmerOnly>;

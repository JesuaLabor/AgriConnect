import React, { useCallback, useEffect, useState } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import { useOffline } from '../../contexts/OfflineContext';
import { loadCached } from '../../db/apiCache';
import { farmsApi } from '../../api/farms';
import { reasonOf } from '../../api/programs';
import { withRetryHint } from '../../utils/retryAfter';
import { CacheNote } from '../../components/CacheNote';
import { ConfirmSheet } from '../../components/ConfirmSheet';
import { Sheet } from '../../components/Sheet';
import { Spinner } from '../../components/Spinner';
import { StatusPill } from '../../components/StatusPill';
import { Icon } from '../../components/Icon';
import { HowToSheet, howToSeen } from '../../components/farms/HowToSheet';
import { listDrafts } from '../../utils/farmDraft';
import type { FarmDraft } from '../../db/db';
import type { Farm } from '../../types/farm';
import { MAX_FARMS, STATUS_LABEL, farmActions, statusTone } from '../../utils/farmUtils';
import { FarmerOnly } from '../FarmerOnly';
import { F } from './strings';
import { slimFarms } from './util';
import '../pf.css';

const TONE = { neutral: 'info', info: 'info', good: 'good', warn: 'warn' } as const;
const ICON = { draft: 'note', submitted: 'pending', verified: 'approved', rejected: 'warning' } as const;

const refusal = async (err: unknown, fallback: string): Promise<string> => {
  const res = (err as { response?: { status?: number; headers?: Record<string, unknown> } }).response;
  return withRetryHint(await reasonOf(err), res?.status, res?.headers?.['retry-after']) || fallback;
};

const Inner: React.FC = () => {
  const navigate = useNavigate();
  const saved = (useLocation().state as { saved?: string } | null)?.saved;
  const { isOnline } = useOffline();
  const [farms, setFarms] = useState<Farm[] | null>(null);
  const [savedAt, setSavedAt] = useState<number | null>(null);
  const [failed, setFailed] = useState(false);
  const [sending, setSending] = useState<Farm | null>(null);
  const [removing, setRemoving] = useState<Farm | null>(null);
  const [agreed, setAgreed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [modalError, setModalError] = useState('');
  const [howTo, setHowTo] = useState<'' | 'go' | 'again'>(''); // 'go' = first visit: open the editor afterwards
  const [drafts, setDrafts] = useState<FarmDraft[]>([]);
  useEffect(() => { void listDrafts().then(setDrafts); }, []);
  const [notice, setNotice] = useState(saved ? `"${saved}" was saved as a draft.` : '');

  const load = useCallback(() => {
    setFailed(false);
    loadCached('farms:list', farmsApi.list, slimFarms).then((r) => { setFarms(r.data); setSavedAt(r.savedAt); }).catch(() => setFailed(true));
  }, []);
  useEffect(load, [load]);

  const close = () => { setSending(null); setRemoving(null); setAgreed(false); setModalError(''); };
  const write = isOnline && savedAt === null; // a saved copy has no outlines: nothing can be changed from it

  const send = async () => {
    if (!sending || !agreed || busy) return;
    setBusy(true); setModalError('');
    try { await farmsApi.submit(sending.id); setNotice(`"${sending.name}" was sent to your municipality for checking.`); close(); load(); }
    catch (e) { setModalError(await refusal(e, F.sendFailed)); }
    finally { setBusy(false); }
  };
  const remove = async () => {
    if (!removing || busy) return;
    setBusy(true); setModalError('');
    try { await farmsApi.remove(removing.id); setNotice(`"${removing.name}" was deleted.`); close(); load(); }
    catch (e) { setModalError(await refusal(e, F.delFailed)); }
    finally { setBusy(false); }
  };

  const atLimit = (farms?.length ?? 0) >= MAX_FARMS;
  const why = !isOnline ? F.offlineWrite : savedAt !== null ? F.offlineWrite : '';

  return (
    <div>
      <div className="top-bar">
        <button className="back-btn" onClick={() => navigate('/dashboard')}><span aria-hidden="true">←</span> Home</button>
        <div className="top-bar-title">{F.title}</div>
        <span style={{ width: 70 }} />
      </div>
      <CacheNote savedAt={savedAt} />
      <div className="scroll-content">
        <p className="pf-meta"><Icon name="lock" /> {F.privacy}</p>
        {notice && <div className="pf-note" role="status">{notice}</div>}
        <button type="button" className="btn btn-primary" disabled={atLimit} onClick={() => (howToSeen() ? navigate('/farms/new') : setHowTo('go'))}><Icon name="plus" /> {F.mark}</button>
        {drafts.map((d) => (
          <div key={d.key} className="pf-note" role="status"><Icon name="download" /> <strong>{F.draftWaiting}</strong>{d.name ? `: ${d.name}` : ''}<br />{F.draftBanner}
            <button type="button" className="pf-link" style={{ marginLeft: 8 }} onClick={() => navigate(d.key === 'new' ? '/farms/new' : `/farms/${d.key}/edit`)}>{F.draftOpen}</button></div>
        ))}
        {why && <p className="pf-meta" role="status">{why}</p>}
        {atLimit && <p className="pf-meta" role="status">{F.cap(MAX_FARMS)}</p>}
        <div style={{ height: 12 }} />
        {failed ? <div className="pf-note pf-note--bad" role="alert">{F.loadFailed} <button type="button" className="pf-link" onClick={load}>{F.tryAgain}</button></div>
          : farms === null ? <div role="status"><Spinner /><span className="sr-only">{F.loading}</span></div>
          : farms.length === 0 ? <div className="empty-card"><div className="empty-title">{F.empty}</div><div className="empty-desc">{F.emptyHelp}</div></div>
          : (
            <ul style={{ margin: 0, padding: 0 }} aria-label="My farms">
              {farms.map((f) => {
                const a = farmActions(f);
                return (
                  <li key={f.id} className="pf-card" style={{ listStyle: 'none' }}>
                    <h2 className="pf-title">{f.name}</h2>
                    <div className="pf-row" style={{ marginTop: 4 }}><Icon name={ICON[f.status]} /><StatusPill text={STATUS_LABEL[f.status]} tone={TONE[statusTone(f.status)]} /></div>
                    <div className="pf-meta">{f.areaHa.toFixed(1)} ha{f.barangay ? `, ${f.barangay}` : ''}{f.crops?.length ? `, ${f.crops.join(', ')}` : ''}</div>
                    {f.assisted && <div className="pf-meta"><Icon name="users" /> {F.assisted}</div>}
                    {f.evidence && f.evidence.length > 0 && <div className="pf-meta">{f.evidence.length} {f.evidence.length === 1 ? 'file' : 'files'} attached</div>}
                    {f.status === 'rejected' && <div className="pf-note pf-note--warn"><strong>{F.sentBack}</strong>{f.decisionNote ? <><br />Why: {f.decisionNote}</> : null}</div>}
                    {f.status === 'submitted' && <div className="pf-meta">{F.checking}</div>}
                    {f.status === 'verified' && <div className="pf-meta">{F.verifiedNote}</div>}
                    <div className="pf-actions">
                      {a.send && <button type="button" className="btn btn-primary" disabled={!write} onClick={() => { setSending(f); setModalError(''); }}><Icon name="send" /> {F.send}</button>}
                      {a.edit && <button type="button" className="btn btn-secondary" disabled={!write} onClick={() => navigate(`/farms/${f.id}/edit`)}><Icon name="edit" /> {F.change}</button>}
                      {a.remove && <button type="button" className="btn btn-secondary" disabled={!write} onClick={() => { setRemoving(f); setModalError(''); }}><Icon name="trash" /> {F.del}</button>}
                    </div>
                  </li>
                );
              })}
            </ul>
          )}
        <button type="button" className="pf-link" onClick={() => setHowTo('again')}>{F.howAgain}</button>
      </div>

      {howTo && <HowToSheet onClose={() => { const go = howTo === 'go'; setHowTo(''); if (go) navigate('/farms/new'); }} />}
      {sending && (
        <Sheet title={F.sendTitle} onClose={close}>
          <div style={{ padding: '0 16px 16px' }}>
            <p className="pf-meta"><strong>{sending.name}</strong></p>
            <p className="pf-meta">{F.sendText}</p>
            <label className="pf-check" htmlFor="farm-agree"><input id="farm-agree" type="checkbox" checked={agreed} onChange={(e) => setAgreed(e.target.checked)} /><span>{F.consent}</span></label>
            {modalError && <div className="pf-note pf-note--bad" role="alert">{modalError}</div>}
            <button type="button" className="btn btn-primary" disabled={!agreed || busy || !isOnline} onClick={() => void send()}>{busy ? 'Sending...' : F.sendGo}</button>
          </div>
        </Sheet>
      )}
      {removing && (
        <>
          <ConfirmSheet title={F.delTitle} text={`${removing.name}. ${F.delText}`} confirmLabel={busy ? 'Deleting...' : F.delGo} cancelLabel={F.keep} busy={busy} onConfirm={() => void remove()} onClose={close} />
          {modalError && <div className="pf-note pf-note--bad" role="alert" style={{ position: 'fixed', left: 12, right: 12, bottom: 12, zIndex: 1000 }}>{modalError}</div>}
        </>
      )}
    </div>
  );
};

export const MyFarmsScreen: React.FC = () => <FarmerOnly title={F.title}><Inner /></FarmerOnly>;

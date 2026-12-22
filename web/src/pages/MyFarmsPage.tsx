import React, { useCallback, useEffect, useState } from 'react';
import axios from 'axios';
import { Icon } from '../components/Icon';
import { useAuth } from '../contexts/AuthContext';
import { useToast } from '../contexts/ToastContext';
import { Modal } from '../components/tenant/TenantUi';
import { farmsApi } from '../api/farms';
import type { Farm } from '../types/farm';
import { FarmEditor } from '../components/farms/FarmEditor';
import { HowToDialog } from '../components/farms/HowToDialog';
import { howToSeen, markHowToSeen } from '../components/farms/howTo';
import { MAX_FARMS, STATUS_LABEL, farmActions, statusTone } from '../components/farms/farmUtils';
import { withRetryHint } from '../utils/retryAfter';
import '../components/calendar/calendar.css';
import '../components/field/fieldReport.css';
import '../components/farms/farms.css';

const reasonOf = (err: unknown): string => {
  const res = axios.isAxiosError(err) ? err.response : undefined;
  const text = typeof res?.data?.error === 'string' ? res.data.error : '';
  return withRetryHint(text, res?.status, res?.headers?.['retry-after']);
};

export const MyFarmsPage: React.FC = () => {
  const { user } = useAuth();
  const { success } = useToast();
  const [farms, setFarms] = useState<Farm[] | null>(null);
  const [loadFailed, setLoadFailed] = useState(false);
  const [editing, setEditing] = useState<Farm | 'new' | null>(null);
  const [sending, setSending] = useState<Farm | null>(null);
  const [removing, setRemoving] = useState<Farm | null>(null);
  const [agreed, setAgreed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [modalError, setModalError] = useState('');
  // 'first' opens the editor afterwards; 'again' only closes
  const [howTo, setHowTo] = useState<'first' | 'again' | null>(null);

  const load = useCallback(async () => {
    try {
      setFarms(await farmsApi.list());
      setLoadFailed(false);
    } catch {
      setLoadFailed(true);
    }
  }, []);
  useEffect(() => {
    if (user?.role === 'farmer') void load();
  }, [user?.role, load]);

  if (user?.role !== 'farmer') {
    return (
      <div className="app-container fin-page">
        <h1 className="fin-title">My Farms</h1>
        <div className="fin-error" role="alert"><p>My Farms is for farmer accounts.</p></div>
      </div>
    );
  }

  const closeModals = () => {
    setSending(null);
    setRemoving(null);
    setAgreed(false);
    setModalError('');
  };

  const send = async () => {
    if (!sending || !agreed || busy) return;
    setBusy(true);
    setModalError('');
    try {
      await farmsApi.submit(sending.id);
      success('Farm sent', `"${sending.name}" was sent to your municipality for checking.`);
      closeModals();
      void load();
    } catch (err) {
      setModalError(reasonOf(err) || 'We could not send the farm. Check your connection and try again.');
    } finally {
      setBusy(false);
    }
  };

  const remove = async () => {
    if (!removing || busy) return;
    setBusy(true);
    setModalError('');
    try {
      await farmsApi.remove(removing.id);
      success('Farm deleted', removing.name);
      closeModals();
      void load();
    } catch (err) {
      setModalError(reasonOf(err) || 'We could not delete the farm. Check your connection and try again.');
    } finally {
      setBusy(false);
    }
  };

  const startMarking = () => {
    if (howToSeen()) setEditing('new');
    else setHowTo('first');
  };
  const howToDone = () => {
    markHowToSeen();
    if (howTo === 'first') setEditing('new');
    setHowTo(null);
  };

  if (editing) {
    return (
      <div className="app-container fin-page farms-page">
        <FarmEditor
          farm={editing === 'new' ? null : editing}
          onCancel={() => setEditing(null)}
          onSaved={(f) => {
            setEditing(null);
            success(editing === 'new' ? 'Farm saved as a draft' : 'Farm updated', f.name);
            void load();
          }}
        />
      </div>
    );
  }

  const atLimit = (farms?.length ?? 0) >= MAX_FARMS;

  return (
    <div className="app-container fin-page farms-page">
      <div className="fin-head">
        <div>
          <h1 className="fin-title">My Farms</h1>
          <p className="fin-sub">Mark your farm on the map and send it to your municipality to be verified.</p>
        </div>
        <button type="button" className="btn btn-primary" disabled={atLimit} onClick={startMarking}><Icon name="plus" /> Mark a farm</button>
      </div>
      <p className="farms-note"><button type="button" className="farms-link" onClick={() => setHowTo('again')}>Show me again how to mark a farm</button></p>
      <p className="fr-privacy"><Icon name="lock" /> A farm is private to you until you send it. Once you send it, only your municipality's team can see the outline.</p>
      {atLimit && <p className="farms-note" role="status">You have {MAX_FARMS} farms, the most you can keep. Delete one to add another.</p>}

      {loadFailed && <div className="cal-alert cal-alert--error" role="alert"><span>We could not load your farms.</span><button type="button" className="btn btn-secondary" onClick={() => void load()}>Try again</button></div>}
      {!farms && !loadFailed && <div role="status" aria-busy="true" className="farms-note">Loading your farms...</div>}
      {farms && farms.length === 0 && (
        <div className="farms-empty">
          <p><strong>You have not marked a farm yet.</strong></p>
          <p>Tap "Mark a farm", draw its outline on the map and save it. You decide when to send it to your municipality.</p>
        </div>
      )}
      {farms && farms.length > 0 && (
        <ul className="farms-list" aria-label="My farms">
          {farms.map((f) => {
            const a = farmActions(f);
            return (
              <li key={f.id} className="farms-card">
                <div className="farms-card-head">
                  <h2 className="farms-card-name">{f.name}</h2>
                  <span className={`farms-chip farms-chip--${statusTone(f.status)}`}>{STATUS_LABEL[f.status]}</span>
                </div>
                {f.assisted && <p className="farms-assisted">Marked with help from your municipality. Check the outline, then send it when you are ready. Nobody sends it for you.</p>}
                <p className="farms-meta">{f.areaHa.toFixed(2)} ha{f.barangay ? `, ${f.barangay}` : ''}{f.crops?.length ? `, ${f.crops.join(', ')}` : ''}</p>
                {f.evidence && f.evidence.length > 0 && <p className="farms-meta">{f.evidence.length} {f.evidence.length === 1 ? 'file' : 'files'} attached</p>}
                {f.status === 'rejected' && f.decisionNote && <p className="farms-reason"><strong>Why it was sent back:</strong> {f.decisionNote}</p>}
                {f.status === 'submitted' && <p className="farms-meta">Your municipality is checking this farm. You can change it again after they decide.</p>}
                {f.status === 'verified' && <p className="farms-meta">Location checked by your municipality. Not proof of ownership.</p>}
                <div className="farms-card-actions">
                  {a.send && <button type="button" className="btn btn-primary" onClick={() => setSending(f)}><Icon name="send" /> Send to my municipality</button>}
                  {a.edit && <button type="button" className="btn btn-secondary" onClick={() => setEditing(f)}><Icon name="edit" /> Change</button>}
                  {a.remove && <button type="button" className="btn btn-secondary" onClick={() => { setRemoving(f); setModalError(''); }}><Icon name="trash" /> Delete</button>}
                </div>
              </li>
            );
          })}
        </ul>
      )}

      {howTo && <HowToDialog first={howTo === 'first'} onDone={howToDone} />}

      {sending && (
        <Modal
          title="Send this farm to your municipality?"
          subtitle={sending.name}
          onClose={closeModals}
          width={520}
          footer={(requestClose) => (
            <>
              <button type="button" className="btn btn-secondary" onClick={requestClose} disabled={busy}>Cancel</button>
              <button type="button" className="btn btn-primary" onClick={() => void send()} disabled={!agreed || busy}>{busy ? 'Sending...' : 'Send for checking'}</button>
            </>
          )}
        >
          <p>The team of your municipality will see this outline and can verify it or send it back with a reason. You can delete the farm while it is a draft or sent back. Deleting your account deletes it too.</p>
          <label className="farms-consent" htmlFor="farm-agree">
            <input id="farm-agree" type="checkbox" checked={agreed} onChange={(e) => setAgreed(e.target.checked)} />
            <span>I agree that my municipality's team may see this farm's outline and check it.</span>
          </label>
          {modalError && <div className="cal-alert cal-alert--error fr-problem" role="alert"><span>{modalError}</span></div>}
        </Modal>
      )}

      {removing && (
        <Modal
          title="Delete this farm?"
          subtitle={removing.name}
          onClose={closeModals}
          width={480}
          footer={(requestClose) => (
            <>
              <button type="button" className="btn btn-secondary" onClick={requestClose} disabled={busy}>Keep it</button>
              <button type="button" className="btn btn-primary" onClick={() => void remove()} disabled={busy}>{busy ? 'Deleting...' : 'Delete farm'}</button>
            </>
          )}
        >
          <p>The outline is removed for good. This cannot be undone.</p>
          {modalError && <div className="cal-alert cal-alert--error fr-problem" role="alert"><span>{modalError}</span></div>}
        </Modal>
      )}
    </div>
  );
};

export default MyFarmsPage;

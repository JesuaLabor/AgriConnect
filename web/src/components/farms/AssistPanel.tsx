import React, { useCallback, useEffect, useRef, useState } from 'react';
import axios from 'axios';
import { Icon } from '../Icon';
import { Modal } from '../tenant/TenantUi';
import { useToast } from '../../contexts/ToastContext';
import { assistApi, type AssistFarmer } from '../../api/farms';
import type { Farm } from '../../types/farm';
import { FarmEditor } from './FarmEditor';
import { withRetryHint } from '../../utils/retryAfter';
import { STATUS_LABEL, statusTone } from './farmUtils';

const CHANGED = 'The farmer has already changed or sent this farm.';

type Mode = { at: 'list' } | { at: 'pick' } | { at: 'edit'; farm: Farm | null; farmer: { id: string; name: string } };

/** Farmer search for the verifier. Only approved farmers of the verifier's own municipality can come back (the server decides). */
const FarmerPicker: React.FC<{ onPick: (u: AssistFarmer) => void; onBack: () => void }> = ({ onPick, onBack }) => {
  const [q, setQ] = useState('');
  const [found, setFound] = useState<AssistFarmer[] | null>(null);
  const [failure, setFailure] = useState('');
  const run = useRef(0);
  const text = q.trim();

  useEffect(() => {
    run.current += 1;
    const mine = run.current;
    setFailure('');
    if (text.length < 3) {
      setFound(null);
      return;
    }
    setFound(null);
    const t = setTimeout(() => {
      assistApi.farmers(text).then(
        (list) => { if (mine === run.current) setFound(list); },
        (err) => {
          if (mine !== run.current) return;
          const res = axios.isAxiosError(err) ? err.response : undefined;
          const said = res?.status === 429 && typeof res.data?.error === 'string' ? withRetryHint(res.data.error, res.status, res.headers?.['retry-after']) : '';
          setFailure(said || 'We could not search right now. Check your connection and try again.');
          setFound([]);
        },
      );
    }, 350);
    return () => clearTimeout(t);
  }, [text]);

  return (
    <div>
      <h2 className="farms-h" tabIndex={-1}>Who is the farmer?</h2>
      <p className="farms-note">Search for an approved farmer of your municipality. They must be with you, and they will check and send the farm themselves.</p>
      <label htmlFor="assist-q" className="farms-label">Farmer's name</label>
      <input id="assist-q" className="form-input" type="search" value={q} onChange={(e) => setQ(e.target.value)} autoComplete="off" placeholder="Type at least 3 letters" />
      <div role="status" aria-live="polite">
        {text.length >= 3 && !found && !failure && <p className="farms-note">Searching...</p>}
        {failure && <div className="cal-alert cal-alert--error fr-problem" role="alert"><span>{failure}</span></div>}
        {found && found.length === 0 && !failure && <p className="farms-note">No approved farmer found with that name.</p>}
      </div>
      {found && found.length > 0 && (
        <ul className="farms-people" aria-label="Farmers found">
          {found.map((u) => (
            <li key={u.id}>
              <button type="button" className="btn btn-secondary" onClick={() => onPick(u)}>
                <Icon name="farmer" /> {u.name}{u.barangay ? `, ${u.barangay}` : ''}
              </button>
            </li>
          ))}
        </ul>
      )}
      <div className="farms-actions"><button type="button" className="btn btn-secondary" onClick={onBack}>Back</button></div>
    </div>
  );
};

/** "Help a farmer mark a farm" and the verifier's own list of farms marked with help. */
export const AssistPanel: React.FC<{ onBack: () => void }> = ({ onBack }) => {
  const { success, error } = useToast();
  const [mode, setMode] = useState<Mode>({ at: 'list' });
  const [farms, setFarms] = useState<Farm[] | null>(null);
  const [failed, setFailed] = useState(false);
  const [removing, setRemoving] = useState<Farm | null>(null);
  const [busy, setBusy] = useState(false);

  const load = useCallback(async () => {
    setFailed(false);
    try {
      setFarms(await assistApi.list());
    } catch {
      setFailed(true);
    }
  }, []);
  useEffect(() => { void load(); }, [load]);

  const remove = async () => {
    if (!removing || busy) return;
    setBusy(true);
    try {
      await assistApi.remove(removing.id);
      success('Draft deleted', removing.name);
      setRemoving(null);
      void load();
    } catch (err) {
      error('Could not delete', axios.isAxiosError(err) && err.response?.status === 404 ? CHANGED : 'Check your connection and try again.');
      if (axios.isAxiosError(err) && err.response?.status === 404) { setRemoving(null); void load(); }
    } finally {
      setBusy(false);
    }
  };

  if (mode.at === 'pick') return <FarmerPicker onBack={() => setMode({ at: 'list' })} onPick={(u) => setMode({ at: 'edit', farm: null, farmer: { id: u.id, name: u.name } })} />;
  if (mode.at === 'edit') {
    return (
      <FarmEditor
        farm={mode.farm}
        assist={{ farmerId: mode.farmer.id, farmerName: mode.farmer.name }}
        onCancel={() => setMode({ at: 'list' })}
        onSaved={(f) => {
          success('Saved as a draft for the farmer', `${f.name}. ${mode.farmer.name} must check it and send it.`);
          setMode({ at: 'list' });
          void load();
        }}
      />
    );
  }

  return (
    <div>
      <div className="farms-assist-bar">
        <button type="button" className="btn btn-secondary" onClick={onBack}><Icon name="previous" /> Back to farm checking</button>
        <button type="button" className="btn btn-primary" onClick={() => setMode({ at: 'pick' })}><Icon name="plus" /> Mark a farm with a farmer</button>
      </div>
      <h2 className="farms-h">Marked with help</h2>
      <p className="farms-note">Farms you drew together with a farmer. They are the farmer's drafts: the farmer checks each one and sends it to you themselves. You can change or delete yours until the farmer sends it.</p>
      {failed && <div className="cal-alert cal-alert--error" role="alert"><span>We could not load your list.</span><button type="button" className="btn btn-secondary" onClick={() => void load()}>Try again</button></div>}
      {!farms && !failed && <p className="farms-note" role="status" aria-busy="true">Loading...</p>}
      {farms && farms.length === 0 && <div className="farms-empty"><p><strong>You have not marked a farm with anyone yet.</strong></p><p>Choose "Mark a farm with a farmer" to start.</p></div>}
      {farms && farms.length > 0 && (
        <ul className="farms-list" aria-label="Farms marked with help">
          {farms.map((f) => (
            <li key={f.id} className="farms-card">
              <div className="farms-card-head">
                <h3 className="farms-card-name">{f.name}</h3>
                <span className={`farms-chip farms-chip--${statusTone(f.status)}`}>{f.status === 'draft' ? 'Draft with the farmer' : STATUS_LABEL[f.status]}</span>
              </div>
              <p className="farms-meta">{f.farmerName ? `${f.farmerName} · ` : ''}{f.areaHa.toFixed(1)} ha{f.crops?.length ? `, ${f.crops.join(', ')}` : ''}</p>
              {f.status === 'draft' && (
                <div className="farms-card-actions">
                  <button type="button" className="btn btn-secondary" onClick={() => setMode({ at: 'edit', farm: f, farmer: { id: f.farmerId, name: f.farmerName || 'the farmer' } })}><Icon name="edit" /> Change</button>
                  <button type="button" className="btn btn-secondary" onClick={() => setRemoving(f)}><Icon name="trash" /> Delete</button>
                </div>
              )}
            </li>
          ))}
        </ul>
      )}
      {removing && (
        <Modal
          title="Delete this draft?"
          subtitle={removing.name}
          onClose={() => setRemoving(null)}
          width={480}
          footer={(requestClose) => (
            <>
              <button type="button" className="btn btn-secondary" onClick={requestClose} disabled={busy}>Keep it</button>
              <button type="button" className="btn btn-primary" onClick={() => void remove()} disabled={busy}>{busy ? 'Deleting...' : 'Delete draft'}</button>
            </>
          )}
        >
          <p>The outline is removed from the farmer's My Farms too. This cannot be undone.</p>
        </Modal>
      )}
    </div>
  );
};

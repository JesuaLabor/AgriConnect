import React, { useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { aiApi } from '../../api/ai';
import type { AiAction, AiActionResult } from '../../types/ai';
import { AGRIBOT_PAGES } from '../../utils/agribot';

/**
 * A write AgriBot proposed, shown with exactly what it will do. Nothing is saved until Confirm; the server runs what it stored when it
 * validated the proposal, so the card cannot be changed by anything said afterwards. In an old answer the card shows how it ended.
 */
export const ConfirmActionCard: React.FC<{ action: AiAction; onDone?: () => void }> = ({ action, onDone }) => {
  const navigate = useNavigate();
  const id = action.actionId ?? '';
  const [state, setState] = useState<AiActionResult | null>(null);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');

  useEffect(() => {
    let live = true;
    aiApi.actionStatus(id).then((r) => live && setState(r)).catch(() => live && setState({ status: 'expired', message: 'This proposal is no longer available.' }));
    return () => { live = false; };
  }, [id]);

  const answer = async (fn: (id: string) => Promise<AiActionResult>) => {
    setBusy(true);
    setProblem('');
    try {
      setState(await fn(id));
    } catch (e) {
      const gone = (e as { response?: { status?: number } })?.response?.status === 404;
      if (gone) setState({ status: 'expired', message: 'This proposal is no longer available.' });
      else setProblem('That did not work. Please try again.');
    } finally {
      setBusy(false);
    }
  };

  const status = state?.status ?? 'pending';
  const [title, ...lines] = action.summary ?? [action.label];
  const open = status === 'pending' && state !== null;

  return (
    <section className="ai-confirm" aria-label={title} style={{ border: '1.5px solid var(--color-border, #CBD5E1)', borderRadius: 12, padding: 12, marginTop: 8, background: 'var(--color-surface, #fff)' }}>
      <div style={{ fontWeight: 800, marginBottom: 6 }}>{title}</div>
      <ul style={{ margin: '0 0 10px', paddingLeft: 18, fontSize: 14 }}>{lines.map((l) => <li key={l}>{l}</li>)}</ul>
      {open && (
        <>
          <div style={{ fontSize: 12, marginBottom: 8, color: 'var(--color-text-secondary, #64748B)' }}>Nothing is saved until you confirm.</div>
          <div style={{ display: 'flex', gap: 8 }}>
            <button type="button" className="btn btn-primary" disabled={busy} onClick={() => answer(aiApi.confirmAction)}>Confirm</button>
            <button type="button" className="btn btn-secondary" disabled={busy} onClick={() => answer(aiApi.cancelAction)}>Cancel</button>
          </div>
        </>
      )}
      {state === null && <div role="status" style={{ fontSize: 13 }}>Checking…</div>}
      {state && status !== 'pending' && (
        <>
          <div role="status" style={{ fontSize: 14, fontWeight: 700, color: status === 'done' ? '#166534' : status === 'failed' ? '#991B1B' : 'var(--color-text-secondary, #475569)' }}>
            {status === 'done' ? 'Done. ' : status === 'failed' ? 'Not saved. ' : status === 'cancelled' ? 'Cancelled. ' : 'Expired. '}
            {state.message && state.status !== 'cancelled' ? state.message : ''}
          </div>
          {status === 'done' && state.page && AGRIBOT_PAGES[state.page] && (
            <div style={{ marginTop: 8 }}><button type="button" className="btn btn-secondary" onClick={() => { navigate(AGRIBOT_PAGES[state.page!]); onDone?.(); }}>View prices</button></div>
          )}
        </>
      )}
      {problem && <div role="alert" style={{ color: '#991B1B', fontSize: 13, marginTop: 6 }}>{problem}</div>}
    </section>
  );
};

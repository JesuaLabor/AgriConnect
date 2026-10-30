import React, { useState } from 'react';
import { communityApi, errorMessage, REPORT_REASONS } from '../../api/community';
import { Spinner } from '../Spinner';
import { Sheet } from './Sheet';

/** Tell the platform team about a person. They read it; nothing happens to the person automatically. */
export const ReportSheet: React.FC<{ targetId: string; targetName: string; onClose: () => void; onDone: (message: string) => void }> = ({ targetId, targetName, onClose, onDone }) => {
  const [reason, setReason] = useState('spam');
  const [note, setNote] = useState('');
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr('');
    try {
      await communityApi.report(targetId, reason, note);
      onDone('Report sent. The platform team will look at it.');
    } catch (ex) {
      setErr(errorMessage(ex, 'Could not send the report.'));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Sheet title={`Report ${targetName}`} onClose={onClose}>
      <form onSubmit={submit}>
        <p className="mp-muted" style={{ marginTop: 0 }}>The platform team reads every report. The person is not told who reported them.</p>
        {err && <div className="error-box">{err}</div>}
        <div className="field">
          <label className="label" htmlFor="rp-reason">Reason</label>
          <select id="rp-reason" className="input" value={reason} onChange={(e) => setReason(e.target.value)}>
            {REPORT_REASONS.map((r) => <option key={r.key} value={r.key}>{r.label}</option>)}
          </select>
        </div>
        <div className="field">
          <label className="label" htmlFor="rp-note">What happened? (optional)</label>
          <textarea id="rp-note" className="input input-textarea" rows={3} maxLength={500} value={note} onChange={(e) => setNote(e.target.value)} />
        </div>
        <button className="btn btn-primary" type="submit" disabled={busy}>{busy ? <Spinner size={20} /> : 'Send report'}</button>
      </form>
    </Sheet>
  );
};

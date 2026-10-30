import React, { useState } from 'react';
import { profileApi } from '../../api/profile';
import { useToast } from '../../contexts/ToastContext';
import { REPORT_REASONS } from '../../types/profile';
import type { ReportReason } from '../../types/profile';
import { FormField, Modal } from '../tenant/TenantUi';

/** Tell the platform team about a member. They read it; nothing happens to the person automatically. */
export const ReportModal: React.FC<{ targetId: string; targetName: string; onClose: () => void }> = ({ targetId, targetName, onClose }) => {
  const { success, error: toastError } = useToast();
  const [reason, setReason] = useState<ReportReason>('spam');
  const [note, setNote] = useState('');
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setProblem('');
    try {
      await profileApi.report(targetId, reason, note);
      success('Report sent', 'Thank you. The platform team will look at it.');
      onClose();
    } catch (err: any) {
      const msg = err?.response?.data?.error || 'Could not send the report.';
      setProblem(msg);
      toastError('Could not send', msg);
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      title={`Report ${targetName}`}
      subtitle="The platform team reads every report. The person is not told who reported them."
      onClose={onClose}
      width={520}
      confirmClose={note !== '' && !busy}
      footer={(requestClose) => (
        <>
          <button type="button" className="btn btn-secondary" onClick={requestClose}>Cancel</button>
          <button type="submit" form="report-form" className="btn btn-primary" disabled={busy}>{busy ? 'Sending…' : 'Send report'}</button>
        </>
      )}
    >
      <form id="report-form" onSubmit={submit} noValidate>
        <FormField label="What is the problem?" htmlFor="rp-reason">
          <select id="rp-reason" className="form-input" value={reason} onChange={(e) => setReason(e.target.value as ReportReason)}>
            {REPORT_REASONS.map((r) => <option key={r.key} value={r.key}>{r.label}</option>)}
          </select>
        </FormField>
        <FormField label="Tell us more (optional)" htmlFor="rp-note" hint={`${note.length}/300`}>
          <textarea id="rp-note" className="form-input" rows={4} maxLength={300} value={note} onChange={(e) => setNote(e.target.value)} style={{ resize: 'vertical' }} />
        </FormField>
        {problem && <div role="alert" style={{ padding: '10px 12px', borderRadius: 10, background: '#FEF2F2', color: '#991B1B', border: '1px solid #FECACA', fontSize: 13, fontWeight: 600 }}>{problem}</div>}
      </form>
    </Modal>
  );
};

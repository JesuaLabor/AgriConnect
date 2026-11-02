import React, { useState } from 'react';
import { FormField, Modal } from './tenant/TenantUi';

/** Asks why a registration is rejected: the person sees the reason when they try to sign in, so it is required. */
export const RejectReasonDialog: React.FC<{ name: string; onConfirm: (reason: string) => Promise<void>; onClose: () => void }> = ({ name, onConfirm, onClose }) => {
  const [reason, setReason] = useState('');
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (reason.trim().length < 3) {
      setProblem('Write a short reason. It is shown to the person.');
      return;
    }
    setBusy(true);
    try {
      await onConfirm(reason.trim());
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      title={`Reject ${name || 'this registration'}`}
      subtitle="The person sees this reason when they try to sign in."
      onClose={onClose}
      width={460}
      footer={(requestClose) => (
        <>
          <button type="button" className="btn btn-secondary" onClick={requestClose}>Cancel</button>
          <button type="submit" form="reject-reason-form" className="btn btn-primary" disabled={busy}>{busy ? 'Rejecting…' : 'Reject registration'}</button>
        </>
      )}
    >
      <form id="reject-reason-form" onSubmit={submit} noValidate>
        <FormField label="Reason" htmlFor="reject-reason" error={problem}>
          <textarea id="reject-reason" className="form-input" rows={3} maxLength={300} value={reason} onChange={(e) => setReason(e.target.value)} placeholder="For example: not a farmer of this municipality" />
        </FormField>
      </form>
    </Modal>
  );
};

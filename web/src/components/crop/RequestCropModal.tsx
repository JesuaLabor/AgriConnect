import React, { useState } from 'react';
import { cropApi } from '../../api/crop';
import { useToast } from '../../contexts/ToastContext';
import { CROP_CATEGORIES, CROP_UNITS } from '../../types/crop';
import type { CropCategory } from '../../types/crop';
import { FormField, Modal } from '../tenant/TenantUi';

/** Staff ask the Platform Admin to add a crop that is not in the catalog yet. */
export const RequestCropModal: React.FC<{ initialName?: string; onClose: () => void; onSent: () => void }> = ({ initialName = '', onClose, onSent }) => {
  const { success } = useToast();
  const [name, setName] = useState(initialName);
  const [category, setCategory] = useState<CropCategory>('vegetables');
  const [unit, setUnit] = useState('kg');
  const [notes, setNotes] = useState('');
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (name.trim().length < 2) {
      setProblem('Enter the crop’s name.');
      return;
    }
    setBusy(true);
    setProblem('');
    try {
      await cropApi.request({ name: name.trim(), category, unit, notes: notes.trim() });
      success('Request sent', `The platform administrator will review “${name.trim()}”. You will be notified.`);
      onSent();
      onClose();
    } catch (err: any) {
      setProblem(err?.response?.data?.error || 'Could not send the request. Please try again.');
    } finally {
      setBusy(false);
    }
  };

  const dirty = name.trim() !== initialName.trim() || notes.trim() !== '';

  return (
    <Modal
      title="Request a crop"
      subtitle="Only the platform administrator can add crops, so every municipality uses the same names."
      onClose={onClose}
      confirmClose={dirty && !busy}
      width={480}
      footer={(requestClose) => (
        <>
          <button type="button" className="btn btn-secondary" onClick={requestClose}>Cancel</button>
          <button type="submit" form="request-crop-form" className="btn btn-primary" disabled={busy}>{busy ? 'Sending…' : 'Send request'}</button>
        </>
      )}
    >
      <form id="request-crop-form" onSubmit={submit} noValidate>
        <FormField label="Crop name" htmlFor="rc-name" required hint="Use the common name, for example “Okra”.">
          <input id="rc-name" className="form-input" value={name} maxLength={80} autoFocus onChange={(e) => setName(e.target.value)} />
        </FormField>
        <FormField label="Category" htmlFor="rc-cat" required>
          <select id="rc-cat" className="form-input" value={category} onChange={(e) => setCategory(e.target.value as CropCategory)}>
            {CROP_CATEGORIES.map((c) => <option key={c.value} value={c.value}>{c.label}</option>)}
          </select>
        </FormField>
        <FormField label="Usual unit" htmlFor="rc-unit">
          <select id="rc-unit" className="form-input" value={unit} onChange={(e) => setUnit(e.target.value)}>
            {CROP_UNITS.map((u) => <option key={u} value={u}>{u}</option>)}
          </select>
        </FormField>
        <FormField label="Note for the administrator (optional)" htmlFor="rc-notes" hint="For example another name farmers use for it.">
          <textarea id="rc-notes" className="form-input" rows={3} maxLength={500} value={notes} onChange={(e) => setNotes(e.target.value)} />
        </FormField>
        {problem && <div role="alert" style={{ padding: '10px 12px', borderRadius: '10px', background: '#FEF2F2', color: '#991B1B', fontSize: '13px', fontWeight: 600 }}>{problem}</div>}
      </form>
    </Modal>
  );
};

import React, { useState } from 'react';
import { FormField, Modal } from '../tenant/TenantUi';
import { financialApi } from '../../api/financial';
import { useToast } from '../../contexts/ToastContext';
import type { EntryType, FinancialCategory } from '../../types/financial';
import { CATEGORIES_FOR, CATEGORY_LABEL, MAX_CROP, MAX_NOTES, MAX_TITLE, amountProblem, pesos, todayYmd } from './financeUtils';

interface Props {
  startType: EntryType;
  onClose: () => void;
  /** Called after the record was saved, so the page can reload its numbers. */
  onSaved: () => void;
}

const defaultCategory = (t: EntryType): FinancialCategory => (t === 'income' ? 'produce_sale' : 'fertilizer');

export const AddRecordModal: React.FC<Props> = ({ startType, onClose, onSaved }) => {
  const toast = useToast();
  const today = todayYmd();
  const [type, setType] = useState<EntryType>(startType);
  const [category, setCategory] = useState<FinancialCategory>(defaultCategory(startType));
  const [title, setTitle] = useState('');
  const [amount, setAmount] = useState('');
  const [date, setDate] = useState(today);
  const [crop, setCrop] = useState('');
  const [notes, setNotes] = useState('');
  const [errors, setErrors] = useState<{ title?: string; amount?: string; date?: string }>({});
  const [saving, setSaving] = useState(false);
  const dirty = title !== '' || amount !== '' || crop !== '' || notes !== '' || date !== today;

  const chooseType = (t: EntryType) => {
    setType(t);
    if (!CATEGORIES_FOR[t].includes(category)) setCategory(defaultCategory(t)); // only categories that fit the side are offered
  };

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (saving) return;
    const next: typeof errors = {};
    if (title.trim() === '') next.title = 'Write what this record is for.';
    const a = amountProblem(amount);
    if (a) next.amount = a;
    if (date === '' || date > today) next.date = date === '' ? 'Choose the date.' : 'The date cannot be in the future.';
    setErrors(next);
    if (Object.keys(next).length > 0) {
      document.getElementById(next.title ? 'fin-title' : next.amount ? 'fin-amount' : 'fin-date')?.focus();
      return;
    }
    setSaving(true);
    try {
      const value = Number(amount.trim().replace(/,/g, ''));
      await financialApi.createEntry({ type, category, title: title.trim(), amount: value, date, ...(crop.trim() ? { relatedCrop: crop.trim() } : {}), ...(notes.trim() ? { notes: notes.trim() } : {}) });
      toast.success(type === 'income' ? 'Sale saved' : 'Expense saved', `${title.trim()}: ${pesos(value)}`);
      onSaved();
    } catch (err: any) {
      toast.error('Record not saved', err?.response?.data?.error || 'Please check your connection and try again. Nothing was saved.');
      setSaving(false);
    }
  };

  const isIn = type === 'income';
  return (
    <Modal
      title={isIn ? 'Add money earned' : 'Add money spent'}
      subtitle="Saved in your private farm records. Only you can see them."
      onClose={onClose}
      confirmClose={dirty && !saving}
      width={520}
      footer={(requestClose) => (
        <>
          <button type="button" className="btn btn-secondary" onClick={requestClose} disabled={saving}>Cancel</button>
          <button type="submit" form="fin-form" className="btn btn-primary" disabled={saving}>{saving ? 'Saving...' : 'Save record'}</button>
        </>
      )}
    >
      <form id="fin-form" onSubmit={submit} noValidate>
        <fieldset style={{ border: 0, padding: 0, margin: 0 }}>
          <legend className="fin-sr">Kind of record</legend>
          <div className="fin-seg">
            <label><input type="radio" name="fin-type" checked={isIn} onChange={() => chooseType('income')} /> Money earned</label>
            <label><input type="radio" name="fin-type" checked={!isIn} onChange={() => chooseType('expense')} /> Money spent</label>
          </div>
        </fieldset>

        <FormField label="What is this for?" htmlFor="fin-title" required error={errors.title}>
          <input id="fin-title" className="form-input" value={title} maxLength={MAX_TITLE} onChange={(e) => setTitle(e.target.value)} aria-invalid={!!errors.title} aria-describedby={errors.title ? 'fin-title-err' : undefined}
            placeholder={isIn ? 'e.g. Sold 100 kg tomatoes' : 'e.g. Bought 3 bags of fertilizer'} autoComplete="off" />
        </FormField>

        <div className="fin-field-row">
          <FormField label="Amount in pesos" htmlFor="fin-amount" required error={errors.amount}>
            <input id="fin-amount" className="form-input" value={amount} inputMode="decimal" onChange={(e) => setAmount(e.target.value)} aria-invalid={!!errors.amount} aria-describedby={errors.amount ? 'fin-amount-err' : undefined} placeholder="e.g. 2500" autoComplete="off" />
          </FormField>
          <FormField label="Date" htmlFor="fin-date" required error={errors.date}>
            <input id="fin-date" type="date" className="form-input" value={date} max={today} onChange={(e) => setDate(e.target.value)} aria-invalid={!!errors.date} aria-describedby={errors.date ? 'fin-date-err' : undefined} />
          </FormField>
        </div>

        <div className="fin-field-row">
          <FormField label="Category" htmlFor="fin-category">
            <select id="fin-category" className="form-input" value={category} onChange={(e) => setCategory(e.target.value as FinancialCategory)}>
              {CATEGORIES_FOR[type].map((c) => <option key={c} value={c}>{CATEGORY_LABEL[c]}</option>)}
            </select>
          </FormField>
          <FormField label="Crop (optional)" htmlFor="fin-crop">
            <input id="fin-crop" className="form-input" value={crop} maxLength={MAX_CROP} onChange={(e) => setCrop(e.target.value)} placeholder="e.g. Tomato" autoComplete="off" />
          </FormField>
        </div>

        <FormField label="Note (optional)" htmlFor="fin-notes">
          <textarea id="fin-notes" className="form-input fin-textarea" value={notes} maxLength={MAX_NOTES} onChange={(e) => setNotes(e.target.value)} />
        </FormField>
      </form>
    </Modal>
  );
};

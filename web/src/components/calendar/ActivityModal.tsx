import React, { useState } from 'react';
import { FormField, Modal } from '../tenant/TenantUi';
import { farmCalendarApi } from '../../api/farmCalendar';
import { useToast } from '../../contexts/ToastContext';
import type { ActivityKind, FarmActivity } from '../../types/farmCalendar';
import { KINDS, MAX_CROP, MAX_NOTES, MAX_TITLE, activityKey, addYears, dayKey, kindInfo, todayDay } from './calendarUtils';

export interface ActivityPreset { kind?: ActivityKind; date?: string }

interface Props {
  /** The activity being changed, or null to add one. */
  activity: FarmActivity | null;
  /** A kind and day to start an new activity from (a template button, or a tapped day). */
  preset?: ActivityPreset;
  onClose: () => void;
  onSaved: () => void;
}

const yearsFrom = (years: number): string => dayKey(addYears(todayDay(), years));

export const ActivityModal: React.FC<Props> = ({ activity, preset, onClose, onSaved }) => {
  const toast = useToast();
  const today = dayKey(todayDay());
  const startKind = activity?.kind ?? preset?.kind ?? 'planting';
  const startTitle = activity?.title ?? kindInfo(startKind).title;
  const startDate = activity ? activityKey(activity) : preset?.date ?? today;
  const [kind, setKind] = useState<ActivityKind>(startKind);
  const [title, setTitle] = useState(startTitle);
  const [titleTouched, setTitleTouched] = useState(!!activity);
  const [date, setDate] = useState(startDate);
  const [crop, setCrop] = useState(activity?.crop ?? '');
  const [notes, setNotes] = useState(activity?.notes ?? '');
  const [errors, setErrors] = useState<{ title?: string; date?: string }>({});
  const [saving, setSaving] = useState(false);
  const dirty = kind !== startKind || title !== startTitle || date !== startDate || crop !== (activity?.crop ?? '') || notes !== (activity?.notes ?? '');
  // a new activity can go back 2 years; an old one being edited may keep its own date
  const min = activity && activityKey(activity) < yearsFrom(-2) ? activityKey(activity) : yearsFrom(-2);
  const max = yearsFrom(3);

  const chooseKind = (k: ActivityKind) => {
    setKind(k);
    if (!titleTouched) setTitle(kindInfo(k).title); // the title follows the kind until the farmer writes their own
  };

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (saving) return;
    const next: typeof errors = {};
    if (title.trim() === '') next.title = 'Write what the work is.';
    if (date === '') next.date = 'Choose the date.';
    else if (date < min || date > max) next.date = activity ? 'Choose a date within the next 3 years, or keep the original one.' : 'Choose a date within the last 2 years or the next 3 years.';
    setErrors(next);
    if (next.title || next.date) {
      document.getElementById(next.title ? 'cal-title' : 'cal-date')?.focus();
      return;
    }
    setSaving(true);
    const payload = { kind, title: title.trim(), date, crop: crop.trim(), notes: notes.trim() };
    try {
      if (activity) await farmCalendarApi.update(activity.id, payload);
      else await farmCalendarApi.create(payload);
      toast.success(activity ? 'Activity updated' : 'Activity added', payload.title);
      onSaved();
    } catch (err: any) {
      toast.error('Activity not saved', err?.response?.data?.error || 'Please check your connection and try again. Nothing was saved.');
      setSaving(false);
    }
  };

  return (
    <Modal
      title={activity ? 'Edit activity' : 'Add farm activity'}
      subtitle="Saved in your private farm calendar. Only you can see it."
      onClose={onClose}
      confirmClose={dirty && !saving}
      width={520}
      footer={(requestClose) => (
        <>
          <button type="button" className="btn btn-secondary" onClick={requestClose} disabled={saving}>Cancel</button>
          <button type="submit" form="cal-form" className="btn btn-primary" disabled={saving}>{saving ? 'Saving...' : activity ? 'Save changes' : 'Add to calendar'}</button>
        </>
      )}
    >
      <form id="cal-form" onSubmit={submit} noValidate>
        <FormField label="Kind of work" htmlFor="cal-kind">
          <select id="cal-kind" className="form-input" value={kind} onChange={(e) => chooseKind(e.target.value as ActivityKind)}>
            {KINDS.map((k) => <option key={k.key} value={k.key}>{k.label}</option>)}
          </select>
        </FormField>
        <FormField label="What is the work?" htmlFor="cal-title" required error={errors.title}>
          <input id="cal-title" className="form-input" value={title} maxLength={MAX_TITLE} onChange={(e) => { setTitle(e.target.value); setTitleTouched(true); }} aria-invalid={!!errors.title} aria-describedby={errors.title ? 'cal-title-err' : undefined} placeholder="e.g. Transplant tomato seedlings" autoComplete="off" />
        </FormField>
        <div className="cal-field-row">
          <FormField label="Date" htmlFor="cal-date" required error={errors.date}>
            <input id="cal-date" type="date" className="form-input" value={date} min={min} max={max} onChange={(e) => setDate(e.target.value)} aria-invalid={!!errors.date} aria-describedby={errors.date ? 'cal-date-err' : undefined} />
          </FormField>
          <FormField label="Crop (optional)" htmlFor="cal-crop">
            <input id="cal-crop" className="form-input" value={crop} maxLength={MAX_CROP} onChange={(e) => setCrop(e.target.value)} placeholder="e.g. Tomato" autoComplete="off" />
          </FormField>
        </div>
        <FormField label="Note (optional)" htmlFor="cal-notes">
          <textarea id="cal-notes" className="form-input cal-textarea" value={notes} maxLength={MAX_NOTES} onChange={(e) => setNotes(e.target.value)} />
        </FormField>
      </form>
    </Modal>
  );
};

import React, { useEffect, useState } from 'react';
import { useNavigate, useParams } from 'react-router-dom';
import { CommunityShell } from '../components/community/CommunityShell';
import { FormField } from '../components/tenant/TenantUi';
import { Icon } from '../components/Icon';
import { api, getImageUrl } from '../api';
import { guidesApi } from '../api/guides';
import { useToast } from '../contexts/ToastContext';
import { GUIDE_LANGUAGES, GUIDE_TOPICS } from '../types/guide';
import type { GuideInput, GuideStep } from '../types/guide';

const EMPTY: GuideInput = { title: '', summary: '', topic: 'crop', language: 'english', overview: '', materials: [], steps: [{ title: '', details: '' }], warning: '', coverUrl: '' };

/** Write or edit a field guide (`/community/guides/new`, `/community/guides/:id/edit`). The server checks who may. */
export const GuideEditorPage: React.FC = () => {
  const { id } = useParams();
  const navigate = useNavigate();
  const toast = useToast();
  const [form, setForm] = useState<GuideInput>(EMPTY);
  const [status, setStatus] = useState<string>('draft');
  const [loading, setLoading] = useState(!!id);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');

  useEffect(() => {
    if (!id) return;
    guidesApi.get(id).then((g) => {
      setForm({ title: g.title, summary: g.summary, topic: g.topic, language: g.language, overview: g.overview, materials: g.materials, steps: g.steps.length ? g.steps : EMPTY.steps, warning: g.warning ?? '', coverUrl: g.coverUrl ?? '' });
      setStatus(g.status);
    }).catch(() => setError('This guide could not be opened.')).finally(() => setLoading(false));
  }, [id]);

  const set = <K extends keyof GuideInput>(k: K, v: GuideInput[K]) => setForm((f) => ({ ...f, [k]: v }));
  const setStep = (i: number, patch: Partial<GuideStep>) => set('steps', form.steps.map((s, j) => (j === i ? { ...s, ...patch } : s)));

  const save = async (publish: boolean) => {
    setSaving(true);
    setError('');
    try {
      const input = { ...form, publish: publish && !id };
      const g = id ? await guidesApi.update(id, input) : await guidesApi.create(input);
      if (publish && g.status !== 'published') await guidesApi.publish(g.id);
      toast.success(publish ? 'Guide published' : 'Guide saved', '');
      navigate('/community#guides');
    } catch (e) {
      setError((e as { response?: { data?: { error?: string } } }).response?.data?.error ?? 'The guide could not be saved.');
    } finally {
      setSaving(false);
    }
  };

  const cover = async (file?: File) => {
    if (!file) return;
    try {
      set('coverUrl', (await api.uploadImage(file)).url);
    } catch {
      setError('The picture could not be uploaded.');
    }
  };

  if (loading) return <CommunityShell><div className="card" role="status" style={{ padding: 32 }}>Loading...</div></CommunityShell>;

  return (
    <CommunityShell>
      <form className="guide-editor card" style={{ padding: 24 }} onSubmit={(e) => { e.preventDefault(); save(status === 'published'); }}>
        <h1 style={{ fontSize: 26, marginTop: 0 }}>{id ? 'Edit guide' : 'Write a guide'}</h1>
        {error && <div role="alert" className="alert alert-error" style={{ marginBottom: 14 }}>{error}</div>}

        <FormField label="Title" htmlFor="g-title" required><input id="g-title" className="form-input" maxLength={120} value={form.title} onChange={(e) => set('title', e.target.value)} required /></FormField>
        <FormField label="Summary" htmlFor="g-summary" required hint="One or two sentences shown on the card."><textarea id="g-summary" className="form-input" rows={2} maxLength={300} value={form.summary} onChange={(e) => set('summary', e.target.value)} /></FormField>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(200px, 1fr))', gap: 12 }}>
          <FormField label="Topic" htmlFor="g-topic"><select id="g-topic" className="form-input" value={form.topic} onChange={(e) => set('topic', e.target.value as GuideInput['topic'])}>{GUIDE_TOPICS.map((t) => <option key={t.key} value={t.key}>{t.label}</option>)}</select></FormField>
          <FormField label="Language" htmlFor="g-lang"><select id="g-lang" className="form-input" value={form.language} onChange={(e) => set('language', e.target.value as GuideInput['language'])}>{GUIDE_LANGUAGES.map((l) => <option key={l.key} value={l.key}>{l.label}</option>)}</select></FormField>
        </div>

        <FormField label="Cover picture" htmlFor="g-cover" hint="Optional.">
          {form.coverUrl && <img src={getImageUrl(form.coverUrl)} alt="" style={{ width: '100%', maxHeight: 200, objectFit: 'cover', borderRadius: 12, marginBottom: 8 }} />}
          <div style={{ display: 'flex', gap: 8 }}>
            <input id="g-cover" type="file" accept="image/*" onChange={(e) => cover(e.target.files?.[0])} />
            {form.coverUrl && <button type="button" className="btn btn-secondary" onClick={() => set('coverUrl', '')}>Remove picture</button>}
          </div>
        </FormField>

        <FormField label="Overview" htmlFor="g-overview" required hint="Why this matters and when to use it."><textarea id="g-overview" className="form-input" rows={4} maxLength={2000} value={form.overview} onChange={(e) => set('overview', e.target.value)} /></FormField>
        <FormField label="What you need (one per line)" htmlFor="g-materials"><textarea id="g-materials" className="form-input" rows={4} value={form.materials.join('\n')} onChange={(e) => set('materials', e.target.value.split('\n'))} /></FormField>

        <h2 style={{ fontSize: 18 }} data-guide="guide-steps">Steps</h2>
        {form.steps.map((s, i) => (
          <div key={i} className="repeat-row">
            <input className="form-input" aria-label={`Step ${i + 1} title`} placeholder={`Step ${i + 1} title`} maxLength={120} value={s.title} onChange={(e) => setStep(i, { title: e.target.value })} />
            <textarea className="form-input" aria-label={`Step ${i + 1} details`} placeholder="What to do" rows={3} maxLength={1000} value={s.details} onChange={(e) => setStep(i, { details: e.target.value })} />
            <button type="button" className="btn btn-secondary" disabled={form.steps.length === 1} onClick={() => set('steps', form.steps.filter((_, j) => j !== i))}><Icon name="trash" /> Remove step</button>
          </div>
        ))}
        {form.steps.length < 15 && <button type="button" className="btn btn-secondary" onClick={() => set('steps', [...form.steps, { title: '', details: '' }])}><Icon name="plus" /> Add a step</button>}

        <FormField label="Safety warning" htmlFor="g-warning" hint="Optional. Shown in red at the end."><textarea id="g-warning" className="form-input" rows={2} maxLength={500} value={form.warning} onChange={(e) => set('warning', e.target.value)} /></FormField>

        <div style={{ display: 'flex', gap: 10, flexWrap: 'wrap', marginTop: 8 }}>
          {status === 'published' ? (
            <button type="submit" className="btn btn-primary" disabled={saving}>Save changes</button>
          ) : (
            <>
              <button type="button" className="btn btn-primary" data-guide="guide-publish" disabled={saving} onClick={() => save(true)}>Publish</button>
              <button type="submit" className="btn btn-secondary" disabled={saving}>Save as draft</button>
            </>
          )}
          <button type="button" className="btn btn-secondary" onClick={() => navigate('/community#guides')}>Cancel</button>
        </div>
      </form>
    </CommunityShell>
  );
};

import React, { useCallback, useEffect, useMemo, useState } from 'react';
import { Navigate } from 'react-router-dom';
import { catalogApi, cropApi } from '../api/crop';
import { useAuth } from '../contexts/AuthContext';
import { useToast } from '../contexts/ToastContext';
import { CropGlyph } from '../components/CropPicker';
import { FormField, Modal, StatusChip } from '../components/tenant/TenantUi';
import { Icon } from '../components/Icon';
import { CROP_EMOJI_SUGGESTIONS } from '../data/cropEmoji';
import { categoryLabel, CROP_CATEGORIES, CROP_UNITS } from '../types/crop';
import type { CropCategory, CropInput, CropListItem, CropRequest, UnmatchedPriceName } from '../types/crop';
import { formatDate } from '../utils/formatDate';

const apiError = (e: any, fallback: string): string => e?.response?.data?.error || fallback;

type Tab = 'catalog' | 'requests' | 'unmatched';

interface CropForm {
  name: string;
  localNames: string;
  category: CropCategory;
  units: string[];
  defaultUnit: string;
  emoji: string;
}

const emptyForm: CropForm = { name: '', localNames: '', category: 'vegetables', units: ['kg'], defaultUnit: 'kg', emoji: '' };

const formOf = (c: CropListItem): CropForm => ({
  name: c.name, localNames: c.localNames.join(', '), category: c.category, units: c.units, defaultUnit: c.defaultUnit, emoji: c.emoji ?? '',
});

const toInput = (f: CropForm): CropInput => ({
  name: f.name.trim(),
  localNames: f.localNames.split(',').map((s) => s.trim()).filter(Boolean),
  category: f.category,
  units: f.units,
  defaultUnit: f.defaultUnit,
  emoji: f.emoji.trim(),
});

/** The fields every crop has; used by the add/edit dialog and by approving a request. */
const CropFields: React.FC<{ form: CropForm; set: (patch: Partial<CropForm>) => void; prefix: string }> = ({ form, set, prefix }) => {
  const toggleUnit = (u: string) => {
    const units = form.units.includes(u) ? form.units.filter((x) => x !== u) : [...form.units, u];
    // The default unit must stay one of the allowed units.
    set({ units, defaultUnit: units.includes(form.defaultUnit) ? form.defaultUnit : units[0] ?? form.defaultUnit });
  };
  return (
    <>
      <FormField label="Name" htmlFor={`${prefix}-name`} required hint="The common English name, for example “Sweet Potato”.">
        <input id={`${prefix}-name`} className="form-input" value={form.name} maxLength={80} onChange={(e) => set({ name: e.target.value })} autoFocus />
      </FormField>
      <FormField label="Local names" htmlFor={`${prefix}-local`} hint="Separate with commas, for example “Camote, Kamote”. They also stop duplicates.">
        <input id={`${prefix}-local`} className="form-input" value={form.localNames} onChange={(e) => set({ localNames: e.target.value })} />
      </FormField>
      <FormField label="Category" htmlFor={`${prefix}-cat`} required>
        <select id={`${prefix}-cat`} className="form-input" value={form.category} onChange={(e) => set({ category: e.target.value as CropCategory })}>
          {CROP_CATEGORIES.map((c) => <option key={c.value} value={c.value}>{c.label}</option>)}
        </select>
      </FormField>
      <FormField label="Units prices can use" htmlFor={`${prefix}-units`} required>
        <div id={`${prefix}-units`} role="group" aria-label="Units" style={{ display: 'flex', flexWrap: 'wrap', gap: '6px' }}>
          {CROP_UNITS.map((u) => (
            <button key={u} type="button" className="cc-chip" aria-pressed={form.units.includes(u)} onClick={() => toggleUnit(u)}>{u}</button>
          ))}
        </div>
      </FormField>
      <FormField label="Default unit" htmlFor={`${prefix}-du`} required>
        <select id={`${prefix}-du`} className="form-input" value={form.defaultUnit} onChange={(e) => set({ defaultUnit: e.target.value })}>
          {form.units.map((u) => <option key={u} value={u}>{u}</option>)}
        </select>
      </FormField>
      <FormField label="Emoji (optional)" htmlFor={`${prefix}-emoji`} hint="Shown on the crop’s card. Leave empty for a plain icon.">
        <input id={`${prefix}-emoji`} className="form-input" value={form.emoji} maxLength={8} onChange={(e) => set({ emoji: e.target.value })} style={{ maxWidth: 120 }} />
        <div style={{ display: 'flex', flexWrap: 'wrap', gap: 4, marginTop: 8 }}>
          {CROP_EMOJI_SUGGESTIONS.map((e) => (
            <button key={e} type="button" className="cc-emoji" aria-label={`Use ${e}`} onClick={() => set({ emoji: e })}>{e}</button>
          ))}
        </div>
      </FormField>
    </>
  );
};

const useForm = (initial: CropForm) => {
  const [form, setForm] = useState<CropForm>(initial);
  const set = (patch: Partial<CropForm>) => setForm((f) => ({ ...f, ...patch }));
  const dirty = JSON.stringify(form) !== JSON.stringify(initial);
  return { form, set, dirty };
};

const ErrorBox: React.FC<{ text: string }> = ({ text }) =>
  text ? <div role="alert" style={{ padding: '10px 12px', borderRadius: '10px', background: '#FEF2F2', color: '#991B1B', fontSize: '13px', fontWeight: 600 }}>{text}</div> : null;

const CropModal: React.FC<{ crop?: CropListItem; onClose: () => void; onSaved: () => void }> = ({ crop, onClose, onSaved }) => {
  const { success } = useToast();
  const { form, set, dirty } = useForm(crop ? formOf(crop) : emptyForm);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (form.name.trim().length < 2) return setProblem('Enter the crop’s name.');
    if (form.units.length === 0) return setProblem('Choose at least one unit.');
    setBusy(true);
    setProblem('');
    try {
      if (crop) await catalogApi.update(crop.id, toInput(form));
      else await catalogApi.create(toInput(form));
      success(crop ? 'Crop updated' : 'Crop added', form.name.trim());
      onSaved();
      onClose();
    } catch (err: any) {
      setProblem(apiError(err, 'Could not save the crop.'));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      title={crop ? `Edit ${crop.name}` : 'Add a crop'}
      subtitle={crop && crop.priceCount > 0 ? `Renaming also updates its ${crop.priceCount} price record${crop.priceCount === 1 ? '' : 's'}.` : undefined}
      onClose={onClose}
      confirmClose={dirty && !busy}
      footer={(requestClose) => (
        <>
          <button type="button" className="btn btn-secondary" onClick={requestClose}>Cancel</button>
          <button type="submit" form="crop-form" className="btn btn-primary" disabled={busy || (!!crop && !dirty)}>{busy ? 'Saving…' : crop ? 'Save changes' : 'Add crop'}</button>
        </>
      )}
    >
      <form id="crop-form" onSubmit={submit} noValidate>
        <CropFields form={form} set={set} prefix="cf" />
        <ErrorBox text={problem} />
      </form>
    </Modal>
  );
};

/** Approve a request: create the crop (with corrections) or link the request to a crop that already exists. */
const ApproveModal: React.FC<{ request: CropRequest; crops: CropListItem[]; onClose: () => void; onDone: () => void }> = ({ request, crops, onClose, onDone }) => {
  const { success } = useToast();
  const initial: CropForm = { ...emptyForm, name: request.name, category: request.suggestedCategory, units: [request.suggestedUnit || 'kg'], defaultUnit: request.suggestedUnit || 'kg' };
  const { form, set, dirty } = useForm(initial);
  const [mode, setMode] = useState<'new' | 'link'>('new');
  const [linkId, setLinkId] = useState('');
  const [note, setNote] = useState('');
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');
  const active = crops.filter((c) => c.active);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (mode === 'link' && !linkId) return setProblem('Choose the crop to link this request to.');
    if (mode === 'new' && form.units.length === 0) return setProblem('Choose at least one unit.');
    setBusy(true);
    setProblem('');
    try {
      await catalogApi.approve(request.id, mode === 'link' ? { linkCropId: linkId, note: note.trim() } : { ...toInput(form), note: note.trim() });
      success('Request approved', `${request.tenantName} has been told.`);
      onDone();
      onClose();
    } catch (err: any) {
      setProblem(apiError(err, 'Could not approve the request.'));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      title={`Approve “${request.name}”`}
      subtitle={`Requested by ${request.requestedByName} · ${request.tenantName}`}
      onClose={onClose}
      confirmClose={(dirty || note !== '' || linkId !== '') && !busy}
      footer={(requestClose) => (
        <>
          <button type="button" className="btn btn-secondary" onClick={requestClose}>Cancel</button>
          <button type="submit" form="approve-form" className="btn btn-primary" disabled={busy}>{busy ? 'Approving…' : 'Approve'}</button>
        </>
      )}
    >
      <form id="approve-form" onSubmit={submit} noValidate>
        {request.notes && <p style={{ margin: '0 0 14px 0', padding: '10px 12px', borderRadius: 10, background: 'rgba(100,116,139,0.12)', fontSize: 13 }}>Their note: {request.notes}</p>}
        <div role="radiogroup" aria-label="How to approve" style={{ display: 'flex', gap: 8, marginBottom: 14, flexWrap: 'wrap' }}>
          <button type="button" role="radio" aria-checked={mode === 'new'} className="cc-chip" aria-pressed={mode === 'new'} onClick={() => setMode('new')}>Add as a new crop</button>
          <button type="button" role="radio" aria-checked={mode === 'link'} className="cc-chip" aria-pressed={mode === 'link'} onClick={() => setMode('link')}>It is already listed</button>
        </div>
        {mode === 'new' ? (
          <CropFields form={form} set={set} prefix="ap" />
        ) : (
          <FormField label="Existing crop" htmlFor="ap-link" required hint="No new crop is created; the municipality is told to use this one.">
            <select id="ap-link" className="form-input" value={linkId} onChange={(e) => setLinkId(e.target.value)}>
              <option value="">Choose a crop…</option>
              {active.map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}
            </select>
          </FormField>
        )}
        <FormField label="Note to the municipality (optional)" htmlFor="ap-note">
          <input id="ap-note" className="form-input" value={note} maxLength={300} onChange={(e) => setNote(e.target.value)} />
        </FormField>
        <ErrorBox text={problem} />
      </form>
    </Modal>
  );
};

const RejectModal: React.FC<{ request: CropRequest; onClose: () => void; onDone: () => void }> = ({ request, onClose, onDone }) => {
  const { success } = useToast();
  const [note, setNote] = useState('');
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (note.trim().length < 2) return setProblem('Tell the municipality why.');
    setBusy(true);
    setProblem('');
    try {
      await catalogApi.reject(request.id, note.trim());
      success('Request declined', `${request.tenantName} has been told.`);
      onDone();
      onClose();
    } catch (err: any) {
      setProblem(apiError(err, 'Could not decline the request.'));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      title={`Decline “${request.name}”?`}
      subtitle={`${request.tenantName} will see your reason.`}
      onClose={onClose}
      confirmClose={note !== '' && !busy}
      width={480}
      footer={(requestClose) => (
        <>
          <button type="button" className="btn btn-secondary" onClick={requestClose}>Cancel</button>
          <button type="submit" form="reject-form" className="btn" disabled={busy} style={{ background: '#DC2626', color: '#FFFFFF' }}>{busy ? 'Declining…' : 'Decline'}</button>
        </>
      )}
    >
      <form id="reject-form" onSubmit={submit} noValidate>
        <FormField label="Reason" htmlFor="rj-note" required hint="For example: already listed as “Okra”, or not an agricultural product.">
          <textarea id="rj-note" className="form-input" rows={3} maxLength={300} value={note} onChange={(e) => setNote(e.target.value)} autoFocus />
        </FormField>
        <ErrorBox text={problem} />
      </form>
    </Modal>
  );
};

export const CropCatalogPage: React.FC = () => {
  const { user } = useAuth();
  const { success, error: toastError } = useToast();
  const isPlatform = user?.role === 'super_admin';

  const [tab, setTab] = useState<Tab>('catalog');
  const [crops, setCrops] = useState<CropListItem[]>([]);
  const [requests, setRequests] = useState<CropRequest[]>([]);
  const [unmatched, setUnmatched] = useState<UnmatchedPriceName[]>([]);
  const [loading, setLoading] = useState(true);
  const [failed, setFailed] = useState(false);
  const [query, setQuery] = useState('');
  const [category, setCategory] = useState('all');
  const [showRetired, setShowRetired] = useState(false);
  const [editing, setEditing] = useState<CropListItem | 'new' | null>(null);
  const [approving, setApproving] = useState<CropRequest | null>(null);
  const [rejecting, setRejecting] = useState<CropRequest | null>(null);
  const [assignTo, setAssignTo] = useState<Record<string, string>>({});
  const [busyKey, setBusyKey] = useState('');

  const load = useCallback(async () => {
    try {
      const [c, r, u] = await Promise.all([catalogApi.listAll(), cropApi.listRequests(), catalogApi.listUnmatched()]);
      setCrops(c);
      setRequests(r);
      setUnmatched(u);
      setFailed(false);
    } catch (e) {
      setFailed(true);
      toastError('Could not load the crop catalog', apiError(e, 'Please try again.'));
    } finally {
      setLoading(false);
    }
  }, [toastError]);

  useEffect(() => { if (isPlatform) load(); }, [isPlatform, load]);

  const pending = requests.filter((r) => r.status === 'pending');
  const decided = requests.filter((r) => r.status !== 'pending');

  const shown = useMemo(() => {
    const q = query.trim().toLowerCase();
    return crops.filter((c) =>
      (showRetired || c.active) &&
      (category === 'all' || c.category === category) &&
      (!q || [c.name, ...c.localNames].some((n) => n.toLowerCase().includes(q))));
  }, [crops, query, category, showRetired]);

  const toggleActive = async (c: CropListItem) => {
    setBusyKey(c.id);
    try {
      if (c.active) await catalogApi.retire(c.id);
      else await catalogApi.reactivate(c.id);
      success(c.active ? 'Crop retired' : 'Crop brought back', c.active ? `${c.name} can no longer be priced. Old records are kept.` : `${c.name} can be priced again.`);
      await load();
    } catch (e) {
      toastError('Could not change the crop', apiError(e, 'Please try again.'));
    } finally {
      setBusyKey('');
    }
  };

  const assign = async (name: string) => {
    const cropId = assignTo[name];
    if (!cropId) return;
    setBusyKey(name);
    try {
      const n = await catalogApi.assignUnmatched(name, cropId);
      success('Records linked', `${n} record${n === 1 ? '' : 's'} named “${name}” now use the catalog crop.`);
      await load();
    } catch (e) {
      toastError('Could not link the records', apiError(e, 'Please try again.'));
    } finally {
      setBusyKey('');
    }
  };

  if (!isPlatform) return <Navigate to="/dashboard" replace />;

  const tabBtn = (id: Tab, label: string, count?: number) => (
    <button type="button" role="tab" aria-selected={tab === id} className="cc-tab" onClick={() => setTab(id)}>
      {label}{count ? <span className="cc-count">{count}</span> : null}
    </button>
  );

  return (
    <div className="app-container" style={{ paddingBottom: 40 }}>
      <style>{`
        .cc-tabs { display: flex; gap: 4px; border-bottom: 1.5px solid var(--color-border, #E2E8F0); margin-bottom: 16px; overflow-x: auto; }
        .cc-tab { border: none; background: transparent; color: var(--color-text-secondary, #64748B); font-weight: 700; font-size: 14px; padding: 10px 14px; cursor: pointer; border-bottom: 3px solid transparent; margin-bottom: -1.5px; white-space: nowrap; min-height: 44px; }
        .cc-tab[aria-selected='true'] { color: #166534; border-bottom-color: #166534; }
        [data-theme='dark'] .cc-tab[aria-selected='true'] { color: #4ADE80; border-bottom-color: #4ADE80; }
        .cc-count { margin-left: 6px; background: #F59E0B; color: #FFFFFF; border-radius: 10px; padding: 1px 7px; font-size: 11px; }
        .cc-chip { padding: 6px 12px; border-radius: 16px; border: 1.5px solid var(--color-border, #CBD5E1); background: transparent; color: inherit; font-weight: 700; font-size: 13px; cursor: pointer; min-height: unset; }
        .cc-chip[aria-pressed='true'] { background: #166534; border-color: #166534; color: #FFFFFF; }
        .cc-emoji { border: 1px solid var(--color-border, #E2E8F0); background: transparent; border-radius: 8px; width: 36px; height: 36px; font-size: 18px; cursor: pointer; min-height: unset; padding: 0; }
        .cc-emoji:hover, .cc-emoji:focus-visible { background: rgba(22,101,52,0.12); outline: none; }
        .cc-row { display: flex; align-items: center; gap: 12px; padding: 12px 14px; border: 1.5px solid var(--color-border, #E2E8F0); border-radius: 14px; background: var(--color-surface, #FFFFFF); flex-wrap: wrap; }
        .cc-glyph { width: 42px; height: 42px; border-radius: 10px; background: rgba(22,101,52,0.10); display: flex; align-items: center; justify-content: center; font-size: 21px; flex-shrink: 0; }
        .cc-mini { padding: 5px 10px; font-size: 12px; min-height: unset; }
        .cc-empty { padding: 36px 16px; text-align: center; border: 1.5px dashed var(--color-border, #CBD5E1); border-radius: 16px; color: var(--color-text-secondary, #64748B); }
      `}</style>

      <div style={{ display: 'flex', alignItems: 'flex-start', justifyContent: 'space-between', gap: 12, flexWrap: 'wrap', marginBottom: 18 }}>
        <div>
          <h1 style={{ fontSize: 24, fontWeight: 800, margin: '0 0 4px 0', color: 'var(--color-dark-green, #0E4A27)' }}>Crop catalog</h1>
          <p style={{ fontSize: 14, color: 'var(--color-text-secondary, #64748B)', margin: 0, maxWidth: 720 }}>
            The one list of crops every municipality prices from. Crops are retired, never deleted, so old prices keep their meaning.
          </p>
        </div>
        <button type="button" className="btn btn-primary" onClick={() => setEditing('new')}>Add crop</button>
      </div>

      <div role="tablist" aria-label="Crop catalog sections" className="cc-tabs">
        {tabBtn('catalog', 'Catalog')}
        {tabBtn('requests', 'Requests', pending.length)}
        {tabBtn('unmatched', 'Unmatched names', unmatched.length)}
      </div>

      {loading ? (
        <p role="status" style={{ padding: 30, textAlign: 'center', color: 'var(--color-text-secondary)' }}>Loading…</p>
      ) : failed ? (
        <div role="alert" style={{ padding: 24, textAlign: 'center' }}>
          <p>Could not load the catalog.</p>
          <button type="button" className="btn btn-secondary" onClick={() => { setLoading(true); load(); }}>Try again</button>
        </div>
      ) : tab === 'catalog' ? (
        <>
          <div style={{ display: 'flex', gap: 10, flexWrap: 'wrap', marginBottom: 14, alignItems: 'center' }}>
            <input className="form-input" aria-label="Search crops" placeholder="Search by name or local name" value={query} onChange={(e) => setQuery(e.target.value)} style={{ flex: '1 1 220px', minWidth: 0 }} />
            <select className="form-input" aria-label="Filter by category" value={category} onChange={(e) => setCategory(e.target.value)} style={{ flex: '0 0 190px' }}>
              <option value="all">All categories</option>
              {CROP_CATEGORIES.map((c) => <option key={c.value} value={c.value}>{c.label}</option>)}
            </select>
            <label style={{ display: 'flex', gap: 6, alignItems: 'center', fontSize: 13, fontWeight: 600 }}>
              <input type="checkbox" checked={showRetired} onChange={(e) => setShowRetired(e.target.checked)} /> Show retired
            </label>
          </div>
          {shown.length === 0 ? (
            <div className="cc-empty">{crops.length === 0 ? 'No crops yet. Add the first one.' : 'No crop matches your filters.'}</div>
          ) : (
            <div style={{ display: 'grid', gap: 10 }}>
              {shown.map((c) => (
                <div key={c.id} className="cc-row" style={c.active ? undefined : { opacity: 0.75 }}>
                  <div className="cc-glyph"><CropGlyph crop={c} /></div>
                  <div style={{ flex: '1 1 200px', minWidth: 0 }}>
                    <div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
                      <strong>{c.name}</strong>
                      {!c.active && <StatusChip status="suspended" label="Retired" />}
                    </div>
                    <div style={{ fontSize: 12, color: 'var(--color-text-secondary, #64748B)', marginTop: 2 }}>
                      {categoryLabel(c.category)} · {c.units.join(', ')} · {c.priceCount} price record{c.priceCount === 1 ? '' : 's'}
                      {c.localNames.length > 0 && <> · also {c.localNames.join(', ')}</>}
                    </div>
                  </div>
                  <button type="button" className="btn btn-secondary cc-mini" onClick={() => setEditing(c)} aria-label={`Edit ${c.name}`}><Icon name="edit" /> Edit</button>
                  <button type="button" className="btn btn-secondary cc-mini" disabled={busyKey === c.id} onClick={() => toggleActive(c)} aria-label={`${c.active ? 'Retire' : 'Bring back'} ${c.name}`}>
                    {c.active ? 'Retire' : 'Bring back'}
                  </button>
                </div>
              ))}
            </div>
          )}
        </>
      ) : tab === 'requests' ? (
        <>
          <h2 style={{ fontSize: 16, fontWeight: 800, margin: '0 0 10px 0' }}>Waiting for review</h2>
          {pending.length === 0 ? (
            <div className="cc-empty">No requests are waiting.</div>
          ) : (
            <div style={{ display: 'grid', gap: 10 }}>
              {pending.map((r) => (
                <div key={r.id} className="cc-row" data-testid="catalog-row">
                  <div style={{ flex: '1 1 220px', minWidth: 0 }}>
                    <strong>{r.name}</strong>
                    <div style={{ fontSize: 12, color: 'var(--color-text-secondary, #64748B)', marginTop: 2 }}>
                      {r.tenantName} · {r.requestedByName} · {formatDate(r.createdAt)} · suggested {categoryLabel(r.suggestedCategory)}{r.suggestedUnit ? `, per ${r.suggestedUnit}` : ''}
                    </div>
                    {r.notes && <div style={{ fontSize: 13, marginTop: 4 }}>“{r.notes}”</div>}
                  </div>
                  <button type="button" className="btn btn-primary cc-mini" onClick={() => setApproving(r)}>Approve</button>
                  <button type="button" className="btn btn-secondary cc-mini" onClick={() => setRejecting(r)}>Decline</button>
                </div>
              ))}
            </div>
          )}
          {decided.length > 0 && (
            <>
              <h2 style={{ fontSize: 16, fontWeight: 800, margin: '22px 0 10px 0' }}>Decided</h2>
              <div style={{ display: 'grid', gap: 8 }}>
                {decided.slice(0, 30).map((r) => (
                  <div key={r.id} className="cc-row" style={{ fontSize: 13 }}>
                    <div style={{ flex: '1 1 220px', minWidth: 0 }}>
                      <strong>{r.name}</strong> · {r.tenantName}
                      <div style={{ color: 'var(--color-text-secondary, #64748B)' }}>{formatDate(r.decidedAt)}{r.decisionNote ? ` · ${r.decisionNote}` : ''}</div>
                    </div>
                    <StatusChip status={r.status === 'approved' ? 'active' : 'rejected'} label={r.status === 'approved' ? 'Approved' : 'Declined'} />
                  </div>
                ))}
              </div>
            </>
          )}
        </>
      ) : (
        <>
          <p style={{ fontSize: 14, color: 'var(--color-text-secondary, #64748B)', margin: '0 0 12px 0', maxWidth: 720 }}>
            These crop names were typed by hand before the catalog existed and did not match a crop exactly. They still show in price lists by name. Link each to a catalog crop so it joins the same trends.
          </p>
          {unmatched.length === 0 ? (
            <div className="cc-empty">Every price record is linked to a catalog crop.</div>
          ) : (
            <div style={{ display: 'grid', gap: 10 }}>
              {unmatched.map((u) => (
                <div key={u.name} className="cc-row">
                  <div style={{ flex: '1 1 200px', minWidth: 0 }}>
                    <strong>{u.name}</strong>
                    <div style={{ fontSize: 12, color: 'var(--color-text-secondary, #64748B)' }}>{u.count} record{u.count === 1 ? '' : 's'}</div>
                  </div>
                  <select className="form-input" aria-label={`Catalog crop for ${u.name}`} value={assignTo[u.name] ?? ''} onChange={(e) => setAssignTo({ ...assignTo, [u.name]: e.target.value })} style={{ flex: '0 1 220px', minHeight: 38 }}>
                    <option value="">Choose a crop…</option>
                    {crops.filter((c) => c.active).map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}
                  </select>
                  <button type="button" className="btn btn-primary cc-mini" disabled={!assignTo[u.name] || busyKey === u.name} onClick={() => assign(u.name)}>Link</button>
                </div>
              ))}
            </div>
          )}
        </>
      )}

      {editing && <CropModal crop={editing === 'new' ? undefined : editing} onClose={() => setEditing(null)} onSaved={load} />}
      {approving && <ApproveModal request={approving} crops={crops} onClose={() => setApproving(null)} onDone={load} />}
      {rejecting && <RejectModal request={rejecting} onClose={() => setRejecting(null)} onDone={load} />}
    </div>
  );
};

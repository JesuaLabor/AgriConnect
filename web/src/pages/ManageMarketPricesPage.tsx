import React, { useCallback, useEffect, useMemo, useState } from 'react';
import { outlierOf, priceApi } from '../api/price';
import type { OutlierInfo } from '../api/price';
import { cropApi } from '../api/crop';
import { useAuth } from '../contexts/AuthContext';
import { useToast } from '../contexts/ToastContext';
import { TableRowSkeleton } from '../components/PageSkeletons';
import { CropGlyph, CropPicker } from '../components/CropPicker';
import { RequestCropModal } from '../components/crop/RequestCropModal';
import { FormField, Modal, StatusChip } from '../components/tenant/TenantUi';
import { Icon } from '../components/Icon';
import { usePlaceLists } from '../hooks/usePlaceLists';
import { hasPermission, isLguRole, PERM } from '../utils/roles';
import { formatDate, formatDay, localToday } from '../utils/formatDate';
import { OutlierConfirm, PriceHint } from '../components/prices/PriceHint';
import { EditedNote } from '../components/prices/EditedNote';
import { BulkPriceEntry } from '../components/prices/BulkPriceEntry';
import { categoryLabel, CROP_CATEGORIES } from '../types/crop';
import type { Crop, CropRequest } from '../types/crop';
import type { MarketPrice } from '../types/price';

const ALL_REGIONS = 'All Regions (National View)';
const today = localToday;
const apiError = (e: any, fallback: string): string => e?.response?.data?.error || fallback;

const REQUEST_CHIP: Record<string, { status: string; label: string }> = {
  pending: { status: 'pending', label: 'Waiting for review' },
  approved: { status: 'active', label: 'Added' },
  rejected: { status: 'rejected', label: 'Declined' },
};

/** Correct a recorded price. Everything but the crop can change; the old values stay in the audit trail. */
const EditPriceModal: React.FC<{ record: MarketPrice; crop?: Crop; onClose: () => void; onSaved: () => void }> = ({ record, crop, onClose, onSaved }) => {
  const { success } = useToast();
  const [price, setPrice] = useState(String(record.price));
  const [unit, setUnit] = useState(record.unit);
  const [date, setDate] = useState(record.recordedAt.slice(0, 10));
  const [location, setLocation] = useState(record.marketLocation);
  const [source, setSource] = useState(record.source);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');
  const [outlier, setOutlier] = useState<OutlierInfo | null>(null);

  const units = crop?.units?.length ? crop.units : [record.unit];
  const dirty = Number(price) !== record.price || unit !== record.unit || date !== record.recordedAt.slice(0, 10) || location !== record.marketLocation || source !== record.source;

  const submit = async (e: React.FormEvent | null, confirmOutlier = false) => {
    e?.preventDefault();
    const n = Number(price);
    if (!(n > 0)) {
      setProblem('Enter a price greater than zero.');
      return;
    }
    setBusy(true);
    setProblem('');
    try {
      await priceApi.updateRecord(record.id, {
        price: n, unit, marketLocation: location, source, recordedAt: date, confirmOutlier,
      });
      success('Price updated', `${record.cropName} is now ₱${n.toFixed(2)} per ${unit}. The change is in the audit trail.`);
      onSaved();
      onClose();
    } catch (err: any) {
      const far = outlierOf(err);
      if (far) setOutlier(far);
      else setProblem(apiError(err, 'Could not save the change.'));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      title={`Edit ${record.cropName} price`}
      subtitle="The old and new values are saved in the audit trail, and the record is shown as edited."
      onClose={onClose}
      confirmClose={dirty && !busy}
      width={500}
      footer={(requestClose) => (
        <>
          <button type="button" className="btn btn-secondary" onClick={requestClose}>Cancel</button>
          <button type="submit" form="edit-price-form" className="btn btn-primary" disabled={busy || !dirty}>{busy ? 'Saving…' : 'Save changes'}</button>
        </>
      )}
    >
      <form id="edit-price-form" onSubmit={submit} noValidate>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(140px, 1fr))', gap: '12px' }}>
          <FormField label="Price (₱)" htmlFor="ep-price" required>
            <input id="ep-price" className="form-input" type="number" step="0.01" min="0.01" inputMode="decimal" value={price} onChange={(e) => { setPrice(e.target.value); setOutlier(null); }} autoFocus />
          </FormField>
          <FormField label="Unit" htmlFor="ep-unit" required>
            <select id="ep-unit" className="form-input" value={unit} onChange={(e) => { setUnit(e.target.value); setOutlier(null); }} disabled={units.length < 2}>
              {units.map((u) => <option key={u} value={u}>{u}</option>)}
            </select>
          </FormField>
        </div>
        <PriceHint cropId={record.cropId} unit={unit} region={record.region} price={Number(price)} />
        <FormField label="Date recorded" htmlFor="ep-date" required>
          <input id="ep-date" className="form-input" type="date" max={today()} value={date} onChange={(e) => setDate(e.target.value)} />
        </FormField>
        <FormField label="Market / trading post" htmlFor="ep-loc">
          <input id="ep-loc" className="form-input" value={location} maxLength={120} onChange={(e) => setLocation(e.target.value)} />
        </FormField>
        <FormField label="Data source" htmlFor="ep-src">
          <input id="ep-src" className="form-input" value={source} maxLength={120} onChange={(e) => setSource(e.target.value)} />
        </FormField>
        {outlier && <OutlierConfirm info={outlier} busy={busy} onConfirm={() => submit(null, true)} onChange={() => { setOutlier(null); document.getElementById('ep-price')?.focus(); }} />}
        {problem && <div role="alert" style={{ padding: '10px 12px', borderRadius: '10px', background: '#FEF2F2', color: '#991B1B', fontSize: '13px', fontWeight: 600 }}>{problem}</div>}
      </form>
    </Modal>
  );
};

/** Delete (hide) a price record. A reason is required and goes to the audit trail. */
const DeletePriceModal: React.FC<{ record: MarketPrice; byPlatform: boolean; onClose: () => void; onDeleted: () => void }> = ({ record, byPlatform, onClose, onDeleted }) => {
  const { success } = useToast();
  const [reason, setReason] = useState('');
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');
  const verb = byPlatform ? 'Hide' : 'Delete';

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (reason.trim().length < 2) {
      setProblem('Tell us why this record is being removed.');
      return;
    }
    setBusy(true);
    setProblem('');
    try {
      await priceApi.deleteRecord(record.id, reason.trim());
      success(byPlatform ? 'Record hidden' : 'Record deleted', 'It no longer shows in price lists. The audit trail keeps the reason.');
      onDeleted();
      onClose();
    } catch (err: any) {
      setProblem(apiError(err, 'Could not remove the record.'));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      title={`${verb} this price record?`}
      subtitle={`${record.cropName} · ₱${record.price.toFixed(2)} per ${record.unit} · ${record.marketLocation}`}
      onClose={onClose}
      confirmClose={reason.trim() !== '' && !busy}
      width={480}
      footer={(requestClose) => (
        <>
          <button type="button" className="btn btn-secondary" onClick={requestClose}>Keep it</button>
          <button type="submit" form="delete-price-form" className="btn" disabled={busy} style={{ background: '#DC2626', color: '#FFFFFF' }}>{busy ? 'Working…' : verb}</button>
        </>
      )}
    >
      <form id="delete-price-form" onSubmit={submit} noValidate>
        <FormField label="Reason" htmlFor="dp-reason" required hint="For example: recorded for the wrong crop, or a typing error.">
          <textarea id="dp-reason" className="form-input" rows={3} maxLength={300} value={reason} onChange={(e) => setReason(e.target.value)} autoFocus />
        </FormField>
        {problem && <div role="alert" style={{ padding: '10px 12px', borderRadius: '10px', background: '#FEF2F2', color: '#991B1B', fontSize: '13px', fontWeight: 600 }}>{problem}</div>}
      </form>
    </Modal>
  );
};

export const ManageMarketPricesPage: React.FC = () => {
  const { user } = useAuth();
  const { success, error: toastError } = useToast();
  const philippineRegions = usePlaceLists().regions;
  const isTeam = isLguRole(user?.role);
  const isPlatform = user?.role === 'super_admin';
  const canRecord = isTeam && hasPermission(user, PERM.pricesRecord);

  const defaultLocation = user?.municipality ? `${user.municipality} Agri-Trading Post` : '';

  // Catalog
  const [crops, setCrops] = useState<Crop[]>([]);
  const [cropsLoading, setCropsLoading] = useState(true);
  const cropById = useMemo(() => new Map(crops.map((c) => [c.id, c])), [crops]);

  // Form
  const [cropId, setCropId] = useState('');
  const [unit, setUnit] = useState('kg');
  const [price, setPrice] = useState('');
  const [marketLocation, setMarketLocation] = useState(defaultLocation);
  const [recordedAt, setRecordedAt] = useState(today());
  const [source, setSource] = useState('DA-AMAS / Municipal Agriculture Office');
  const [formError, setFormError] = useState('');
  const [outlier, setOutlier] = useState<OutlierInfo | null>(null);
  const [saving, setSaving] = useState(false);
  const [bulkOpen, setBulkOpen] = useState(false);

  // Directory
  const [directoryRegion, setDirectoryRegion] = useState(isTeam && user?.region ? user.region : ALL_REGIONS);
  const [tableSearch, setTableSearch] = useState('');
  const [categoryFilter, setCategoryFilter] = useState('all');
  const [records, setRecords] = useState<MarketPrice[]>([]);
  const [loadingRecords, setLoadingRecords] = useState(false);

  // Dialogs and requests
  const [requestFor, setRequestFor] = useState<string | null>(null);
  const [editing, setEditing] = useState<MarketPrice | null>(null);
  const [deleting, setDeleting] = useState<MarketPrice | null>(null);
  const [requests, setRequests] = useState<CropRequest[]>([]);

  const selectedCrop = cropById.get(cropId);

  const loadCrops = useCallback(async () => {
    try {
      setCrops(await cropApi.list());
    } catch (e) {
      toastError('Could not load the crop list', apiError(e, 'Please try again.'));
    } finally {
      setCropsLoading(false);
    }
  }, [toastError]);

  const loadRequests = useCallback(async () => {
    if (!isTeam) return;
    try {
      setRequests(await cropApi.listRequests());
    } catch {
      /* the list is a convenience; the page works without it */
    }
  }, [isTeam]);

  const loadRecords = useCallback(async () => {
    setLoadingRecords(true);
    try {
      setRecords(await priceApi.listHistory({ region: directoryRegion === ALL_REGIONS ? undefined : directoryRegion }));
    } catch {
      toastError('Could not load prices', 'Please try again.');
    } finally {
      setLoadingRecords(false);
    }
  }, [directoryRegion, toastError]);

  useEffect(() => { loadCrops(); loadRequests(); }, [loadCrops, loadRequests]);
  useEffect(() => { loadRecords(); }, [loadRecords]);

  const pickCrop = (c: Crop) => {
    setCropId(c.id);
    setUnit(c.defaultUnit);
    setFormError('');
    setOutlier(null);
  };

  const prefillFrom = (rec: MarketPrice) => {
    const c = rec.cropId ? cropById.get(rec.cropId) : undefined;
    if (!c) {
      toastError('Crop not available', 'This record is not linked to an active crop, so it cannot be copied.');
      return;
    }
    pickCrop(c);
    setUnit(rec.unit);
    setPrice(String(rec.price));
    setMarketLocation(rec.marketLocation);
    setSource(rec.source);
    setRecordedAt(today());
    window.scrollTo({ top: 0, behavior: 'smooth' });
  };

  const submit = async (e: React.FormEvent | null, confirmOutlier = false) => {
    e?.preventDefault();
    const n = Number(price);
    if (!selectedCrop) return setFormError('Choose a crop from the list. Not there? Request it.');
    if (!(n > 0)) return setFormError('Enter a price greater than zero.');
    if (!marketLocation.trim()) return setFormError('Enter the market or trading post.');
    setSaving(true);
    setFormError('');
    try {
      await priceApi.createRecord({ cropId, unit, price: n, marketLocation: marketLocation.trim(), recordedAt, source: source.trim(), confirmOutlier });
      success('Price recorded', `${selectedCrop.name}: ₱${n.toFixed(2)} per ${unit}.`);
      setPrice('');
      setOutlier(null);
      loadRecords();
    } catch (err: any) {
      const far = outlierOf(err);
      if (far) setOutlier(far);
      else setFormError(apiError(err, 'Could not save the price.'));
    } finally {
      setSaving(false);
    }
  };

  const shown = useMemo(() => {
    const q = tableSearch.toLowerCase().trim();
    return records.filter((r) => {
      const cat = r.cropId ? cropById.get(r.cropId)?.category : undefined;
      const inCat = categoryFilter === 'all' || cat === categoryFilter || (!cat && r.category === categoryLabel(categoryFilter));
      return inCat && (!q || [r.cropName, r.marketLocation, r.category, r.region].some((v) => v?.toLowerCase().includes(q)));
    // The server answers oldest first; the list is newest first, so what was just recorded is at the top.
    }).sort((a, b) => (b.recordedAt ?? '').localeCompare(a.recordedAt ?? '') || (b.createdAt ?? '').localeCompare(a.createdAt ?? ''));
  }, [records, tableSearch, categoryFilter, cropById]);

  // Only the newest rows are drawn at first: hundreds of cards made the page tens of thousands of pixels tall on a phone.
  const PAGE_ROWS = 30;
  const [visibleRows, setVisibleRows] = useState(PAGE_ROWS);
  useEffect(() => { setVisibleRows(PAGE_ROWS); }, [tableSearch, categoryFilter, directoryRegion]);

  const todayCount = records.filter((r) => r.recordedAt?.startsWith(today())).length;
  const pendingMine = requests.filter((r) => r.status === 'pending').length;
  const canChange = (r: MarketPrice): boolean => isTeam && canRecord && !!r.tenantId && r.tenantId === user?.tenantId;

  return (
    <div className="app-container" style={{ paddingBottom: '60px' }}>
      <style>{`
        .mp-grid { display: grid; grid-template-columns: minmax(300px, 420px) minmax(0, 1fr); gap: 24px; align-items: start; }
        .mp-card { min-width: 0; background: var(--color-surface, #FFFFFF); border: 1.5px solid var(--color-border, #E2E8F0); border-radius: 20px; padding: 22px 24px; box-shadow: 0 4px 18px rgba(0,0,0,0.04); }
        .mp-kpis { display: grid; grid-template-columns: repeat(auto-fit, minmax(200px, 1fr)); gap: 14px; margin-bottom: 24px; }
        .mp-kpi { display: flex; align-items: center; gap: 14px; padding: 16px 18px; border-radius: 16px; background: var(--color-surface, #FFFFFF); border: 1.5px solid var(--color-border, #E2E8F0); }
        .mp-kpi-icon { width: 44px; height: 44px; border-radius: 12px; display: flex; align-items: center; justify-content: center; font-size: 22px; flex-shrink: 0; }
        .mp-label { font-size: 11px; font-weight: 700; color: var(--color-text-secondary, #64748B); text-transform: uppercase; letter-spacing: 0.4px; }
        .mp-row { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: 12px 14px; border-radius: 14px; border: 1.5px solid var(--color-border, #E2E8F0); background: var(--color-surface, #FFFFFF); }
        .mp-glyph { width: 40px; height: 40px; border-radius: 10px; background: rgba(22,101,52,0.10); display: flex; align-items: center; justify-content: center; font-size: 20px; flex-shrink: 0; }
        .mp-chip { padding: 5px 12px; border-radius: 16px; border: 1.5px solid var(--color-border, #E2E8F0); background: transparent; color: inherit; font-weight: 700; font-size: 12px; cursor: pointer; white-space: nowrap; min-height: unset; }
        .mp-chip[aria-pressed='true'] { background: #166534; border-color: #166534; color: #FFFFFF; }
        .mp-mini { padding: 5px 10px; font-size: 12px; min-height: unset; }
        @media (max-width: 900px) { .mp-grid { grid-template-columns: 1fr; } .mp-row { flex-wrap: wrap; } }
      `}</style>

      <div style={{ marginBottom: '22px' }}>
        <h1 style={{ fontSize: '28px', fontWeight: 800, margin: 0, lineHeight: 1.25, color: 'var(--color-dark-green, #0E4A27)' }}>
          {isPlatform ? 'Market price records' : 'Record market prices'}
        </h1>
        <p style={{ fontSize: '14px', color: 'var(--color-text-secondary, #64748B)', marginTop: '6px', maxWidth: '760px', lineHeight: 1.5 }}>
          {isPlatform
            ? 'Municipalities record their own prices. You can hide a record that is clearly wrong; you cannot add or change one. Manage the list of crops in the crop catalog.'
            : 'Pick a crop from the catalog, enter today’s price at your market and publish it. You can correct or remove your municipality’s records at any time; every change is kept in the audit trail.'}
        </p>
      </div>

      <div className="mp-kpis">
        <div className="mp-kpi">
          <div className="mp-kpi-icon" style={{ background: '#DCFCE7', color: '#166534' }}><Icon name="crop" /></div>
          <div><div className="mp-label">Records shown</div><div style={{ fontSize: '22px', fontWeight: 800 }}>{records.length}</div></div>
        </div>
        <div className="mp-kpi">
          <div className="mp-kpi-icon" style={{ background: '#FEF3C7', color: '#B45309' }}><Icon name="bolt" /></div>
          <div><div className="mp-label">Recorded today</div><div style={{ fontSize: '22px', fontWeight: 800 }}>{todayCount}</div></div>
        </div>
        <div className="mp-kpi">
          <div className="mp-kpi-icon" style={{ background: '#E0F2FE', color: '#0369A1' }}><Icon name="location" /></div>
          <div style={{ minWidth: 0 }}>
            <div className="mp-label">Area</div>
            <div style={{ fontSize: '15px', fontWeight: 800, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
              {directoryRegion === ALL_REGIONS ? 'All regions' : directoryRegion.split(' - ')[0]}
            </div>
          </div>
        </div>
      </div>

      <div className="mp-grid">
        {/* ─── Left: recording form (team) or explanation (Platform Admin) ─── */}
        <div style={{ display: 'grid', gap: '20px', minWidth: 0 }}>
          {canRecord ? (
            <div className="mp-card">
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8, margin: '0 0 14px 0' }}>
                <h2 style={{ fontSize: '17px', fontWeight: 800, margin: 0 }}>Record a price</h2>
                <button type="button" className="btn btn-secondary mp-mini" onClick={() => setBulkOpen(true)}><Icon name="list" /> Record many</button>
              </div>
              <form onSubmit={submit} noValidate>
                <FormField label="Crop" htmlFor="mp-crop" required hint={cropsLoading ? 'Loading the crop list…' : undefined}>
                  <CropPicker id="mp-crop" crops={crops} value={cropId} onChange={pickCrop} onRequest={(typed) => setRequestFor(typed)} disabled={cropsLoading} />
                </FormField>
                {selectedCrop && (
                  <div style={{ margin: '-6px 0 14px 0', fontSize: '13px', display: 'flex', alignItems: 'center', gap: '8px' }}>
                    <span className="mp-glyph" style={{ width: 32, height: 32, fontSize: 16 }}><CropGlyph crop={selectedCrop} /></span>
                    <span><strong>{selectedCrop.name}</strong> · {categoryLabel(selectedCrop.category)}</span>
                  </div>
                )}
                <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(130px, 1fr))', gap: '12px' }}>
                  <FormField label="Price (₱)" htmlFor="mp-price" required>
                    <input id="mp-price" className="form-input" type="number" step="0.01" min="0.01" inputMode="decimal" value={price} onChange={(e) => { setPrice(e.target.value); setOutlier(null); }} />
                  </FormField>
                  <FormField label="Per unit" htmlFor="mp-unit" required>
                    <select id="mp-unit" className="form-input" value={unit} onChange={(e) => { setUnit(e.target.value); setOutlier(null); }} disabled={!selectedCrop}>
                      {(selectedCrop?.units ?? [unit]).map((u) => <option key={u} value={u}>{u}</option>)}
                    </select>
                  </FormField>
                </div>
                <PriceHint cropId={cropId || undefined} unit={unit} region={user?.region} price={Number(price)} />
                <FormField label="Date" htmlFor="mp-date" required>
                  <input id="mp-date" className="form-input" type="date" max={today()} value={recordedAt} onChange={(e) => setRecordedAt(e.target.value)} />
                </FormField>
                <FormField label="Market / trading post" htmlFor="mp-loc" required>
                  <input id="mp-loc" className="form-input" value={marketLocation} maxLength={120} onChange={(e) => setMarketLocation(e.target.value)} placeholder="e.g. Malaybalay Public Market" />
                </FormField>
                <FormField label="Data source" htmlFor="mp-src" hint="Recorded under your municipality’s area automatically.">
                  <input id="mp-src" className="form-input" value={source} maxLength={120} onChange={(e) => setSource(e.target.value)} />
                </FormField>
                {outlier && <OutlierConfirm info={outlier} busy={saving} onConfirm={() => submit(null, true)} onChange={() => { setOutlier(null); document.getElementById('mp-price')?.focus(); }} />}
                {formError && <div role="alert" style={{ marginBottom: '12px', padding: '10px 12px', borderRadius: '10px', background: '#FEF2F2', color: '#991B1B', fontSize: '13px', fontWeight: 600 }}>{formError}</div>}
                <button type="submit" className="btn btn-primary btn-full" data-guide="price-publish" disabled={saving}>{saving ? 'Publishing…' : 'Publish price'}</button>
              </form>
            </div>
          ) : isTeam ? (
            <div className="mp-card" role="note">You can view prices here, but your account does not have permission to record them. Ask your municipal admin.</div>
          ) : (
            <div className="mp-card" role="note">
              <h2 style={{ fontSize: '17px', fontWeight: 800, margin: '0 0 8px 0' }}>Platform view</h2>
              <p style={{ margin: 0, fontSize: '14px', lineHeight: 1.5, color: 'var(--color-text-secondary, #64748B)' }}>
                Use <strong>Hide</strong> on a record that is clearly wrong. The municipality is told in its audit trail and the reason is kept.
              </p>
            </div>
          )}

          {isTeam && (
            <div className="mp-card">
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '8px', marginBottom: '10px' }}>
                <h2 style={{ fontSize: '16px', fontWeight: 800, margin: 0 }}>Crop requests{pendingMine > 0 && <span style={{ marginLeft: 8, fontSize: 12, fontWeight: 700, color: '#92400E' }}>{pendingMine} waiting</span>}</h2>
                {canRecord && <button type="button" className="btn btn-secondary mp-mini" onClick={() => setRequestFor('')}>Request a crop</button>}
              </div>
              {requests.length === 0 ? (
                <p style={{ margin: 0, fontSize: '13px', color: 'var(--color-text-secondary, #64748B)' }}>Missing a crop? Request it and the platform administrator will add it.</p>
              ) : (
                <ul style={{ listStyle: 'none', margin: 0, padding: 0, display: 'grid', gap: '8px' }}>
                  {requests.slice(0, 8).map((r) => (
                    <li key={r.id} style={{ padding: '10px 12px', border: '1px solid var(--color-border, #E2E8F0)', borderRadius: '10px', fontSize: '13px' }}>
                      <div style={{ display: 'flex', justifyContent: 'space-between', gap: '8px', alignItems: 'center' }}>
                        <strong>{r.name}</strong>
                        <StatusChip status={REQUEST_CHIP[r.status].status} label={REQUEST_CHIP[r.status].label} />
                      </div>
                      <div style={{ color: 'var(--color-text-secondary, #64748B)', marginTop: 3 }}>
                        {formatDate(r.createdAt)}{r.decisionNote ? ` · ${r.decisionNote}` : ''}
                      </div>
                    </li>
                  ))}
                </ul>
              )}
            </div>
          )}
        </div>

        {/* ─── Right: directory ─── */}
        <div className="mp-card">
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: '12px', marginBottom: '14px' }}>
            <div>
              <h2 style={{ fontSize: '18px', fontWeight: 800, margin: 0 }}>Price records</h2>
              <div style={{ fontSize: '12px', color: 'var(--color-text-secondary, #64748B)', marginTop: 2 }}>
                {shown.length} record{shown.length === 1 ? '' : 's'} for <strong>{directoryRegion === ALL_REGIONS ? 'all regions' : directoryRegion}</strong>
              </div>
            </div>
            <div style={{ display: 'flex', gap: '8px', flexWrap: 'wrap', minWidth: 0, maxWidth: '100%' }}>
              <select className="form-input" aria-label="Filter by region" value={directoryRegion} onChange={(e) => setDirectoryRegion(e.target.value)} style={{ minHeight: 36, padding: '6px 10px', fontSize: 12, fontWeight: 700, maxWidth: '100%', width: 'auto' }}>
                {[ALL_REGIONS, ...philippineRegions].map((r) => <option key={r} value={r}>{r}</option>)}
              </select>
              <input className="form-input" aria-label="Search records" placeholder="Search crops or markets" value={tableSearch} onChange={(e) => setTableSearch(e.target.value)} style={{ minHeight: 36, padding: '6px 10px', fontSize: 12, width: 190 }} />
            </div>
          </div>

          <div style={{ display: 'flex', gap: '6px', overflowX: 'auto', paddingBottom: 4, marginBottom: 14 }}>
            {[{ value: 'all', label: 'All' }, ...CROP_CATEGORIES].map((c) => (
              <button key={c.value} type="button" className="mp-chip" aria-pressed={categoryFilter === c.value} onClick={() => setCategoryFilter(c.value)}>{c.label}</button>
            ))}
          </div>

          {loadingRecords ? (
            <div role="status" aria-label="Loading price records" style={{ borderRadius: 16, overflow: 'hidden' }}>
              <TableRowSkeleton columns={5} /><TableRowSkeleton columns={5} /><TableRowSkeleton columns={5} />
            </div>
          ) : shown.length === 0 ? (
            <div style={{ textAlign: 'center', padding: '36px 18px', borderRadius: 14, border: '1.5px dashed var(--color-border, #CBD5E1)' }}>
              <div style={{ fontSize: 30 }}><Icon name="list" /></div>
              <div style={{ fontWeight: 800, marginTop: 6 }}>No price records found</div>
              <p style={{ color: 'var(--color-text-secondary, #64748B)', fontSize: 13, margin: '4px 0 0 0' }}>
                {tableSearch ? `Nothing matches “${tableSearch}”.` : 'No prices have been recorded for this area yet.'}
              </p>
            </div>
          ) : (
            <div style={{ display: 'grid', gap: 10 }}>
              {shown.slice(0, visibleRows).map((rec) => {
                const crop = rec.cropId ? cropById.get(rec.cropId) : undefined;
                return (
                  <div key={rec.id} className="mp-row" data-testid="price-row">
                    <div style={{ display: 'flex', alignItems: 'center', gap: 12, minWidth: 0, flex: '1 1 220px' }}>
                      <div className="mp-glyph"><CropGlyph crop={crop} /></div>
                      <div style={{ minWidth: 0 }}>
                        <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                          <strong style={{ fontSize: 14 }}>{rec.cropName}</strong>
                          <span style={{ fontSize: 11, fontWeight: 600, padding: '1px 6px', borderRadius: 6, background: 'rgba(100,116,139,0.15)' }}>{rec.category}</span>
                                                  </div>
                        <div style={{ fontSize: 12, color: 'var(--color-text-secondary, #64748B)', marginTop: 2 }}>
                          <Icon name="location" /> {rec.marketLocation || 'No market'} · {rec.region ? rec.region.split(' - ')[0] : 'Region'} · {formatDay(rec.recordedAt)}
                        </div>
                        {rec.edited && <div style={{ marginTop: 3 }}><EditedNote record={rec} /></div>}
                      </div>
                    </div>
                    <div style={{ display: 'flex', alignItems: 'center', gap: 12, flexWrap: 'wrap', justifyContent: 'flex-end' }}>
                      <div style={{ textAlign: 'right' }}>
                        <div style={{ fontSize: 16, fontWeight: 800, color: '#166534' }}>₱{rec.price.toFixed(2)}</div>
                        <div style={{ fontSize: 11, fontWeight: 600, color: 'var(--color-text-secondary, #64748B)' }}>per {rec.unit}</div>
                      </div>
                      {canChange(rec) && (
                        <>
                          <button type="button" className="btn btn-secondary mp-mini" onClick={() => setEditing(rec)} aria-label={`Edit ${rec.cropName} price`}><Icon name="edit" /> Edit</button>
                          <button type="button" className="btn btn-secondary mp-mini" onClick={() => setDeleting(rec)} aria-label={`Delete ${rec.cropName} price`} style={{ color: '#B91C1C' }}><Icon name="trash" /> Delete</button>
                        </>
                      )}
                      {canRecord && !canChange(rec) && crop && (
                        <button type="button" className="btn btn-secondary mp-mini" onClick={() => prefillFrom(rec)} title="Copy this crop into the form">Use as template</button>
                      )}
                      {isPlatform && (
                        <button type="button" className="btn btn-secondary mp-mini" onClick={() => setDeleting(rec)} aria-label={`Hide ${rec.cropName} price`}><Icon name="hide" /> Hide</button>
                      )}
                    </div>
                  </div>
                );
              })}
              {shown.length > visibleRows && (
                <button type="button" className="btn btn-secondary" onClick={() => setVisibleRows((n) => n + PAGE_ROWS)}>
                  Show {Math.min(PAGE_ROWS, shown.length - visibleRows)} more ({shown.length - visibleRows} not shown)
                </button>
              )}
            </div>
          )}
        </div>
      </div>

      {bulkOpen && (
        <BulkPriceEntry
          crops={crops}
          region={user?.region}
          tenantId={user?.tenantId}
          userId={user?.id}
          defaultMarket={defaultLocation}
          defaultSource={source}
          records={records}
          onClose={() => setBulkOpen(false)}
          onSaved={loadRecords}
        />
      )}
      {requestFor !== null && <RequestCropModal initialName={requestFor} onClose={() => setRequestFor(null)} onSent={loadRequests} />}
      {editing && <EditPriceModal record={editing} crop={editing.cropId ? cropById.get(editing.cropId) : undefined} onClose={() => setEditing(null)} onSaved={loadRecords} />}
      {deleting && <DeletePriceModal record={deleting} byPlatform={isPlatform} onClose={() => setDeleting(null)} onDeleted={loadRecords} />}
    </div>
  );
};

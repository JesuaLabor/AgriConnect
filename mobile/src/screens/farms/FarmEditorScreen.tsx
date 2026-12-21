import React, { lazy, Suspense, useCallback, useEffect, useRef, useState } from 'react';
import { useNavigate, useParams } from 'react-router-dom';
import { useOffline } from '../../contexts/OfflineContext';
import { api } from '../../api';
import { farmsApi } from '../../api/farms';
import { reasonOf } from '../../api/programs';
import { ConfirmSheet } from '../../components/ConfirmSheet';
import { Spinner } from '../../components/Spinner';
import { Icon } from '../../components/Icon';
import { FIELD_MAP, placeSearchUrl } from '../../components/farms/mapConfig';
import { PlaceSearch } from '../../components/farms/PlaceSearch';
import type { FieldMapHandle } from '../../components/farms/FieldMap';
import { checkOutline, roughAreaHa, type Corner } from '../../utils/fieldGeometry';
import { MAX_FARM_EVIDENCE, type Farm, type FarmEvidence } from '../../types/farm';
import { MAX_FARM_NAME, parseCrops, textProblem } from '../../utils/farmUtils';
import { FarmerOnly } from '../FarmerOnly';
import { F } from './strings';
import { sentSentence } from './util';
import '../pf.css';

// Leaflet is a separate chunk: it loads only when a farm is drawn.
const FieldMapLazy = lazy(() => import('../../components/farms/FieldMap').then((m) => ({ default: m.FieldMap })));

const Inner: React.FC = () => {
  const { id } = useParams();
  const navigate = useNavigate();
  const { isOnline } = useOffline();
  const mapRef = useRef<FieldMapHandle>(null);
  const [farm, setFarm] = useState<Farm | null | undefined>(id ? undefined : null); // undefined loading, null new
  const [missing, setMissing] = useState(false);
  const [loadFailed, setLoadFailed] = useState(false);
  const [names, setNames] = useState(true);
  const [corners, setCorners] = useState<Corner[]>([]);
  const [name, setName] = useState('');
  const [cropsText, setCropsText] = useState('');
  const [files, setFiles] = useState<FarmEvidence[]>([]);
  const [touched, setTouched] = useState(false);
  const [uploading, setUploading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [failure, setFailure] = useState('');
  const [budgetUsed, setBudgetUsed] = useState(false);
  const createdId = useRef(''); // the farm a lost answer may have created, so a second Save changes it instead of making another
  const unsure = useRef(false);
  const alive = useRef(true);
  useEffect(() => { alive.current = true; return () => { alive.current = false; }; }, []);
  const [confirm, setConfirm] = useState<'leave' | 'clear' | null>(null);

  useEffect(() => {
    if (!id) return undefined;
    let live = true;
    farmsApi.list().then((all) => {
      if (!live) return;
      const f = all.find((x) => x.id === id);
      if (!f) { setMissing(true); setFarm(null); return; }
      setFarm(f); setName(f.name); setCropsText((f.crops ?? []).join(', ')); setFiles(f.evidence ?? []);
      setCorners(f.ring.map((c) => [c[0], c[1]] as Corner));
    }).catch(() => { if (live) setLoadFailed(true); });
    return () => { live = false; };
  }, [id]);

  // Move the map to an existing outline once the map has loaded.
  const fitted = useRef(false);
  useEffect(() => {
    if (!farm || farm.ring.length < 3 || fitted.current) return undefined;
    const lons = farm.ring.map((c) => c[0]); const lats = farm.ring.map((c) => c[1]);
    let tries = 0;
    const t = setInterval(() => {
      if (mapRef.current) { fitted.current = true; mapRef.current.goTo(0, 0, [Math.min(...lons), Math.min(...lats), Math.max(...lons), Math.max(...lats)], 18); clearInterval(t); }
      else if (++tries > 40) clearInterval(t);
    }, 150);
    return () => clearInterval(t);
  }, [farm]);

  const check = corners.length >= 3 ? checkOutline(corners) : null;
  const problem = check && !check.ok ? sentSentence(check.error) : '';
  const area = check?.areaHa ?? roughAreaHa(corners);
  const text = textProblem(name, cropsText);
  const ready = check?.ok === true && text === '';
  const dirty = touched && !saving;
  const addCorner = useCallback((c: Corner) => { setTouched(true); setCorners((cur) => [...cur, c]); }, []);
  const moveCorner = useCallback((i: number, c: Corner) => { setTouched(true); setCorners((cur) => cur.map((x, k) => (k === i ? c : x))); }, []);

  useEffect(() => {
    if (!dirty) return undefined;
    const warn = (e: BeforeUnloadEvent) => { e.preventDefault(); };
    window.addEventListener('beforeunload', warn);
    return () => window.removeEventListener('beforeunload', warn);
  }, [dirty]);

  const back = () => (dirty ? setConfirm('leave') : navigate('/farms'));
  const header = (
    <div className="top-bar">
      <button className="back-btn" onClick={back}><span aria-hidden="true">←</span> My Farms</button>
      <div className="top-bar-title">{id ? 'Change farm' : F.mark}</div>
      <span style={{ width: 70 }} />
    </div>
  );

  if (loadFailed) return <div>{header}<div className="scroll-content"><div className="pf-note pf-note--bad" role="alert">{F.loadFailed}</div></div></div>;
  if (farm === undefined) return <div>{header}<Spinner /></div>;
  if (missing) return <div>{header}<div className="scroll-content"><div className="empty-card" role="status"><div className="empty-title">{F.notAvailable}</div></div></div></div>;
  if (farm && (farm.status === 'submitted')) return <div>{header}<div className="scroll-content"><div className="pf-note" role="status">{F.checking}</div></div></div>;

  const attach = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const picked = Array.from(e.target.files ?? []);
    e.target.value = '';
    if (picked.length === 0 || uploading) return;
    if (files.length + picked.length > MAX_FARM_EVIDENCE) { setFailure(`A farm holds at most ${MAX_FARM_EVIDENCE} files.`); return; }
    setUploading(true); setFailure('');
    const added: FarmEvidence[] = [];
    try {
      for (const f of picked) {
        const { url } = await api.uploadPrivateImage(f, 'farm_evidence');
        added.push({ url, name: f.name, kind: /\.pdf$/i.test(f.name) ? 'document' : 'photo', addedAt: new Date().toISOString() });
      }
    } catch (err) { const m = (await reasonOf(err)) || F.uploadFailed; if (alive.current) setFailure(m); }
    if (!alive.current) return;
    if (added.length) setTouched(true);
    setFiles((cur) => [...cur, ...added]);
    setUploading(false);
  };

  const save = async () => {
    if (!ready || saving || !isOnline) return;
    setSaving(true); setFailure('');
    const payload = { name: name.trim(), ring: corners, crops: parseCrops(cropsText), evidence: files.map((f) => ({ url: f.url, name: f.name })) };
    let creating = false;
    try {
      if (unsure.current && !farm && !createdId.current) { // the last create got no answer: look before sending another
        const same = (await farmsApi.list().catch(() => [])).filter((f) => f.name === payload.name && f.ring.length === corners.length).sort((a, b) => b.createdAt.localeCompare(a.createdAt))[0];
        if (same) { createdId.current = same.id; unsure.current = false; }
      }
      const target = farm?.id || createdId.current;
      creating = !target;
      const saved = target ? await farmsApi.update(target, payload) : await farmsApi.create(payload);
      if (!alive.current) return;
      navigate('/farms', { replace: true, state: { saved: saved.name } });
    } catch (err) {
      if (creating && !(err as { response?: unknown }).response) unsure.current = true; // no answer from a create
      const m = (await reasonOf(err)) || F.saveFailed;
      if (alive.current) { setFailure(m); setSaving(false); }
    }
  };

  return (
    <div>
      {header}
      <div className="scroll-content" role="form" aria-label={farm ? 'Change a farm' : 'Mark a farm'}>
        {farm?.status === 'verified' && <div className="pf-note pf-note--warn" role="note">{F.verifiedWarn}</div>}
        {!FIELD_MAP.ready && <div className="pf-note pf-note--bad" role="alert">{F.mapDown}</div>}
        {budgetUsed && <div className="pf-note" role="status">{F.budget}</div>}
        {FIELD_MAP.ready && <PlaceSearch disabled={saving} onPick={(p) => mapRef.current?.goTo(p.lng, p.lat, p.bbox)} />}
        {FIELD_MAP.ready && (
          <Suspense fallback={<div className="pf-map" role="status" aria-busy="true"><span className="sr-only">Loading the map</span></div>}>
            <FieldMapLazy ref={mapRef} names={names} corners={corners} invalid={problem !== ''} disabled={saving} onAdd={addCorner} onMove={moveCorner} onBudget={() => setBudgetUsed(true)} />
          </Suspense>
        )}

        {placeSearchUrl('x') !== null && <button type="button" className="btn btn-secondary" style={{ width: 'auto', minHeight: 44, marginTop: 8 }} aria-pressed={names} onClick={() => setNames((v) => !v)}><Icon name="map" /> Place names: {names ? 'on' : 'off'}</button>}
        {problem && <div className="pf-note pf-note--bad" role="alert">{problem}</div>}
        {text && (name !== '' || cropsText !== '') && <div className="pf-note pf-note--bad" role="alert">{text}</div>}

        <div className="pf-field">
          <label className="label" htmlFor="farm-name">{F.nameLabel}</label>
          <input id="farm-name" className="input" value={name} maxLength={MAX_FARM_NAME} autoComplete="off" onChange={(e) => { setName(e.target.value); setTouched(true); }} />
        </div>
        <div className="pf-field">
          <label className="label" htmlFor="farm-crops">{F.cropsLabel}</label>
          <input id="farm-crops" className="input" value={cropsText} autoComplete="off" onChange={(e) => { setCropsText(e.target.value); setTouched(true); }} />
        </div>


        <div className="pf-field" style={{ marginTop: 12 }}>
          <div className="mp-section">Photos and documents (optional)</div>
          <p className="pf-meta">Add up to {MAX_FARM_EVIDENCE} photos or PDFs, such as a title, a tax declaration or a photo of the land. Only you and your municipality's farm verifiers can open them.</p>
          {files.length > 0 && (
            <ul className="pf-files">
              {files.map((f) => (
                <li key={f.url}><span>{f.name}</span>
                  <button type="button" className="btn btn-secondary" style={{ width: 'auto', minHeight: 44, marginTop: 0 }} disabled={saving || uploading} aria-label={`Remove ${f.name}`} onClick={() => { setFiles((cur) => cur.filter((x) => x.url !== f.url)); setTouched(true); }}>Remove</button>
                </li>
              ))}
            </ul>
          )}
          <label className="label" htmlFor="farm-files">{uploading ? 'Uploading...' : 'Add a photo or PDF'}</label>
          <input id="farm-files" type="file" multiple accept=".jpg,.jpeg,.png,.webp,.pdf,image/jpeg,image/png,image/webp,application/pdf" disabled={uploading || saving || files.length >= MAX_FARM_EVIDENCE || !isOnline} onChange={(e) => void attach(e)} />
        </div>

        {failure && <div className="pf-note pf-note--bad" role="alert">{failure}</div>}
        {!isOnline && <div className="pf-note" role="status"><Icon name="warning" /> {F.offlineWrite}</div>}

        <div className="pf-bar">
          <span className={`pf-area${problem ? ' pf-area--bad' : ''}`} role="status">
            {corners.length === 0 ? 'No corners yet' : `${corners.length} ${corners.length === 1 ? 'corner' : 'corners'}${corners.length >= 3 ? `, about ${area.toFixed(2)} ha` : ''}`}
          </span>
          <button type="button" className="btn btn-secondary" disabled={saving || !FIELD_MAP.ready} onClick={() => mapRef.current && addCorner(mapRef.current.centre())}><Icon name="pin" /> Add a corner here</button>
          <button type="button" className="btn btn-secondary" disabled={corners.length === 0 || saving} onClick={() => { setCorners((c) => c.slice(0, -1)); setTouched(true); }}><Icon name="undo" /> Undo</button>
          <button type="button" className="btn btn-secondary" disabled={corners.length === 0 || saving} onClick={() => setConfirm('clear')}><Icon name="trash" /> Clear</button>
          <button type="button" className="btn btn-primary pf-save" onClick={() => void save()} disabled={!ready || saving || !isOnline}>{saving ? 'Saving...' : farm ? 'Save changes' : 'Save as a draft'}</button>
        </div>
      </div>
      {confirm === 'leave' && <ConfirmSheet title={F.leaveTitle} text={F.leaveText} confirmLabel={F.leaveYes} onConfirm={() => navigate('/farms')} onClose={() => setConfirm(null)} />}
      {confirm === 'clear' && <ConfirmSheet title={F.clearTitle} text={F.clearText} confirmLabel={F.clearYes} onConfirm={() => { setCorners([]); setTouched(true); setConfirm(null); }} onClose={() => setConfirm(null)} />}
    </div>
  );
};

export const FarmEditorScreen: React.FC = () => <FarmerOnly title={F.title}><Inner /></FarmerOnly>;

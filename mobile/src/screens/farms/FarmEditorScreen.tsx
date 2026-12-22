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
import { WalkPanel } from '../../components/farms/WalkPanel';
import { draftKey, dropDraft, getDraft, putDraft } from '../../utils/farmDraft';
import type { FarmDraft } from '../../db/db';
import { FarmerOnly } from '../FarmerOnly';
import { F } from './strings';
import { sentSentence } from './util';
import '../pf.css';

// Leaflet is a separate chunk: it loads only when a farm is drawn.
const FieldMapLazy = lazy(() => import('../../components/farms/FieldMap').then((m) => ({ default: m.FieldMap })));

const ON = { borderColor: 'var(--green-700)', borderWidth: 3, fontWeight: 700 } as const; // the chosen mode (also said by aria-pressed)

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
  const [mode, setMode] = useState<'tap' | 'walk'>('tap');
  const [walking, setWalking] = useState(false);
  const [track, setTrack] = useState<{ path: Corner[]; here: Corner | null }>({ path: [], here: null });
  const [walked, setWalked] = useState(''); // said after a walk ends
  const [conflict, setConflict] = useState<FarmDraft | null>(null); // a phone copy older than the saved farm: the farmer chooses
  const [hasDraft, setHasDraft] = useState(false); // this farm's outline is waiting on this phone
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

  const useDraft = (d: FarmDraft) => { setName(d.name); setCropsText(d.cropsText); setCorners(d.ring.map((c) => [c[0], c[1]] as Corner)); setHasDraft(true); setConflict(null); fitTo(d.ring); };
  // A farm saved on this phone while offline comes back (after the farm itself has loaded, so the saved copy wins).
  useEffect(() => {
    if (farm === undefined) return undefined;
    let live = true;
    void getDraft(draftKey(id)).then((d) => {
      if (!live || !d) return;
      if (farm && d.version !== undefined && farm.version > d.version) { setConflict(d); return; }
      useDraft(d);
    });
    return () => { live = false; };
  }, [id, farm === undefined]); // eslint-disable-line react-hooks/exhaustive-deps

  // Move the map to an outline once the map has loaded (it loads late, so ask a few times).
  const timer = useRef<ReturnType<typeof setInterval>>();
  useEffect(() => () => clearInterval(timer.current), []);
  const fitTo = (ring: Corner[]) => {
    if (ring.length < 3) return;
    clearInterval(timer.current);
    const lons = ring.map((c) => c[0]); const lats = ring.map((c) => c[1]);
    let tries = 0;
    const t = timer.current = setInterval(() => {
      if (mapRef.current) { mapRef.current.goTo(0, 0, [Math.min(...lons), Math.min(...lats), Math.max(...lons), Math.max(...lats)], 18); clearInterval(t); }
      else if (++tries > 40) clearInterval(t);
    }, 150);
  };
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
  const dirty = (touched || walking) && !saving;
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

  // The outline, name and crops wait on this phone (one copy per farm) until the farmer is online and presses Send now.
  const keepOnPhone = async () => {
    const ok = await putDraft({ key: draftKey(id), name, cropsText, ring: corners, version: farm?.version });
    if (!alive.current) return;
    if (ok) { setHasDraft(true); setTouched(false); setFailure(''); } else setFailure(F.saveFailed);
  };

  const save = async () => {
    if (!ready || saving) return;
    if (!isOnline) { await keepOnPhone(); return; }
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
      await dropDraft(draftKey(id));
      navigate('/farms', { replace: true, state: { saved: saved.name } });
    } catch (err) {
      if (!(err as { response?: unknown }).response) { // no answer: keep the work on the phone instead of losing it
        if (creating) unsure.current = true;
        if (alive.current) setSaving(false);
        await keepOnPhone();
        return;
      }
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
        {conflict && (
          <div className="pf-note pf-note--warn" role="status">{F.draftChoice}
            <div className="pf-actions"><button type="button" className="btn btn-primary" onClick={() => useDraft(conflict)}>{F.draftKeepPhone}</button>
              <button type="button" className="btn btn-secondary" onClick={() => { void dropDraft(draftKey(id)); setConflict(null); }}>{F.draftUseSaved}</button></div>
          </div>
        )}
        {hasDraft && (
          <div className="pf-note" role="status"><Icon name="download" /> <strong>{F.draftBanner}</strong><br />{F.draftNote}
            {isOnline && <button type="button" className="btn btn-primary" style={{ marginTop: 8 }} disabled={saving || !ready} onClick={() => void save()}><Icon name="send" /> {saving ? 'Saving...' : F.draftSend}</button>}
          </div>
        )}
        {walked && <div className="pf-note" role="status">{walked}</div>}
        <div role="group" aria-label="How to mark the corners" style={{ display: 'flex', gap: 8, marginTop: 8 }}>
          <button type="button" className="btn btn-secondary" style={{ flex: 1, minHeight: 44, marginTop: 0, ...(mode === 'tap' ? ON : {}) }} aria-pressed={mode === 'tap'} disabled={saving || walking} onClick={() => setMode('tap')}><Icon name="pin" /> {F.modeTap}</button>
          <button type="button" className="btn btn-secondary" style={{ flex: 1, minHeight: 44, marginTop: 0, ...(mode === 'walk' ? ON : {}) }} aria-pressed={mode === 'walk'} disabled={saving} onClick={() => { setWalked(''); setMode('walk'); }}><Icon name="location" /> {F.modeWalk}</button>
        </div>
        {mode === 'walk' && <WalkPanel replacing={corners.length > 0} onTap={() => { setWalking(false); setMode('tap'); }} onActive={setWalking} onTrack={(path, here) => setTrack({ path, here })}
          onFinish={(c) => { setCorners(c); setTouched(true); setWalking(false); setMode('tap'); setWalked(F.walkDone); fitTo(c); }} />}
        {mode === 'tap' && FIELD_MAP.ready && <PlaceSearch disabled={saving} onPick={(p) => mapRef.current?.goTo(p.lng, p.lat, p.bbox)} />}
        {FIELD_MAP.ready && (
          <Suspense fallback={<div className="pf-map" role="status" aria-busy="true"><span className="sr-only">Loading the map</span></div>}>
            <FieldMapLazy ref={mapRef} names={names} corners={mode === 'walk' ? [] : corners} track={track.path} here={track.here} invalid={problem !== ''} disabled={saving || mode === 'walk'} onAdd={addCorner} onMove={moveCorner} onBudget={() => setBudgetUsed(true)} />
          </Suspense>
        )}

        {mode === 'tap' && placeSearchUrl('x') !== null && <button type="button" className="btn btn-secondary" style={{ width: 'auto', minHeight: 44, marginTop: 8 }} aria-pressed={names} onClick={() => setNames((v) => !v)}><Icon name="map" /> Place names: {names ? 'on' : 'off'}</button>}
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
        {!isOnline && !hasDraft && <div className="pf-note" role="status"><Icon name="warning" /> {F.draftOffline}</div>}

        {mode === 'tap' && <div className="pf-bar">
          <span className={`pf-area${problem ? ' pf-area--bad' : ''}`} role="status">
            {corners.length === 0 ? 'No corners yet' : `${corners.length} ${corners.length === 1 ? 'corner' : 'corners'}${corners.length >= 3 ? `, about ${area.toFixed(1)} ha` : ''}`}
          </span>
          <button type="button" className="btn btn-secondary" disabled={saving || !FIELD_MAP.ready} onClick={() => mapRef.current && addCorner(mapRef.current.centre())}><Icon name="pin" /> Add a corner here</button>
          <button type="button" className="btn btn-secondary" disabled={corners.length === 0 || saving} onClick={() => { setCorners((c) => c.slice(0, -1)); setTouched(true); }}><Icon name="undo" /> Undo</button>
          <button type="button" className="btn btn-secondary" disabled={corners.length === 0 || saving} onClick={() => setConfirm('clear')}><Icon name="trash" /> Clear</button>
          <button type="button" className="btn btn-primary pf-save" onClick={() => void save()} disabled={!ready || saving}>{saving ? 'Saving...' : !isOnline ? F.draftSaveOffline : farm ? 'Save changes' : 'Save as a draft'}</button>
        </div>}
      </div>
      {confirm === 'leave' && <ConfirmSheet title={F.leaveTitle} text={F.leaveText} confirmLabel={F.leaveYes} onConfirm={() => navigate('/farms')} onClose={() => setConfirm(null)} />}
      {confirm === 'clear' && <ConfirmSheet title={F.clearTitle} text={F.clearText} confirmLabel={F.clearYes} onConfirm={() => { setCorners([]); setTouched(true); setConfirm(null); }} onClose={() => setConfirm(null)} />}
    </div>
  );
};

export const FarmEditorScreen: React.FC = () => <FarmerOnly title={F.title}><Inner /></FarmerOnly>;

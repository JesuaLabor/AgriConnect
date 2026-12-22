import React, { useCallback, useRef, useState } from 'react';
import axios from 'axios';
import { Icon } from '../Icon';
import { FIELD_MAP, placeSearchUrl } from '../field/mapConfig';
import { PlaceSearch } from '../field/PlaceSearch';
import type { FieldMapHandle } from '../field/FieldMap';
import { checkOutline, roughAreaHa, type Corner } from '../../utils/fieldGeometry';
import { assistApi, farmsApi } from '../../api/farms';
import { api } from '../../api';
import { MAX_FARM_EVIDENCE, type Farm, type FarmEvidence } from '../../types/farm';
import { MAX_FARM_CROPS, MAX_FARM_NAME, parseCrops, textProblem } from './farmUtils';
import { FieldMapLazy, useFitOnce } from './farmMap';

const sentence = (s: string): string => (s ? s.charAt(0).toUpperCase() + s.slice(1) + (/[.!?]$/.test(s) ? '' : '.') : s);

interface Props {
  /** The farm being changed, or null to mark a new one. */
  farm: Farm | null;
  onCancel: () => void;
  onSaved: (farm: Farm) => void;
  /** A verifier marking the farm with this farmer: saved as the farmer's draft through the assist API, no files, the farmer sends it. */
  assist?: { farmerId: string; farmerName: string };
}

export const FarmEditor: React.FC<Props> = ({ farm, onCancel, onSaved, assist }) => {
  const mapRef = useRef<FieldMapHandle>(null);
  const [names, setNames] = useState(true);
  const [corners, setCorners] = useState<Corner[]>(farm ? farm.ring.map((c) => [c[0], c[1]] as Corner) : []);
  const [name, setName] = useState(farm?.name ?? '');
  const [cropsText, setCropsText] = useState((farm?.crops ?? []).join(', '));
  const [files, setFiles] = useState<FarmEvidence[]>(farm?.evidence ?? []);
  const [uploading, setUploading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [failure, setFailure] = useState('');
  const [budgetUsed, setBudgetUsed] = useState(false);
  useFitOnce(mapRef, corners.length ? corners : [], farm?.id ?? 'new');

  const check = corners.length >= 3 ? checkOutline(corners) : null;
  const problem = check && !check.ok ? sentence(check.error) : '';
  const area = check?.areaHa ?? roughAreaHa(corners);
  const text = textProblem(name, cropsText);
  const ready = check?.ok === true && text === '';
  const addCorner = useCallback((c: Corner) => setCorners((cur) => [...cur, c]), []);
  const moveCorner = useCallback((i: number, c: Corner) => setCorners((cur) => cur.map((x, k) => (k === i ? c : x))), []);

  const attach = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const picked = Array.from(e.target.files ?? []);
    e.target.value = '';
    if (picked.length === 0 || uploading) return;
    if (files.length + picked.length > MAX_FARM_EVIDENCE) {
      setFailure(`A farm holds at most ${MAX_FARM_EVIDENCE} files.`);
      return;
    }
    setUploading(true);
    setFailure('');
    const added: FarmEvidence[] = [];
    try {
      for (const f of picked) {
        const { url } = await api.uploadFarmEvidence(f);
        added.push({ url, name: f.name, kind: /\.pdf$/i.test(f.name) ? 'document' : 'photo', addedAt: new Date().toISOString() });
      }
    } catch (err) {
      const reason = axios.isAxiosError(err) && typeof err.response?.data?.error === 'string' ? err.response.data.error : '';
      setFailure(reason || 'We could not upload that file. Use a photo (JPG, PNG, WebP) or a PDF of up to 10 MB.');
    }
    setFiles((cur) => [...cur, ...added]);
    setUploading(false);
  };

  const save = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!ready || saving) return;
    setSaving(true);
    setFailure('');
    const base = { name: name.trim(), ring: corners, crops: parseCrops(cropsText) };
    const payload = { ...base, evidence: files.map((f) => ({ url: f.url, name: f.name })) };
    try {
      if (assist) onSaved(farm ? await assistApi.update(farm.id, base, farm.version) : await assistApi.create({ ...base, farmerId: assist.farmerId }));
      else onSaved(farm ? await farmsApi.update(farm.id, payload) : await farmsApi.create(payload));
    } catch (err) {
      const reason = axios.isAxiosError(err) && typeof err.response?.data?.error === 'string' ? err.response.data.error : '';
      const code = axios.isAxiosError(err) ? err.response?.status : undefined;
      setFailure(assist && code === 404 ? 'The farmer has already changed or sent this farm.' : assist && code === 409 ? 'The farmer has changed this farm since you opened it. Reload to see it.' : reason || 'We could not save the farm. Check your connection and try again. Nothing was saved.');
      setSaving(false);
    }
  };

  return (
    <form className="farms-editor" onSubmit={save} noValidate aria-label={farm ? 'Change a farm' : 'Mark a farm'}>
      <h2 className="farms-h" tabIndex={-1}>{assist ? 'Mark a farm with help' : farm ? 'Change this farm' : 'Mark a farm'}</h2>
      {assist ? (
        <p className="fr-intro">You are marking a farm with {assist.farmerName}. Mark the corners of the farm on the map in order, going around it. {assist.farmerName} will see it in My Farms, must check it and send it themselves. You cannot send it for them.</p>
      ) : (
        <p className="fr-intro">Mark the corners of your farm on the map in order, going around it. You can drag a corner to move it. Use the place search to find your barangay first.</p>
      )}
      {farm?.status === 'verified' && <div className="cal-alert fr-problem" role="note"><span>Changing the outline takes this farm back to a draft, and your municipality checks it again. Changing only the name or crops keeps it verified.</span></div>}

      <div className="farms-fields">
        <div>
          <label htmlFor="farm-name" className="farms-label">Farm name</label>
          <input id="farm-name" className="form-input" value={name} maxLength={MAX_FARM_NAME} onChange={(e) => setName(e.target.value)} autoComplete="off" placeholder="e.g. Upper rice field" />
        </div>
        <div>
          <label htmlFor="farm-crops" className="farms-label">Crops (up to {MAX_FARM_CROPS}, separated by commas)</label>
          <input id="farm-crops" className="form-input" value={cropsText} onChange={(e) => setCropsText(e.target.value)} autoComplete="off" placeholder="e.g. Rice, corn" />
        </div>
      </div>

      {!FIELD_MAP.ready && <div className="cal-alert cal-alert--error fr-problem" role="alert"><span>The map is not available right now. Please try again later.</span></div>}
      {budgetUsed && <div className="cal-alert fr-problem" role="status"><span>The map pictures have stopped loading for this visit to keep the service free for everyone. Reload the page to continue.</span></div>}
      {!assist && <div className="farms-evidence">
        <h3 className="farms-label">Photos and documents (optional)</h3>
        <p className="farms-meta">Add up to {MAX_FARM_EVIDENCE} photos or PDFs, such as a title, a tax declaration or a photo of the land. Only you and your municipality's farm verifiers can open them.</p>
        {files.length > 0 && (
          <ul className="farms-files">
            {files.map((f) => (
              <li key={f.url}>
                <span className="farms-file-name">{f.name}</span>
                <button type="button" className="btn btn-secondary" disabled={saving || uploading} aria-label={`Remove ${f.name}`} onClick={() => setFiles((cur) => cur.filter((x) => x.url !== f.url))}>Remove</button>
              </li>
            ))}
          </ul>
        )}
        <label htmlFor="farm-files" className="farms-label">{uploading ? 'Uploading...' : 'Add a photo or PDF'}</label>
        <input id="farm-files" className="form-input" type="file" multiple accept=".jpg,.jpeg,.png,.webp,.pdf,image/jpeg,image/png,image/webp,application/pdf" disabled={uploading || saving || files.length >= MAX_FARM_EVIDENCE} onChange={(e) => void attach(e)} />
      </div>}

      {FIELD_MAP.ready && <PlaceSearch disabled={saving} onPick={(p) => mapRef.current?.goTo(p.lng, p.lat, p.bbox)} />}
      {FIELD_MAP.ready && (
        <React.Suspense fallback={<div className="fr-map" role="status" aria-busy="true"><span className="cal-sr">Loading the map</span></div>}>
          <FieldMapLazy ref={mapRef} names={names} corners={corners} invalid={problem !== ''} disabled={saving} onAdd={addCorner} onMove={moveCorner} onBudget={() => setBudgetUsed(true)} />
        </React.Suspense>
      )}

      <div className="fr-bar">
        <span className={`fr-area${problem ? ' fr-area--bad' : ''}`} role="status">
          {corners.length === 0 ? 'No corners yet' : `${corners.length} ${corners.length === 1 ? 'corner' : 'corners'}${corners.length >= 3 ? `, about ${area.toFixed(2)} ha` : ''}`}
        </span>
        {placeSearchUrl('x') !== null && <button type="button" className="btn btn-secondary" aria-pressed={names} onClick={() => setNames((v) => !v)}><Icon name="map" /> Place names: {names ? 'on' : 'off'}</button>}
        <button type="button" className="btn btn-secondary" disabled={saving} onClick={() => mapRef.current && addCorner(mapRef.current.centre())}><Icon name="pin" /> Add a corner at the map centre</button>
        <button type="button" className="btn btn-secondary" disabled={corners.length === 0 || saving} onClick={() => setCorners((c) => c.slice(0, -1))}><Icon name="undo" /> Undo last corner</button>
        <button type="button" className="btn btn-secondary" disabled={corners.length === 0 || saving} onClick={() => setCorners([])}><Icon name="trash" /> Clear</button>
      </div>

      {problem && <div className="cal-alert fr-problem" role="alert"><span>{problem}</span></div>}
      {text && (name !== '' || cropsText !== '') && <div className="cal-alert fr-problem" role="alert"><span>{text}</span></div>}
      {failure && <div className="cal-alert cal-alert--error fr-problem" role="alert"><span>{failure}</span></div>}

      <div className="farms-actions">
        <button type="button" className="btn btn-secondary" onClick={onCancel} disabled={saving}>Cancel</button>
        <button type="submit" className="btn btn-primary" disabled={!ready || saving}>{saving ? 'Saving...' : farm ? 'Save changes' : 'Save as a draft'}</button>
      </div>
    </form>
  );
};

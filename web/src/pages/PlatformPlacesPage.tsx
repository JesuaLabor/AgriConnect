import React, { useCallback, useEffect, useState } from 'react';
import { Navigate } from 'react-router-dom';
import { placesApi } from '../api/places';
import type { UnmatchedPlace } from '../api/places';
import { useAuth } from '../contexts/AuthContext';
import { useToast } from '../contexts/ToastContext';
import { LocationSelector } from '../components/LocationSelector';
import { Modal } from '../components/tenant/TenantUi';

const apiError = (e: any, fallback: string): string => e?.response?.data?.error || fallback;
const label = (p: UnmatchedPlace): string => [p.municipality, p.province, p.region].filter(Boolean).join(', ');

const AssignDialog: React.FC<{ place: UnmatchedPlace; onClose: () => void; onDone: () => void }> = ({ place, onClose, onDone }) => {
  const { success } = useToast();
  const [names, setNames] = useState({ region: '', province: '', municipality: '' });
  const [code, setCode] = useState('');
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!code) return setProblem('Choose the city or municipality from the list.');
    setBusy(true);
    setProblem('');
    try {
      const n = await placesApi.assign(place, code);
      success('Place assigned', `${n} record${n === 1 ? '' : 's'} now use ${names.municipality}.`);
      onDone();
      onClose();
    } catch (err: any) {
      setProblem(apiError(err, 'Could not assign the place.'));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      title="Choose the real place"
      subtitle={`Written as: ${label(place)}`}
      onClose={onClose}
      confirmClose={code !== '' && !busy}
      width={560}
      footer={(requestClose) => (
        <>
          <button type="button" className="btn btn-secondary" onClick={requestClose}>Cancel</button>
          <button type="submit" form="assign-place-form" className="btn btn-primary" disabled={busy || !code}>{busy ? 'Saving…' : 'Assign'}</button>
        </>
      )}
    >
      <form id="assign-place-form" onSubmit={submit} noValidate>
        <p style={{ marginTop: 0, fontSize: 13, color: 'var(--color-text-secondary, #64748B)' }}>
          Every user, program and municipality written exactly like this gets the place you choose. Their barangay text is kept as it is.
        </p>
        <LocationSelector
          region={names.region} province={names.province} municipality={names.municipality} barangay="" excludeBarangay
          onCodeChange={setCode} onChange={(r, p, m) => setNames({ region: r, province: p, municipality: m })}
        />
        {problem && <div role="alert" style={{ marginTop: 12, padding: '10px 12px', borderRadius: 10, background: '#FEF2F2', color: '#991B1B', fontSize: 13, fontWeight: 600 }}>{problem}</div>}
      </form>
    </Modal>
  );
};

/** Places that were typed by hand before the PSGC was adopted and could not be matched to it by name. */
export const PlatformPlacesPage: React.FC = () => {
  const { user } = useAuth();
  const { error: toastError } = useToast();
  const [rows, setRows] = useState<UnmatchedPlace[] | null>(null);
  const [failed, setFailed] = useState(false);
  const [assigning, setAssigning] = useState<UnmatchedPlace | null>(null);
  const isPlatformAdmin = user?.role === 'super_admin';

  const load = useCallback(async () => {
    try {
      setRows(await placesApi.listUnmatched());
      setFailed(false);
    } catch (e) {
      setFailed(true);
      toastError('Could not load the places', apiError(e, 'Please try again.'));
    }
  }, [toastError]);

  useEffect(() => { if (isPlatformAdmin) load(); }, [isPlatformAdmin, load]);

  if (!isPlatformAdmin) return <Navigate to="/dashboard" replace />;

  return (
    <div className="app-container" style={{ paddingBottom: 40 }}>
      <h1 style={{ fontSize: 24, fontWeight: 800, margin: '0 0 4px 0', color: 'var(--color-dark-green, #0E4A27)' }}>Unmatched places</h1>
      <p style={{ fontSize: 14, color: 'var(--color-text-secondary, #64748B)', margin: '0 0 18px 0', maxWidth: 720 }}>
        These municipalities and cities were typed by hand and could not be matched to the official Philippine place list (PSGC) by name. Matching each one lets the same place be recognised however it is spelled.
      </p>
      {failed ? (
        <div role="alert" style={{ padding: 24, textAlign: 'center' }}>
          <p>Could not load the list.</p>
          <button type="button" className="btn btn-secondary" onClick={load}>Try again</button>
        </div>
      ) : rows === null ? (
        <p role="status" style={{ padding: 30, textAlign: 'center' }}>Loading…</p>
      ) : rows.length === 0 ? (
        <div style={{ padding: '36px 16px', textAlign: 'center', border: '1.5px dashed var(--color-border, #CBD5E1)', borderRadius: 16, color: 'var(--color-text-secondary, #64748B)' }}>
          Every place is matched to the official list.
        </div>
      ) : (
        <div style={{ display: 'grid', gap: 10 }}>
          {rows.map((r) => (
            <div key={`${r.region}|${r.province}|${r.municipality}`} style={{ display: 'flex', alignItems: 'center', gap: 12, flexWrap: 'wrap', padding: '12px 14px', border: '1.5px solid var(--color-border, #E2E8F0)', borderRadius: 14, background: 'var(--color-surface, #FFFFFF)' }}>
              <div style={{ flex: '1 1 260px', minWidth: 0 }}>
                <strong>{r.municipality}</strong>
                <div style={{ fontSize: 12, color: 'var(--color-text-secondary, #64748B)', marginTop: 2 }}>
                  {[r.province, r.region].filter(Boolean).join(', ')} · {r.users} user{r.users === 1 ? '' : 's'}
                  {r.tenants > 0 && ` · ${r.tenants} municipality subscription${r.tenants === 1 ? '' : 's'}`}
                  {r.programs > 0 && ` · ${r.programs} program${r.programs === 1 ? '' : 's'}`}
                </div>
              </div>
              <button type="button" className="btn btn-primary" style={{ padding: '6px 14px', fontSize: 13 }} onClick={() => setAssigning(r)} aria-label={`Choose the real place for ${r.municipality}`}>Choose place</button>
            </div>
          ))}
        </div>
      )}
      {assigning && <AssignDialog place={assigning} onClose={() => setAssigning(null)} onDone={load} />}
    </div>
  );
};

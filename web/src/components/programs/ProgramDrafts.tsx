import React, { useCallback, useEffect, useState } from 'react';
import { programApi } from '../../api/program';
import { useToast } from '../../contexts/ToastContext';
import { ConfirmDeleteModal } from '../ConfirmDeleteModal';
import { Icon } from '../Icon';
import type { GovernmentProgram } from '../../types/program';

/**
 * Programs saved but not published (for example by AgriBot after the person confirmed). Only the municipality's team sees them; nobody can
 * apply until Publish. Shows nothing when there are no drafts or the person may not manage programs.
 */
export const ProgramDrafts: React.FC<{ onChanged: () => void }> = ({ onChanged }) => {
  const { success, error: toastError } = useToast();
  const [drafts, setDrafts] = useState<GovernmentProgram[]>([]);
  const [busyId, setBusyId] = useState<string | null>(null);
  const [deleting, setDeleting] = useState<GovernmentProgram | null>(null);

  const load = useCallback(async () => {
    try {
      setDrafts(await programApi.listDrafts());
    } catch {
      setDrafts([]); // not allowed (no programs permission) or not reachable: nothing to show
    }
  }, []);
  useEffect(() => { load(); }, [load]);

  const publish = async (d: GovernmentProgram) => {
    setBusyId(d.id);
    try {
      await programApi.publishDraft(d.id);
      success('Published', `"${d.title}" is now open to applicants.`);
      await load();
      onChanged();
    } catch (e: any) {
      toastError('Could not publish', e?.response?.data?.error || 'Try again.');
    } finally {
      setBusyId(null);
    }
  };

  const remove = async () => {
    if (!deleting) return;
    setBusyId(deleting.id);
    try {
      await programApi.deleteDraft(deleting.id);
      success('Draft deleted', `"${deleting.title}" was removed.`);
      setDeleting(null);
      await load();
    } catch (e: any) {
      toastError('Could not delete', e?.response?.data?.error || 'Try again.');
    } finally {
      setBusyId(null);
    }
  };

  if (drafts.length === 0) return null;
  return (
    <section className="card" aria-label="Program drafts" style={{ padding: '18px 22px', borderRadius: 16, marginBottom: 24, border: '1.5px solid #FDE68A' }}>
      <h2 style={{ fontSize: 16, fontWeight: 800, margin: '0 0 4px', color: '#78350F' }}>Drafts ({drafts.length})</h2>
      <p style={{ margin: '0 0 12px', fontSize: 13, color: '#78350F' }}>Not published: members cannot see these or apply. Review one, then publish it or delete it.</p>
      <div style={{ display: 'grid', gap: 10 }}>
        {drafts.map((d) => (
          <div key={d.id} style={{ display: 'flex', flexWrap: 'wrap', gap: 10, alignItems: 'center', justifyContent: 'space-between', padding: '10px 12px', border: '1px solid #FEF3C7', borderRadius: 12 }}>
            <div style={{ minWidth: 0 }}>
              <strong>{d.title}</strong>
              <div style={{ fontSize: 13, color: '#475569' }}>{d.type === 'beneficiary_list' ? 'Beneficiary list' : 'Application program'}{d.agency ? `, ${d.agency}` : ''}</div>
              <div style={{ fontSize: 13, color: '#475569' }}>{d.description}</div>
            </div>
            <div style={{ display: 'flex', gap: 8 }}>
              <button type="button" className="btn btn-primary" disabled={busyId === d.id} onClick={() => publish(d)}>Publish {d.title}</button>
              <button type="button" className="btn btn-secondary" disabled={busyId === d.id} onClick={() => setDeleting(d)}><Icon name="trash" /> Delete {d.title}</button>
            </div>
          </div>
        ))}
      </div>
      <ConfirmDeleteModal
        isOpen={deleting !== null}
        onClose={() => setDeleting(null)}
        onConfirm={remove}
        item={deleting ? { id: deleting.id, name: deleting.title, typeLabel: 'Program draft' } : null}
        title="Delete this draft?"
        description="The draft is removed for good. Programs that were published are never deleted."
        confirmText="Yes, delete the draft"
        cancelText="Keep it"
        isDeleting={busyId !== null}
      />
    </section>
  );
};

import React, { useEffect, useState } from 'react';
import { profileApi } from '../../api/profile';
import { useToast } from '../../contexts/ToastContext';
import type { BlockedPerson } from '../../types/profile';
import { Modal } from '../tenant/TenantUi';
import { PersonAvatar } from './PersonAvatar';

/** The people you blocked, with a button to unblock each. */
export const BlockedPeopleModal: React.FC<{ onClose: () => void }> = ({ onClose }) => {
  const { success, error: toastError } = useToast();
  const [list, setList] = useState<BlockedPerson[] | null>(null);
  const [busyId, setBusyId] = useState('');

  useEffect(() => {
    profileApi.blocked().then(setList).catch(() => { setList([]); toastError('Could not load', 'Please try again.'); });
  }, [toastError]);

  const unblock = async (p: BlockedPerson) => {
    setBusyId(p.id);
    try {
      await profileApi.unblock(p.id);
      setList((l) => (l ?? []).filter((x) => x.id !== p.id));
      success('Unblocked', `${p.name} can see your profile and message you again.`);
    } catch {
      toastError('Could not unblock', 'Please try again.');
    } finally {
      setBusyId('');
    }
  };

  return (
    <Modal title="Blocked people" subtitle="Blocked people cannot open your profile or message you, and you do not see each other's posts." onClose={onClose} width={480}>
      {list === null && <p role="status">Loading…</p>}
      {list && list.length === 0 && <p style={{ margin: 0 }}>You have not blocked anyone.</p>}
      <ul style={{ listStyle: 'none', margin: 0, padding: 0, display: 'grid', gap: 10 }}>
        {(list ?? []).map((p) => (
          <li key={p.id} style={{ display: 'flex', alignItems: 'center', gap: 12 }}>
            <PersonAvatar name={p.name} photoUrl={p.photoUrl} />
            <span style={{ flex: 1, fontWeight: 700, overflowWrap: 'anywhere' }}>{p.name}</span>
            <button type="button" className="btn btn-secondary" disabled={busyId === p.id} onClick={() => unblock(p)}>Unblock</button>
          </li>
        ))}
      </ul>
    </Modal>
  );
};

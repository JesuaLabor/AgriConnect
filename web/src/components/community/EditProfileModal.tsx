import React, { useState } from 'react';
import { Link } from 'react-router-dom';
import { profileApi } from '../../api/profile';
import { useToast } from '../../contexts/ToastContext';
import { OPEN_TO_LABEL } from '../../types/profile';
import type { ProfileSettings, PublicProfile } from '../../types/profile';
import { FormField, Modal } from '../tenant/TenantUi';

const parseCrops = (text: string): string[] => text.split(',').map((c) => c.trim()).filter(Boolean);

/** Edit the words and choices shown on your public profile. Everything is optional. */
export const EditProfileModal: React.FC<{ profile: PublicProfile; onClose: () => void; onSaved: (p: PublicProfile) => void }> = ({ profile, onClose, onSaved }) => {
  const { success, error: toastError } = useToast();
  const start: ProfileSettings = profile.settings ?? { headline: '', bio: '', crops: [], showBarangay: false, visibility: 'members', coverUrl: '', openTo: [] };
  const choices = profile.openToChoices ?? [];
  const [headline, setHeadline] = useState(start.headline);
  const [bio, setBio] = useState(start.bio);
  const [crops, setCrops] = useState((start.crops ?? []).join(', '));
  const [showBarangay, setShowBarangay] = useState(start.showBarangay);
  const [visibility, setVisibility] = useState(start.visibility);
  const [openTo, setOpenTo] = useState<string[]>(start.openTo ?? []);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');

  const dirty = headline !== start.headline || bio !== start.bio || crops !== (start.crops ?? []).join(', ') || showBarangay !== start.showBarangay || visibility !== start.visibility || openTo.join(',') !== (start.openTo ?? []).join(',');

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    const list = parseCrops(crops);
    if (list.length > 10) {
      setProblem('Add at most 10 crops.');
      return;
    }
    setBusy(true);
    setProblem('');
    try {
      const saved = await profileApi.update({ headline, bio, crops: list, showBarangay, visibility, openTo });
      success('Profile saved', 'Other members now see your changes.');
      onSaved(saved);
      onClose();
    } catch (err: any) {
      const msg = err?.response?.data?.error || 'Could not save your profile.';
      setProblem(msg);
      toastError('Could not save', msg);
    } finally {
      setBusy(false);
    }
  };

  const choice = (value: 'members' | 'municipality', title: string, text: string) => (
    <label style={{ display: 'flex', gap: 10, alignItems: 'flex-start', padding: '10px 12px', border: `1.5px solid ${visibility === value ? '#22C55E' : 'var(--color-border, #E2E8F0)'}`, borderRadius: 12, cursor: 'pointer', background: visibility === value ? 'rgba(34,197,94,0.07)' : 'transparent' }}>
      <input type="radio" name="pf-visibility" checked={visibility === value} onChange={() => setVisibility(value)} style={{ marginTop: 3, accentColor: '#16A34A' }} />
      <span><span style={{ display: 'block', fontSize: 14, fontWeight: 700 }}>{title}</span><span style={{ display: 'block', fontSize: 12.5, color: 'var(--color-text-secondary, #64748B)' }}>{text}</span></span>
    </label>
  );

  return (
    <Modal
      title="Edit profile"
      subtitle="Everything here is optional. Other AgriConnect members can see it."
      onClose={onClose}
      width={600}
      confirmClose={dirty && !busy}
      footer={(requestClose) => (
        <>
          <button type="button" className="btn btn-secondary" onClick={requestClose}>Cancel</button>
          <button type="submit" form="profile-form" className="btn btn-primary" disabled={busy}>{busy ? 'Saving…' : 'Save profile'}</button>
        </>
      )}
    >
      <form id="profile-form" onSubmit={submit} noValidate>
        <FormField label="Headline" htmlFor="pf-headline" hint={`${headline.length}/80. One line about you, for example "Rice and corn farmer in Valencia City".`}>
          <input id="pf-headline" className="form-input" value={headline} maxLength={80} onChange={(e) => setHeadline(e.target.value)} />
        </FormField>
        <FormField label="About you" htmlFor="pf-bio" hint={`${bio.length}/500`}>
          <textarea id="pf-bio" className="form-input" rows={5} value={bio} maxLength={500} onChange={(e) => setBio(e.target.value)} style={{ resize: 'vertical' }} />
        </FormField>
        <FormField label="Crops you grow or deal in" htmlFor="pf-crops" hint="Separate with commas, up to 10. For example: Rice, Corn, Banana">
          <input id="pf-crops" className="form-input" value={crops} onChange={(e) => setCrops(e.target.value)} />
        </FormField>

        {choices.length > 0 && (
          <fieldset style={{ border: 'none', padding: 0, margin: '0 0 14px' }}>
            <legend style={{ fontSize: 13, fontWeight: 700, marginBottom: 8 }}>I am open to</legend>
            <div style={{ display: 'flex', gap: 14, flexWrap: 'wrap' }}>
              {choices.map((c) => (
                <label key={c} style={{ display: 'flex', gap: 8, alignItems: 'center', fontSize: 14, fontWeight: 600 }}>
                  <input type="checkbox" checked={openTo.includes(c)} onChange={(e) => setOpenTo((cur) => (e.target.checked ? [...cur, c] : cur.filter((x) => x !== c)))} style={{ width: 18, height: 18, accentColor: '#16A34A' }} />
                  {OPEN_TO_LABEL[c] ?? c}
                </label>
              ))}
            </div>
          </fieldset>
        )}

        <div style={{ fontSize: 13, fontWeight: 700, margin: '4px 0 8px' }}>Who can see my profile</div>
        <div style={{ display: 'grid', gap: 8, marginBottom: 14 }}>
          {choice('members', 'All AgriConnect members', 'Anyone signed in with an approved account.')}
          {choice('municipality', 'Only members of my municipality', 'Other municipalities cannot open your profile.')}
        </div>

        <label style={{ display: 'flex', gap: 10, alignItems: 'center', fontSize: 14, fontWeight: 600, marginBottom: 12 }}>
          <input type="checkbox" checked={showBarangay} onChange={(e) => setShowBarangay(e.target.checked)} style={{ width: 18, height: 18, accentColor: '#16A34A' }} /> Show my barangay
        </label>

        <p style={{ fontSize: 12.5, color: 'var(--color-text-secondary, #64748B)', margin: '0 0 4px' }}>
          Your name, photo, role and municipality always show. Your email, phone number, address and payment details are never shown. Change your photo or contact details in your <Link to="/profile">account settings</Link>.
        </p>
        {problem && <div role="alert" style={{ marginTop: 10, padding: '10px 12px', borderRadius: 10, background: '#FEF2F2', color: '#991B1B', border: '1px solid #FECACA', fontSize: 13, fontWeight: 600 }}>{problem}</div>}
      </form>
    </Modal>
  );
};

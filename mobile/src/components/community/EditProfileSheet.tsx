import React, { useRef, useState } from 'react';
import { api } from '../../api';
import { communityApi, errorMessage, OPEN_TO_LABEL } from '../../api/community';
import type { MemberProfile } from '../../types/app';
import { Icon } from '../Icon';
import { Spinner } from '../Spinner';
import { img, Sheet } from './Sheet';

/** Edit your own community profile: headline, about, crops, what you are open to, who can see it, and your photos. */
export const EditProfileSheet: React.FC<{ profile: MemberProfile; onClose: () => void; onSaved: () => void }> = ({ profile, onClose, onSaved }) => {
  const s = profile.settings;
  const [headline, setHeadline] = useState(s?.headline ?? '');
  const [bio, setBio] = useState(s?.bio ?? '');
  const [crops, setCrops] = useState((s?.crops ?? []).join(', '));
  const [showBarangay, setShowBarangay] = useState(s?.showBarangay ?? false);
  const [visibility, setVisibility] = useState<'members' | 'municipality'>(s?.visibility ?? 'members');
  const [coverUrl, setCoverUrl] = useState(s?.coverUrl ?? '');
  const [openTo, setOpenTo] = useState<string[]>(s?.openTo ?? []);
  const [busy, setBusy] = useState(false);
  const [uploading, setUploading] = useState(false);
  const [err, setErr] = useState('');
  const photoRef = useRef<HTMLInputElement>(null);
  const coverRef = useRef<HTMLInputElement>(null);

  const upload = async (file: File | undefined, kind: 'photo' | 'cover') => {
    if (!file) return;
    setUploading(true);
    setErr('');
    try {
      if (kind === 'photo') {
        await api.uploadPhoto(file);
        onSaved(); // the photo is saved at once; the screen refreshes behind this sheet
      } else {
        setCoverUrl((await api.uploadImage(file)).url);
      }
    } catch (e) {
      setErr(errorMessage(e, 'The picture could not be uploaded.'));
    } finally {
      setUploading(false);
    }
  };

  const save = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr('');
    try {
      await communityApi.updateProfile({
        headline: headline.trim(), bio: bio.trim(), showBarangay, visibility, coverUrl, openTo,
        crops: crops.split(',').map((c) => c.trim()).filter(Boolean),
      });
      onSaved();
      onClose();
    } catch (ex) {
      setErr(errorMessage(ex, 'Could not save your profile.'));
    } finally {
      setBusy(false);
    }
  };

  const toggleOpen = (key: string) => setOpenTo((cur) => (cur.includes(key) ? cur.filter((k) => k !== key) : [...cur, key]));

  return (
    <Sheet title="Edit your profile" onClose={onClose}>
      <form onSubmit={save}>
        {err && <div className="error-box">{err}</div>}
        <div className="edit-pictures">
          <button type="button" className="btn btn-secondary" disabled={uploading} onClick={() => photoRef.current?.click()}><Icon name="camera" /> Change photo</button>
          <button type="button" className="btn btn-secondary" disabled={uploading} onClick={() => coverRef.current?.click()}><Icon name="image" /> {coverUrl ? 'Change cover' : 'Add cover'}</button>
          <input ref={photoRef} type="file" accept="image/*" hidden aria-label="Choose a profile photo" onChange={(e) => upload(e.target.files?.[0], 'photo')} />
          <input ref={coverRef} type="file" accept="image/*" hidden aria-label="Choose a cover picture" onChange={(e) => upload(e.target.files?.[0], 'cover')} />
        </div>
        {coverUrl && (
          <div className="composer-photo">
            <img src={img(coverUrl)} alt="Cover" />
            <button type="button" className="btn btn-secondary" onClick={() => setCoverUrl('')}>Remove cover</button>
          </div>
        )}
        <div className="field">
          <label className="label" htmlFor="ep-headline">Headline</label>
          <input id="ep-headline" className="input" maxLength={80} placeholder="Rice and corn farmer in Valencia" value={headline} onChange={(e) => setHeadline(e.target.value)} />
        </div>
        <div className="field">
          <label className="label" htmlFor="ep-bio">About you</label>
          <textarea id="ep-bio" className="input input-textarea" rows={4} maxLength={500} value={bio} onChange={(e) => setBio(e.target.value)} />
        </div>
        <div className="field">
          <label className="label" htmlFor="ep-crops">Crops you grow or deal in</label>
          <input id="ep-crops" className="input" placeholder="Rice, Corn, Banana" value={crops} onChange={(e) => setCrops(e.target.value)} />
        </div>
        {(profile.openToChoices ?? []).length > 0 && (
          <div className="field">
            <div className="label">Open to</div>
            {(profile.openToChoices ?? []).map((k) => (
              <label key={k} className="check-row"><input type="checkbox" checked={openTo.includes(k)} onChange={() => toggleOpen(k)} /> {OPEN_TO_LABEL[k] ?? k}</label>
            ))}
          </div>
        )}
        <div className="field">
          <div className="label">Who can see your profile</div>
          <label className="check-row"><input type="radio" name="ep-vis" checked={visibility === 'members'} onChange={() => setVisibility('members')} /> All AgriConnect members</label>
          <label className="check-row"><input type="radio" name="ep-vis" checked={visibility === 'municipality'} onChange={() => setVisibility('municipality')} /> Only people of my municipality</label>
        </div>
        <label className="check-row"><input type="checkbox" checked={showBarangay} onChange={(e) => setShowBarangay(e.target.checked)} /> Show my barangay on my profile</label>
        <button className="btn btn-primary" type="submit" disabled={busy || uploading} style={{ marginTop: 12 }}>{busy ? <Spinner size={20} /> : 'Save profile'}</button>
      </form>
    </Sheet>
  );
};

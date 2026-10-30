import React, { useRef, useState } from 'react';
import { api } from '../../api';
import { communityApi, errorMessage, TOPICS } from '../../api/community';
import type { Post } from '../../types/app';
import { Icon } from '../Icon';
import { Spinner } from '../Spinner';
import { img, Sheet } from './Sheet';

/** Write a post (or edit one of yours), with an optional photo. */
export const ComposerSheet: React.FC<{ post?: Post; onClose: () => void; onSaved: (p: Post) => void }> = ({ post, onClose, onSaved }) => {
  const [category, setCategory] = useState(post?.category ?? 'general');
  const [body, setBody] = useState(post?.body ?? '');
  const [imageUrl, setImageUrl] = useState(post?.imageUrl ?? '');
  const [busy, setBusy] = useState(false);
  const [uploading, setUploading] = useState(false);
  const [err, setErr] = useState('');
  const fileRef = useRef<HTMLInputElement>(null);

  const attach = async (file?: File) => {
    if (!file) return;
    setUploading(true);
    setErr('');
    try {
      setImageUrl((await api.uploadImage(file)).url);
    } catch (ex) {
      setErr(errorMessage(ex, 'The photo could not be uploaded.'));
    } finally {
      setUploading(false);
    }
  };

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!body.trim()) { setErr('Write something to share.'); return; }
    setBusy(true);
    setErr('');
    try {
      const payload = { body: body.trim(), category, imageUrl };
      onSaved(post ? await communityApi.updatePost(post.id, payload) : await communityApi.createPost(payload));
    } catch (ex) {
      setErr(errorMessage(ex, 'Could not publish the post.'));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Sheet title={post ? 'Edit post' : 'Start a discussion'} onClose={onClose}>
      <form onSubmit={submit}>
        {err && <div className="error-box">{err}</div>}
        <div className="field">
          <label className="label" htmlFor="cs-cat">Topic</label>
          <select id="cs-cat" className="input" value={category} onChange={(e) => setCategory(e.target.value)}>
            {TOPICS.filter((t) => t.key !== 'all').map((t) => <option key={t.key} value={t.key}>{t.label}</option>)}
          </select>
        </div>
        <div className="field">
          <label className="label" htmlFor="cs-body">What is on your mind?</label>
          <textarea id="cs-body" className="input input-textarea" rows={4} maxLength={5000} placeholder="Share a question, a tip or a photo from your farm" value={body} onChange={(e) => setBody(e.target.value)} />
        </div>
        {imageUrl && (
          <div className="composer-photo">
            <img src={img(imageUrl)} alt="Attached" />
            <button type="button" className="btn btn-secondary" onClick={() => setImageUrl('')}>Remove photo</button>
          </div>
        )}
        <input ref={fileRef} type="file" accept="image/*" hidden aria-label="Choose a photo" onChange={(e) => attach(e.target.files?.[0])} />
        <div className="composer-actions">
          <button type="button" className="btn btn-secondary" disabled={uploading} onClick={() => fileRef.current?.click()}>{uploading ? <Spinner size={18} /> : <><Icon name="camera" /> Photo</>}</button>
          <button className="btn btn-primary" type="submit" disabled={busy || uploading}>{busy ? <Spinner size={20} /> : post ? 'Save changes' : 'Publish post'}</button>
        </div>
      </form>
    </Sheet>
  );
};

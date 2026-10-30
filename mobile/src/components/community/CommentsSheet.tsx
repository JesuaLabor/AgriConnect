import React, { useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { communityApi, errorMessage } from '../../api/community';
import { useOffline } from '../../contexts/OfflineContext';
import type { PostComment } from '../../types/app';
import { Spinner } from '../Spinner';
import { ago, Avatar, Sheet } from './Sheet';

export const CommentsSheet: React.FC<{ postId: string; onClose: () => void; onCount: (n: number) => void }> = ({ postId, onClose, onCount }) => {
  const navigate = useNavigate();
  const { isOnline } = useOffline();
  const [list, setList] = useState<PostComment[] | null>(null);
  const [text, setText] = useState('');
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');

  useEffect(() => {
    communityApi.comments(postId).then(setList).catch(() => { setList([]); setErr('Comments could not be loaded.'); });
  }, [postId]);

  const send = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!text.trim()) return;
    setBusy(true);
    setErr('');
    try {
      const c = await communityApi.addComment(postId, text.trim());
      const next = [...(list ?? []), c];
      setList(next);
      onCount(next.length);
      setText('');
    } catch (ex) {
      setErr(errorMessage(ex, 'Could not send the comment.'));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Sheet title="Comments" onClose={onClose}>
      <div className="comment-list">
        {list === null ? <Spinner /> : list.length === 0 ? <div className="mp-muted">No comments yet. Start the conversation.</div> : list.map((c) => (
          <div key={c.id} className="comment-row">
            <button type="button" className="comment-who" aria-label={`View ${c.authorName}'s profile`} onClick={() => navigate(`/people/${c.authorId}`)}>
              <Avatar name={c.authorName} photoUrl={c.authorPhotoUrl} size={30} />
            </button>
            <div className="comment-bubble">
              <div className="author-name">{c.authorName}{c.authorPosition ? <span className="author-role">, {c.authorPosition}</span> : null}</div>
              <div style={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{c.body}</div>
              <div className="mp-muted">{ago(c.createdAt)}</div>
            </div>
          </div>
        ))}
      </div>
      {err && <div className="error-box">{err}</div>}
      <form onSubmit={send} className="comment-form">
        <input className="input" aria-label="Write a comment" placeholder={isOnline ? 'Write a comment' : 'You are offline'} value={text} maxLength={1000} disabled={!isOnline} onChange={(e) => setText(e.target.value)} />
        <button className="btn btn-primary" type="submit" disabled={busy || !text.trim() || !isOnline}>Send</button>
      </form>
    </Sheet>
  );
};

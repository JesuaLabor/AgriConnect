import React, { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { communityApi, errorMessage, REACTIONS, TOPICS } from '../../api/community';
import { useAuth } from '../../contexts/AuthContext';
import { useOffline } from '../../contexts/OfflineContext';
import type { Post, ReactionType } from '../../types/app';
import { Icon } from '../Icon';
import { Spinner } from '../Spinner';
import { CommentsSheet } from './CommentsSheet';
import { ComposerSheet } from './ComposerSheet';
import { ReportSheet } from './ReportSheet';
import { ago, Avatar, img, Sheet } from './Sheet';

const topicLabel = (key: string) => TOPICS.find((t) => t.key === key)?.label ?? key.replace(/_/g, ' ');

// The server fills a missing title with the start of the body (cut with "..."); showing both repeats the text.
const showTitle = (p: Post): boolean => {
  const t = p.title?.replace(/(\.\.\.|…)$/, '').trim();
  return !!t && !p.body.startsWith(t);
};

const Body: React.FC<{ post: Post; onOpenAuthor: () => void }> = ({ post, onOpenAuthor }) => (
  <>
    <div className="section-header" style={{ marginBottom: 8 }}>
      <div className="author-row" role="link" tabIndex={0} aria-label={`View ${post.authorName}'s profile`} style={{ cursor: 'pointer' }} onClick={onOpenAuthor}
        onKeyDown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); onOpenAuthor(); } }}>
        <Avatar name={post.authorName} photoUrl={post.authorPhotoUrl} />
        <div>
          <div className="author-name">{post.authorName}</div>
          <div className="author-role">{post.authorPosition ? `${post.authorPosition} · ` : ''}{post.authorRole.replace(/_/g, ' ')} · {ago(post.createdAt)}</div>
        </div>
      </div>
      <span className="category-tag">{topicLabel(post.category)}</span>
    </div>
    {showTitle(post) && <div className="post-title">{post.title}</div>}
    <div className="post-body">{post.body}</div>
    {post.imageUrl && <img className="post-photo" src={img(post.imageUrl)} alt="" loading="lazy" />}
    {post.videoUrl && <video className="post-photo" src={img(post.videoUrl)} controls preload="metadata" />}
  </>
);

/** One post: reactions, comments, share, and (for your own) edit and delete; for others, report and block. */
export const PostCard: React.FC<{ post: Post; onChange: (p: Post) => void; onRemove: (id: string) => void; onNotice: (message: string) => void; onGone?: () => void }> = ({ post, onChange, onRemove, onNotice, onGone }) => {
  const navigate = useNavigate();
  const { user } = useAuth();
  const { isOnline } = useOffline();
  const mine = user?.id === post.authorId;
  const [sheet, setSheet] = useState<null | 'comments' | 'menu' | 'edit' | 'report' | 'react' | 'share' | 'delete'>(null);
  const [busy, setBusy] = useState(false);
  const [comment, setComment] = useState('');

  const guard = (): boolean => {
    if (isOnline) return true;
    onNotice('You are offline. Connect to the internet and try again.');
    return false;
  };

  const react = async (type: ReactionType) => {
    if (!guard()) return;
    setSheet(null);
    try {
      onChange(await communityApi.react(post.id, type));
    } catch (e) {
      onNotice(errorMessage(e, 'Could not save your reaction.'));
    }
  };

  const remove = async () => {
    setBusy(true);
    try {
      await communityApi.deletePost(post.id);
      onRemove(post.id);
    } catch (e) {
      onNotice(errorMessage(e, 'Could not delete the post.'));
      setSheet(null);
    } finally {
      setBusy(false);
    }
  };

  const share = async () => {
    setBusy(true);
    try {
      await communityApi.createPost({ body: comment.trim() || 'Shared a post', category: 'general', sharedPostId: post.id });
      setSheet(null);
      setComment('');
      onNotice('Shared to your profile.');
    } catch (e) {
      onNotice(errorMessage(e, 'Could not share the post.'));
    } finally {
      setBusy(false);
    }
  };

  const block = async () => {
    setBusy(true);
    try {
      await communityApi.block(post.authorId);
      setSheet(null);
      onNotice(`${post.authorName} is blocked. You will no longer see each other's posts.`);
      onGone?.();
    } catch (e) {
      onNotice(errorMessage(e, 'Could not block this person.'));
    } finally {
      setBusy(false);
    }
  };

  const total = post.totalReactions ?? 0;
  const open = () => navigate(`/people/${post.authorId}`);

  return (
    <div className="community-card" data-testid="post-card">
      <Body post={post} onOpenAuthor={open} />
      {post.sharedPost && (
        <div className="shared-post"><Body post={post.sharedPost} onOpenAuthor={() => navigate(`/people/${post.sharedPost!.authorId}`)} /></div>
      )}

      <div className="mp-muted" style={{ marginTop: 8 }}>{total} {total === 1 ? 'reaction' : 'reactions'} · {post.commentsCount} {post.commentsCount === 1 ? 'comment' : 'comments'}</div>
      <div className="card-footer post-actions">
        <button className={`upvote-btn ${post.myReaction ? 'active' : ''}`} type="button" aria-pressed={!!post.myReaction} onClick={() => (post.myReaction ? react(post.myReaction) : react('like'))} onContextMenu={(e) => { e.preventDefault(); setSheet('react'); }}>
          {post.myReaction ? REACTIONS.find((r) => r.key === post.myReaction)?.label : 'Like'}
        </button>
        <button className="upvote-btn" type="button" aria-label="Choose a reaction" onClick={() => setSheet('react')}>React</button>
        <button className="upvote-btn" type="button" onClick={() => setSheet('comments')}><Icon name="message" /> Comment</button>
        <button className="upvote-btn" type="button" onClick={() => guard() && setSheet('share')}>Share</button>
        <button className="upvote-btn" type="button" aria-label="More options" onClick={() => setSheet('menu')}>More</button>
      </div>

      {sheet === 'comments' && <CommentsSheet postId={post.id} onClose={() => setSheet(null)} onCount={(n) => onChange({ ...post, commentsCount: n })} />}
      {sheet === 'react' && (
        <Sheet title="React to this post" onClose={() => setSheet(null)}>
          <div className="reaction-grid">
            {REACTIONS.map((r) => <button key={r.key} type="button" className={`chip ${post.myReaction === r.key ? 'active' : ''}`} onClick={() => react(r.key)}>{r.label}</button>)}
          </div>
        </Sheet>
      )}
      {sheet === 'menu' && (
        <Sheet title="Post options" onClose={() => setSheet(null)}>
          <div className="menu-list">
            {mine ? (
              <>
                <button type="button" className="btn btn-secondary" onClick={() => guard() && setSheet('edit')}><Icon name="edit" /> Edit post</button>
                <button type="button" className="btn btn-secondary" onClick={() => guard() && setSheet('delete')}><Icon name="trash" /> Delete post</button>
              </>
            ) : (
              <>
                <button type="button" className="btn btn-secondary" onClick={() => guard() && setSheet('report')}><Icon name="flag" /> Report {post.authorName}</button>
                <button type="button" className="btn btn-secondary" disabled={busy} onClick={() => guard() && block()}>{busy ? <Spinner size={18} /> : <><Icon name="blocked" /> Block {post.authorName}</>}</button>
              </>
            )}
          </div>
        </Sheet>
      )}
      {sheet === 'edit' && <ComposerSheet post={post} onClose={() => setSheet(null)} onSaved={(p) => { setSheet(null); onChange({ ...post, ...p }); }} />}
      {sheet === 'report' && <ReportSheet targetId={post.authorId} targetName={post.authorName} onClose={() => setSheet(null)} onDone={(m) => { setSheet(null); onNotice(m); }} />}
      {sheet === 'delete' && (
        <Sheet title="Delete this post?" onClose={() => setSheet(null)}>
          <p style={{ marginTop: 0 }}>This removes the post, its comments and reactions. It cannot be undone.</p>
          <button className="btn btn-primary" type="button" disabled={busy} onClick={remove}>{busy ? <Spinner size={20} /> : 'Delete post'}</button>
        </Sheet>
      )}
      {sheet === 'share' && (
        <Sheet title="Share this post" onClose={() => setSheet(null)}>
          <div className="field">
            <label className="label" htmlFor="sh-note">Add a comment (optional)</label>
            <textarea id="sh-note" className="input input-textarea" rows={3} maxLength={1000} value={comment} onChange={(e) => setComment(e.target.value)} />
          </div>
          <button className="btn btn-primary" type="button" disabled={busy} onClick={share}>{busy ? <Spinner size={20} /> : 'Share to my profile'}</button>
        </Sheet>
      )}
    </div>
  );
};

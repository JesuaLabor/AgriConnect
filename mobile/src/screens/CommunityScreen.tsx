import React, { useCallback, useEffect, useRef, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { communityApi, TOPICS } from '../api/community';
import { ComposerSheet } from '../components/community/ComposerSheet';
import { PostCard } from '../components/community/PostCard';
import { useNotice } from '../components/community/useNotice';
import { Icon } from '../components/Icon';
import { Spinner } from '../components/Spinner';
import { useOffline } from '../contexts/OfflineContext';
import type { Post } from '../types/app';

/** Posts the feed asks for at a time (the server caps any page at 100). */
const FEED_PAGE = 20;
const cacheKey = (topic: string, following: boolean) => `agri_feed:${topic}:${following ? 'following' : 'everyone'}`;
const readCache = (key: string): Post[] | null => {
  try {
    const raw = localStorage.getItem(key);
    return raw ? (JSON.parse(raw) as Post[]) : null;
  } catch {
    return null;
  }
};

export const CommunityScreen: React.FC = () => {
  const navigate = useNavigate();
  const { isOnline } = useOffline();
  const notice = useNotice();
  const [topic, setTopic] = useState('all');
  const [following, setFollowing] = useState(false);
  const [posts, setPosts] = useState<Post[]>([]);
  const [loading, setLoading] = useState(true);
  const [hasMore, setHasMore] = useState(false);
  const [loadingMore, setLoadingMore] = useState(false);
  const run = useRef(0); // a newer topic or reload makes an older answer stale, so it is dropped
  const [saved, setSaved] = useState(false); // the list on screen is the saved copy, not fresh
  const [composing, setComposing] = useState(false);

  const load = useCallback(async () => {
    const mine = ++run.current;
    setLoading(true);
    setHasMore(false);
    const key = cacheKey(topic, following);
    try {
      const fresh = await communityApi.listPosts(topic, following, { limit: FEED_PAGE });
      if (mine !== run.current) return;
      setPosts(fresh);
      setHasMore(fresh.length >= FEED_PAGE);
      setSaved(false);
      try { localStorage.setItem(key, JSON.stringify(fresh.slice(0, 30))); } catch { /* storage full or blocked: the feed still works */ }
    } catch {
      if (mine !== run.current) return;
      const old = readCache(key);
      setPosts(old ?? []);
      setSaved(!!old);
      if (!old) notice.show('The feed could not be loaded.');
    } finally {
      if (mine === run.current) setLoading(false);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [topic, following]);

  // The next page of older posts (online only; the saved copy is just the newest ones).
  const loadMore = async () => {
    const last = posts[posts.length - 1];
    if (!last || loadingMore) return;
    const mine = run.current;
    setLoadingMore(true);
    try {
      const more = await communityApi.listPosts(topic, following, { limit: FEED_PAGE, before: last.id });
      if (mine !== run.current) return;
      setPosts((cur) => [...cur, ...more.filter((m) => !cur.some((p) => p.id === m.id))]);
      setHasMore(more.length >= FEED_PAGE);
    } catch {
      notice.show('More posts could not be loaded.');
    } finally {
      setLoadingMore(false);
    }
  };

  useEffect(() => { load(); }, [load]);
  useEffect(() => { if (isOnline && saved) load(); }, [isOnline]); // eslint-disable-line react-hooks/exhaustive-deps

  const replace = (p: Post) => setPosts((cur) => cur.map((x) => (x.id === p.id ? { ...x, ...p } : x)));
  const hideAuthor = (authorId: string) => setPosts((cur) => cur.filter((x) => x.authorId !== authorId));

  const startPost = () => {
    if (!isOnline) { notice.show('You are offline. Connect to the internet to post.'); return; }
    setComposing(true);
  };

  return (
    <div>
      <div className="top-bar">
        <button className="back-btn" onClick={() => navigate('/dashboard')}><span aria-hidden="true">←</span> Back</button>
        <div className="top-bar-title">Community</div>
        <button className="btn-action" onClick={startPost}>+ Post</button>
      </div>
      {notice.node}

      <div className="chips-wrapper">
        <div className="chips-scroll">
          {TOPICS.map((t) => (
            <button key={t.key} className={`chip ${topic === t.key ? 'active' : ''}`} aria-pressed={topic === t.key} onClick={() => setTopic(t.key)}>{t.label}</button>
          ))}
        </div>
      </div>

      <div className="scroll-content">
        <div className="feed-tools">
          <div className="segmented" role="group" aria-label="Whose posts">
            <button type="button" aria-pressed={!following} className={!following ? 'active' : ''} onClick={() => setFollowing(false)}>Everyone</button>
            <button type="button" aria-pressed={following} className={following ? 'active' : ''} onClick={() => setFollowing(true)}>Following</button>
          </div>
          <button className="btn btn-secondary feed-link" type="button" onClick={() => navigate('/people')}><Icon name="search" /> Find people</button>
          <button className="btn btn-secondary feed-link" type="button" onClick={() => navigate('/guides')}><Icon name="book" /> Field guides</button>
        </div>

        {saved && <div className="notice-bar" role="status">You are offline. Showing the posts saved on this phone.</div>}

        {loading ? (
          <Spinner />
        ) : posts.length === 0 ? (
          <div className="empty-card">
            <div className="empty-icon"><Icon name="message" /></div>
            <div className="empty-title">{following ? 'Nothing from the people you follow yet' : 'No discussions yet'}</div>
            <div className="empty-desc">{following ? 'Follow people from their profile to see their posts here.' : 'Be the first to start a topic.'}</div>
          </div>
        ) : (
          posts.map((p) => (
            <PostCard key={p.id} post={p} onChange={replace} onRemove={(id) => setPosts((cur) => cur.filter((x) => x.id !== id))} onNotice={notice.show} onGone={() => hideAuthor(p.authorId)} />
          ))
        )}
        {!loading && hasMore && !saved && (
          <button className="btn btn-secondary" type="button" onClick={loadMore} disabled={loadingMore} style={{ margin: '8px auto 16px', display: 'block' }}>
            {loadingMore ? 'Loading…' : 'Show older posts'}
          </button>
        )}
      </div>

      {composing && <ComposerSheet onClose={() => setComposing(false)} onSaved={(p) => { setComposing(false); setPosts((cur) => [p, ...cur]); }} />}
    </div>
  );
};

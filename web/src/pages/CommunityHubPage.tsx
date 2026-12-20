import React, { useState, useEffect, useCallback, useRef } from 'react';
import { useNavigate, useLocation } from 'react-router-dom';
import { CommunityShell } from '../components/community/CommunityShell';
import { communityApi } from '../api/community';
import { useAuth } from '../contexts/AuthContext';
import type { Post } from '../types/community';
import { CommunityTabs } from '../components/community/CommunityTabs';
import { PostCard } from '../components/community/PostCard';
import { PostComposer } from '../components/community/PostComposer';
import { PostModals } from '../components/community/PostModals';
import { usePostThread } from '../components/community/usePostThread';
import { CommunityPostSkeleton } from '../components/PageSkeletons';
import { Icon } from '../components/Icon';
import { LoadError } from '../components/LoadError';

import { GuidesPanel } from '../components/community/guides/GuidesPanel';
interface CommunityHubPageProps {
  initialTab?: 'community' | 'guides';
}

/** Posts the feed asks for at a time (the server caps any page at 100). */
const FEED_PAGE = 20;

export const CommunityHubPage: React.FC<CommunityHubPageProps> = ({ initialTab }) => {
  const navigate = useNavigate();
  const location = useLocation();
  const { user } = useAuth();

  // Tab State
  const [activeTab, setActiveTab] = useState<'community' | 'guides'>(() => {
    if (initialTab) return initialTab;
    if (location.pathname.includes('/guides') || location.hash === '#guides') return 'guides';
    return 'community';
  });

  useEffect(() => {
    if (location.pathname.includes('/guides') || location.hash === '#guides') {
      setActiveTab('guides');
    } else if (location.hash === '#myposts') {
      navigate('/community/profile', { replace: true }); // "My Posts" is now part of My Profile
    } else if (location.hash === '#community' || location.pathname === '/community') {
      setActiveTab('community');
    }
  }, [location.hash, location.pathname, navigate]);

  const handleTabChange = (tab: 'community' | 'guides') => {
    setActiveTab(tab);
    if (tab === 'guides') {
      navigate('/community#guides', { replace: true });
    } else {
      navigate('/community', { replace: true });
    }
  };

  // Community Forum State
  const [posts, setPosts] = useState<Post[]>([]);
  const [loadingPosts, setLoadingPosts] = useState(true);
  const [feedFailed, setFeedFailed] = useState(false);
  const [hasMore, setHasMore] = useState(false);
  const [loadingMore, setLoadingMore] = useState(false);
  const feedRun = useRef(0); // a newer filter or reload makes an older answer stale, so it is dropped
  const [forumCategory, setForumCategory] = useState<string>('all');
  const [followingOnly, setFollowingOnly] = useState(false);

  // Post box (shared component): the feed opens it from its empty state
  const [composerExpanded, setComposerExpanded] = useState(false);

  // Reactions, comments, share, edit and delete of the posts below (shared with the profile page)
  const thread = usePostThread(posts, setPosts, { onShared: (p) => setPosts((prev) => [p, ...prev]) });

  // Fetch posts from backend
  const loadPosts = useCallback(async () => {
    const run = ++feedRun.current;
    setLoadingPosts(true);
    setFeedFailed(false);
    setHasMore(false);
    try {
      const data = (await communityApi.listPosts(forumCategory === 'all' ? undefined : forumCategory, followingOnly, { limit: FEED_PAGE })) || [];
      if (run !== feedRun.current) return;
      setPosts(data);
      setHasMore(data.length >= FEED_PAGE);
    } catch (err) {
      console.error('Failed to fetch community posts:', err);
      if (run === feedRun.current) setFeedFailed(true);
    } finally {
      if (run === feedRun.current) setLoadingPosts(false);
    }
  }, [forumCategory, followingOnly]);

  // The next page of older posts, after the last one on screen.
  const loadMore = async () => {
    const last = posts[posts.length - 1];
    if (!last || loadingMore) return;
    const run = feedRun.current;
    setLoadingMore(true);
    try {
      const more = (await communityApi.listPosts(forumCategory === 'all' ? undefined : forumCategory, followingOnly, { limit: FEED_PAGE, before: last.id })) || [];
      if (run !== feedRun.current) return;
      setPosts((prev) => [...prev, ...more.filter((m) => !prev.some((p) => p.id === m.id))]);
      setHasMore(more.length >= FEED_PAGE);
    } catch (err) {
      console.error('Failed to fetch more community posts:', err);
    } finally {
      setLoadingMore(false);
    }
  };

  useEffect(() => {
    loadPosts();
  }, [loadPosts]);

  return (
    <CommunityShell>
      {/* ─── Page Header ─── */}
      <div className="community-header-wrap community-header">
        <div className="community-header-inner" style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', flexWrap: 'wrap', gap: '16px', marginBottom: '8px' }}>
          <div>
            <h1 className="community-title" style={{ fontSize: '32px', fontWeight: 800, color: '#0E4A27', margin: 0 }}>
              Community Hub
            </h1>
            <p className="community-subtitle" style={{ fontSize: '16px', color: '#525450', marginTop: '6px', marginBottom: 0, maxWidth: '780px', lineHeight: 1.5 }}>
              {activeTab === 'community'
                ? 'Share crop videos, field photos, discuss wholesale market prices, and connect with farmers, suppliers, and agronomists across regions.'
                : 'Practical, step-by-step agricultural handbooks, pest identification sheets, and crop management manuals.'}
            </p>
          </div>
        </div>

      </div>

      {/* ─── Hub tabs: stay at the top while scrolling ─── */}
      <CommunityTabs active={activeTab} onSelect={handleTabChange} />

      {/* ══════════════════════════════════════════════════════════════════════════
          TAB 1: COMMUNITY FORUM & FACEBOOK-STYLE MEDIA FEED
      ══════════════════════════════════════════════════════════════════════════ */}
      {activeTab === 'community' && (
        <div className="community-feed-col">
          <PostComposer expanded={composerExpanded} setExpanded={setComposerExpanded} onPublished={(p) => setPosts((prev) => [p, ...prev])} />

          {/* ─── Streamlined Category Filter Bar ─── */}
          <div
            className="community-filter-bar"
            style={{
              display: 'flex',
              justifyContent: 'space-between',
              alignItems: 'center',
              marginBottom: '20px',
              flexWrap: 'wrap',
              gap: '12px',
            }}
          >
            <div className="community-category-scroll" style={{ display: 'flex', gap: '8px', overflowX: 'auto', paddingBottom: '2px', flexWrap: 'wrap' }}>
              {[
                { key: 'all', label: 'All Feeds' },
                { key: 'crop_advice', label: <><Icon name="seedling" /> Crop Care</> },
                { key: 'pest_control', label: <><Icon name="bug" /> Pest Control</> },
                { key: 'market_talk', label: <><Icon name="money" /> Market & Prices</> },
                { key: 'equipment', label: <><Icon name="tractor" /> Equipment</> },
                { key: 'general', label: <><Icon name="crop" /> General</> },
              ].map((cat) => (
                <button
                  key={cat.key}
                  onClick={() => setForumCategory(cat.key)}
                  aria-pressed={forumCategory === cat.key}
                  className={`community-category-pill ${forumCategory === cat.key ? 'active' : ''}`}
                  style={{
                    padding: '8px 18px',
                    borderRadius: '20px',
                    border: forumCategory === cat.key ? '2px solid #0E4A27' : '1.5px solid #CBD5E1',
                    background: forumCategory === cat.key ? '#0E4A27' : '#FFFFFF',
                    color: forumCategory === cat.key ? '#FFFFFF' : '#475569',
                    fontWeight: 700,
                    fontSize: '14px',
                    cursor: 'pointer',
                    whiteSpace: 'nowrap',
                    transition: 'all 0.15s ease',
                    boxShadow: forumCategory === cat.key ? '0 2px 8px rgba(14, 74, 39, 0.2)' : 'none',
                  }}
                >
                  {cat.label}
                </button>
              ))}
            </div>

            {user && (
              <div className="community-feed-switch" role="group" aria-label="Whose posts">
                <button type="button" aria-pressed={!followingOnly} onClick={() => setFollowingOnly(false)}>Everyone</button>
                <button type="button" aria-pressed={followingOnly} onClick={() => setFollowingOnly(true)}>Following</button>
              </div>
            )}
          </div>

          {/* ─── Feed Posts List ─── */}
          {loadingPosts ? (
            <div role="status" aria-label="Loading community posts...">
              <CommunityPostSkeleton />
              <CommunityPostSkeleton />
              <CommunityPostSkeleton />
            </div>
          ) : feedFailed ? (
            <LoadError message="We could not load the community feed. Check your connection and try again." onRetry={loadPosts} />
          ) : posts.length === 0 ? (
            <div className="card" style={{ padding: '48px', textAlign: 'center', color: '#64748b' }}>
              <div style={{ fontSize: '40px', marginBottom: '12px' }}><Icon name="seedling" /></div>
              <div style={{ fontSize: '20px', fontWeight: 800, color: '#0E4A27', marginBottom: '8px' }}>
                {followingOnly ? 'Nothing from the people you follow yet' : 'No Posts in this Category Yet'}
              </div>
              <p style={{ fontSize: '16px', marginBottom: '20px' }}>
                Be the first to share a farm photo, video update, or agricultural question!
              </p>
              <button onClick={() => setComposerExpanded(true)} className="btn btn-primary">
                + Write the First Post
              </button>
            </div>
          ) : (
            <div style={{ display: 'flex', flexDirection: 'column', gap: '20px' }}>
              {posts.map((post) => (
                <PostCard key={post.id} post={post} thread={thread} />
              ))}
              {hasMore && (
                <button type="button" className="btn btn-secondary" onClick={loadMore} disabled={loadingMore} style={{ alignSelf: 'center' }}>
                  {loadingMore ? 'Loading…' : 'Show older posts'}
                </button>
              )}
            </div>
          )}
        </div>
      )}

      {/* ══════════════════════════════════════════════════════════════════════════
          TAB 2: LEARN & FIELD GUIDES (Handbooks, Pest ID, & Agronomic Manuals)
      ══════════════════════════════════════════════════════════════════════════ */}
      {activeTab === 'guides' && <GuidesPanel />}

      <PostModals thread={thread} />
    </CommunityShell>
  );
};

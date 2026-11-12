import React, { useCallback, useEffect, useRef, useState } from 'react';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { api, getImageUrl } from '../api';
import { profileApi } from '../api/profile';
import { BlockedPeopleModal } from '../components/community/BlockedPeopleModal';
import { CommunityShell } from '../components/community/CommunityShell';
import { CommunityTabs } from '../components/community/CommunityTabs';
import { EditProfileModal } from '../components/community/EditProfileModal';
import { PostCard } from '../components/community/PostCard';
import { PostComposer } from '../components/community/PostComposer';
import { PostModals } from '../components/community/PostModals';
import { FinishProfileCard, ProfileAboutCard } from '../components/community/ProfileSide';
import { ProfileHeader } from '../components/community/ProfileHeader';
import { ProfileSkeleton } from '../components/community/ProfileSkeleton';
import { ReportModal } from '../components/community/ReportModal';
import { usePostThread } from '../components/community/usePostThread';
import { Icon } from '../components/Icon';
import { useAuth } from '../contexts/AuthContext';
import { useChat } from '../contexts/ChatContext';
import { useToast } from '../contexts/ToastContext';
import type { Post } from '../types/community';
import type { ProfileOffer, PublicProfile } from '../types/profile';

const OFFERS: Record<string, string> = { farmer: 'Crops', supplier: 'Products' };
const PAGE = 10;

/** A person's public profile in the Community Hub: cover, photo, who they are, their posts and what they sell. Contact and payment details never appear here. */
export const CommunityProfilePage: React.FC = () => {
  const { id = 'me' } = useParams();
  const navigate = useNavigate();
  const { success, error: toastError } = useToast();
  const { openChatWith } = useChat();
  const { refreshProfile } = useAuth();
  const [profile, setProfile] = useState<PublicProfile | null>(null);
  const [state, setState] = useState<'loading' | 'ready' | 'missing' | 'error'>('loading');
  const [tab, setTab] = useState<'posts' | 'offers'>('posts');
  const [posts, setPosts] = useState<Post[]>([]);
  const [more, setMore] = useState(false);
  const [loadingPosts, setLoadingPosts] = useState(false);
  const [editing, setEditing] = useState(false);
  const [composerOpen, setComposerOpen] = useState(false);
  const [reporting, setReporting] = useState(false);
  const [blockedOpen, setBlockedOpen] = useState(false);
  const [offers, setOffers] = useState<ProfileOffer[] | null>(null);
  const [busy, setBusy] = useState(false);
  const [coverBusy, setCoverBusy] = useState(false);
  const [photoBusy, setPhotoBusy] = useState(false);
  const coverInput = useRef<HTMLInputElement>(null);
  const photoInput = useRef<HTMLInputElement>(null);
  const main = useRef<HTMLDivElement>(null);

  // Reactions, comments, share, edit and delete: the same behaviour as on the Community Feed. A post you share lands in your own list; one you
  // delete lowers the count in the header.
  const thread = usePostThread(posts, setPosts, {
    onShared: (p) => {
      if (profile?.isMe) {
        setPosts((prev) => [p, ...prev]);
        setProfile((cur) => (cur ? { ...cur, postCount: cur.postCount + 1 } : cur));
      }
    },
    onDeleted: () => setProfile((cur) => (cur ? { ...cur, postCount: Math.max(0, cur.postCount - 1) } : cur)),
  });

  const loadPosts = useCallback(async (pid: string, before?: string) => {
    setLoadingPosts(true);
    try {
      const page = await profileApi.posts(pid, before, PAGE);
      setPosts((prev) => (before ? [...prev, ...page] : page));
      setMore(page.length === PAGE);
    } catch {
      toastError('Could not load posts', 'Please try again.');
    } finally {
      setLoadingPosts(false);
    }
  }, [toastError]);

  useEffect(() => {
    let live = true;
    setState('loading');
    setProfile(null);
    setPosts([]);
    setTab('posts');
    setOffers(null);
    profileApi.get(id)
      .then((p) => {
        if (!live) return;
        setProfile(p);
        setState('ready');
        loadPosts(p.id);
      })
      .catch((e) => live && setState(e?.response?.status === 404 ? 'missing' : 'error'));
    return () => { live = false; };
  }, [id, loadPosts]);

  const share = async () => {
    if (!profile) return;
    const url = `${window.location.origin}/community/profile/${profile.id}`;
    try {
      await navigator.clipboard.writeText(url);
      success('Link copied', 'Only signed-in AgriConnect members can open it.');
    } catch {
      toastError('Could not copy', url);
    }
  };

  const openOffers = () => {
    setTab('offers');
    if (profile && offers === null) profileApi.offers(profile.id).then(setOffers).catch(() => { setOffers([]); toastError('Could not load', 'Please try again.'); });
  };

  const showPosts = () => {
    setTab('posts');
    main.current?.scrollIntoView({ behavior: 'smooth', block: 'start' });
  };

  const toggleFollow = async () => {
    if (!profile) return;
    setBusy(true);
    try {
      setProfile(profile.isFollowing ? await profileApi.unfollow(profile.id) : await profileApi.follow(profile.id));
    } catch (e: any) {
      toastError('Could not do that', e?.response?.data?.error || 'Please try again.');
    } finally {
      setBusy(false);
    }
  };

  const toggleBlock = async () => {
    if (!profile) return;
    setBusy(true);
    try {
      if (profile.isBlocked) await profileApi.unblock(profile.id);
      else await profileApi.block(profile.id);
      setProfile(await profileApi.get(profile.id));
      success(profile.isBlocked ? 'Unblocked' : 'Blocked', profile.isBlocked ? `${profile.name} can see your profile again.` : `${profile.name} can no longer open your profile or message you.`);
    } catch (e: any) {
      toastError('Could not do that', e?.response?.data?.error || 'Please try again.');
    } finally {
      setBusy(false);
    }
  };

  const changeCover = async (file: File | undefined, remove = false) => {
    if (!profile) return;
    setCoverBusy(true);
    try {
      const url = remove ? '' : (await api.uploadImage(file as File)).url;
      setProfile(await profileApi.update({ coverUrl: url }));
    } catch (e: any) {
      toastError('Could not change the cover', e?.response?.data?.error || 'Please try again with a smaller picture.');
    } finally {
      setCoverBusy(false);
    }
  };

  const changePhoto = async (file: File) => {
    setPhotoBusy(true);
    try {
      await api.uploadPhoto(file);
      await refreshProfile(); // the round photo in the top bar
      setProfile(await profileApi.get('me'));
      success('Photo changed', 'Your new photo shows on your posts and profile.');
    } catch (e: any) {
      toastError('Could not change the photo', e?.response?.data?.error || 'Please try again with a smaller picture.');
    } finally {
      setPhotoBusy(false);
    }
  };

  if (state === 'loading') {
    return (
      <CommunityShell>
        <CommunityTabs active={id === 'me' ? 'profile' : 'other'} />
        <ProfileSkeleton />
      </CommunityShell>
    );
  }
  if (state === 'missing' || state === 'error' || !profile) {
    return (
      <CommunityShell>
        <CommunityTabs active="other" />
        <div className="pf-card" style={{ padding: 28, textAlign: 'center', maxWidth: 520, margin: '24px auto' }}>
          <h1 style={{ fontSize: 22, margin: '0 0 8px' }}>{state === 'missing' ? 'This profile is not available' : 'Could not load this profile'}</h1>
          <p className="pf-muted">{state === 'missing' ? 'It may not exist, or its owner limited who can see it.' : 'Please try again in a moment.'}</p>
          <Link to="/community" className="btn btn-primary" style={{ marginTop: 12 }}>Back to the Community Hub</Link>
        </div>
      </CommunityShell>
    );
  }

  const staff = ['lgu_staff', 'tenant_admin', 'super_admin'].includes(profile.role);
  const offersLabel = OFFERS[profile.role];

  return (
    <CommunityShell>
      <CommunityTabs active={profile.isMe ? 'profile' : 'other'} />

      <input ref={coverInput} type="file" accept="image/*" style={{ display: 'none' }} aria-hidden="true" tabIndex={-1} onChange={(e) => { const f = e.target.files?.[0]; e.target.value = ''; if (f) changeCover(f); }} />
      <input ref={photoInput} type="file" accept="image/*" style={{ display: 'none' }} aria-hidden="true" tabIndex={-1} onChange={(e) => { const f = e.target.files?.[0]; e.target.value = ''; if (f) changePhoto(f); }} />

      <ProfileHeader
        profile={profile}
        staff={staff}
        busy={busy}
        coverBusy={coverBusy}
        photoBusy={photoBusy}
        actions={{
          onEdit: () => setEditing(true),
          onPickCover: () => coverInput.current?.click(),
          onRemoveCover: () => changeCover(undefined, true),
          onPickPhoto: () => photoInput.current?.click(),
          onFollow: toggleFollow,
          // Open the conversation on the Messages page (the floating chat window is switched off, so opening it alone showed nothing).
          onMessage: async () => {
            let reason = '';
            const conv = await openChatWith(profile.id, undefined, undefined, (r) => { reason = r; });
            if (conv) navigate('/messages');
            else toastError('Could not start this chat', reason || 'Please try again.');
          },
          onShare: share,
          onBlockToggle: toggleBlock,
          onReport: () => setReporting(true),
          onSettings: () => navigate('/profile'),
          onBlockedList: () => setBlockedOpen(true),
          onShowPosts: showPosts,
        }}
      />

      <div className="pf-grid">
        <aside className="pf-side">
          {profile.isMe && !staff && <FinishProfileCard profile={profile} onEdit={() => setEditing(true)} onPickCover={() => coverInput.current?.click()} />}
          <ProfileAboutCard profile={profile} staff={staff} offersLabel={offersLabel} onEdit={() => setEditing(true)} />
        </aside>

        <div ref={main} style={{ minWidth: 0 }}>
          <div role="tablist" aria-label="Profile sections" className="pf-sections">
            <button type="button" role="tab" className="pf-section-tab" aria-selected={tab === 'posts'} onClick={() => setTab('posts')}>Posts ({profile.postCount})</button>
            {offersLabel && <button type="button" role="tab" className="pf-section-tab" aria-selected={tab === 'offers'} onClick={openOffers}>{offersLabel}</button>}
          </div>

          {tab === 'posts' && (
            <section aria-label="Posts">
              {profile.isMe && (
                <div style={{ marginBottom: 20 }}>
                  <PostComposer
                    expanded={composerOpen}
                    setExpanded={setComposerOpen}
                    onPublished={(p) => {
                      setPosts((prev) => [p, ...prev]);
                      setProfile((cur) => (cur ? { ...cur, postCount: cur.postCount + 1 } : cur));
                    }}
                  />
                </div>
              )}
              {posts.length === 0 && !loadingPosts && (
                <div className="pf-card" style={{ padding: 28, textAlign: 'center' }}>
                  <div style={{ fontSize: 32, color: '#16A34A', display: 'flex', justifyContent: 'center' }}><Icon name="seedling" /></div>
                  <p style={{ margin: '8px 0 0', fontWeight: 800 }}>{profile.isMe ? 'You have not posted anything yet' : `${profile.name} has not posted anything yet`}</p>
                  {profile.isMe && <p className="pf-muted" style={{ margin: '4px 0 0' }}>Share a farm photo, a question or some advice in the box above.</p>}
                </div>
              )}
              <div style={{ display: 'flex', flexDirection: 'column', gap: '20px' }}>
                {posts.map((p) => <PostCard key={p.id} post={p} thread={thread} />)}
              </div>
              {more && <button type="button" className="btn btn-secondary" disabled={loadingPosts} onClick={() => loadPosts(profile.id, posts[posts.length - 1]?.id)} style={{ width: '100%', marginTop: 16 }}>{loadingPosts ? 'Loading…' : 'Show more posts'}</button>}
            </section>
          )}

          {tab === 'offers' && (
            <section aria-label={offersLabel}>
              {offers === null && <p role="status">Loading…</p>}
              {offers && offers.length === 0 && (
                <div className="pf-card" style={{ padding: 24, textAlign: 'center' }}>
                  <p className="pf-muted" style={{ margin: 0 }}>{profile.isMe ? `You have no ${offersLabel?.toLowerCase()} for sale right now.` : `${profile.name} has no ${offersLabel?.toLowerCase()} for sale right now.`}</p>
                </div>
              )}
              {(offers ?? []).map((o) => (
                <article key={o.id} className="pf-card pf-offer" style={{ marginBottom: 10 }}>
                  {o.image ? <img loading="lazy" decoding="async" src={getImageUrl(o.image)} alt="" /> : <span style={{ width: 72, height: 72, borderRadius: 12, background: '#EAF6EE', display: 'inline-flex', alignItems: 'center', justifyContent: 'center', fontSize: 28, color: '#166534', flexShrink: 0 }}><Icon name={o.kind === 'crop' ? 'crop' : 'package'} /></span>}
                  <div style={{ minWidth: 0, flex: 1 }}>
                    <div style={{ fontWeight: 800, fontSize: 16, overflowWrap: 'anywhere' }}>{o.name}</div>
                    <div className="pf-muted">{o.quantity} {o.unit} available</div>
                  </div>
                  <div style={{ fontWeight: 800, color: '#16A34A', whiteSpace: 'nowrap' }}>₱{o.price.toLocaleString()} <span className="pf-muted" style={{ fontWeight: 600 }}>/ {o.unit}</span></div>
                </article>
              ))}
              {offers && offers.length > 0 && <Link to={profile.role === 'supplier' ? '/supply' : '/produce'} className="btn btn-primary" style={{ width: '100%', marginTop: 4 }}>Open the marketplace to order</Link>}
            </section>
          )}
        </div>
      </div>

      <PostModals thread={thread} />
      {reporting && <ReportModal targetId={profile.id} targetName={profile.name} onClose={() => setReporting(false)} />}
      {blockedOpen && <BlockedPeopleModal onClose={() => setBlockedOpen(false)} />}
      {editing && <EditProfileModal profile={profile} onClose={() => setEditing(false)} onSaved={setProfile} />}
    </CommunityShell>
  );
};

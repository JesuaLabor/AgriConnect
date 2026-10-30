import React, { useCallback, useEffect, useState } from 'react';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { api, getImageUrl } from '../api';
import { profileApi } from '../api/profile';
import { BlockedPeopleModal } from '../components/community/BlockedPeopleModal';
import { EditProfileModal } from '../components/community/EditProfileModal';
import { FindPeopleModal } from '../components/community/FindPeopleModal';
import { ReportModal } from '../components/community/ReportModal';
import { Icon } from '../components/Icon';
import { useChat } from '../contexts/ChatContext';
import { useToast } from '../contexts/ToastContext';
import type { Post } from '../types/community';
import { OPEN_TO_LABEL } from '../types/profile';
import type { ProfileOffer, PublicProfile } from '../types/profile';

const ROLE_LABEL: Record<string, string> = {
  farmer: 'Farmer', buyer: 'Buyer', supplier: 'Supplier', lgu_staff: 'LGU Staff', tenant_admin: 'Municipal / City Admin', super_admin: 'Platform Admin',
};
const OFFERS: Record<string, string> = { farmer: 'Crops', supplier: 'Products' };

const ago = (iso: string): string => {
  const s = Math.floor((Date.now() - new Date(iso).getTime()) / 1000);
  if (s < 60) return 'Just now';
  if (s < 3600) return `${Math.floor(s / 60)}m ago`;
  if (s < 86400) return `${Math.floor(s / 3600)}h ago`;
  if (s < 604800) return `${Math.floor(s / 86400)}d ago`;
  return new Date(iso).toLocaleDateString('en-PH', { month: 'short', day: 'numeric', year: 'numeric' });
};

const PAGE = 10;

const CSS = `
  .pf-card { background: var(--color-surface, #FFFFFF); border: 1.5px solid var(--color-border, #E2E8F0); border-radius: 18px; overflow: hidden; }
  .pf-cover { height: 190px; background:
      radial-gradient(circle at 12% 120%, rgba(255,255,255,0.18) 0 38%, transparent 39%),
      radial-gradient(circle at 88% -20%, rgba(255,255,255,0.14) 0 32%, transparent 33%),
      linear-gradient(120deg, #14532D 0%, #166534 45%, #22A559 100%); }
  .pf-body { padding: 0 24px 22px; }
  .pf-avatar { width: 132px; height: 132px; border-radius: 50%; border: 5px solid var(--color-surface, #FFFFFF); margin-top: -66px; overflow: hidden; background: #16A34A; color: #FFFFFF; display: flex; align-items: center; justify-content: center; font-size: 52px; font-weight: 800; position: relative; flex-shrink: 0; box-shadow: 0 4px 14px rgba(0,0,0,0.15); }
  .pf-avatar img { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; }
  .pf-head { display: flex; justify-content: space-between; gap: 18px; flex-wrap: wrap; margin-top: 10px; }
  .pf-name { font-size: 26px; font-weight: 800; margin: 0; color: var(--color-text, #0F172A); overflow-wrap: anywhere; }
  .pf-muted { color: var(--color-text-secondary, #64748B); font-size: 14px; }
  .pf-pill { display: inline-flex; align-items: center; gap: 4px; font-size: 12px; font-weight: 800; padding: 3px 10px; border-radius: 999px; background: #EAF6EE; color: #166534; }
  .pf-side { display: flex; align-items: center; gap: 10px; padding: 10px 14px; border: 1.5px solid var(--color-border, #E2E8F0); border-radius: 12px; align-self: flex-start; }
  .pf-actions { display: flex; gap: 10px; flex-wrap: wrap; margin-top: 16px; }
  .pf-tabs { display: flex; gap: 6px; margin: 18px 0 14px; overflow-x: auto; }
  .pf-tab { border: 1.5px solid var(--color-border, #E2E8F0); background: var(--color-surface, #FFFFFF); color: var(--color-text, #0F172A); border-radius: 999px; padding: 8px 20px; font-weight: 800; font-size: 14px; cursor: pointer; white-space: nowrap; min-height: 0; }
  .pf-tab[aria-selected="true"] { background: #166534; border-color: #166534; color: #FFFFFF; }
  .pf-post { padding: 16px 18px; margin-bottom: 12px; }
  .pf-cover-img { height: 190px; background-size: cover; background-position: center; position: relative; }
  .pf-cover-wrap { position: relative; }
  .pf-cover-actions { position: absolute; right: 12px; top: 12px; display: flex; gap: 8px; }
  .pf-open { display: inline-flex; align-items: center; gap: 6px; padding: 4px 12px; border-radius: 999px; border: 1.5px solid #22C55E; color: #166534; background: rgba(34,197,94,0.08); font-size: 13px; font-weight: 800; }
  .pf-offer { display: flex; gap: 12px; padding: 12px; align-items: center; }
  .pf-offer img { width: 72px; height: 72px; object-fit: cover; border-radius: 12px; flex-shrink: 0; background: #EAF6EE; }
  .pf-chip { display: inline-block; padding: 5px 12px; border-radius: 999px; background: #F1F5F9; font-size: 13px; font-weight: 700; margin: 0 6px 6px 0; }
  @media (max-width: 640px) {
    .pf-cover, .pf-cover-img { height: 130px; }
    .pf-body { padding: 0 16px 18px; }
    .pf-avatar { width: 104px; height: 104px; margin-top: -52px; font-size: 42px; }
    .pf-name { font-size: 22px; }
    .pf-actions > * { flex: 1 1 auto; }
  }
  [data-theme='dark'] .pf-chip { background: #1B241D; }
  [data-theme='dark'] .pf-pill { background: #14301E; color: #86EFAC; }
`;

/** A person's public profile in the Community Hub: cover, photo, who they are, and their posts. Contact and payment details never appear here. */
export const CommunityProfilePage: React.FC = () => {
  const { id = 'me' } = useParams();
  const navigate = useNavigate();
  const { success, error: toastError } = useToast();
  const { openChatWith } = useChat();
  const [profile, setProfile] = useState<PublicProfile | null>(null);
  const [state, setState] = useState<'loading' | 'ready' | 'missing' | 'error'>('loading');
  const [tab, setTab] = useState<'posts' | 'about' | 'offers'>('posts');
  const [posts, setPosts] = useState<Post[]>([]);
  const [more, setMore] = useState(false);
  const [loadingPosts, setLoadingPosts] = useState(false);
  const [editing, setEditing] = useState(false);
  const [reporting, setReporting] = useState(false);
  const [findOpen, setFindOpen] = useState(false);
  const [blockedOpen, setBlockedOpen] = useState(false);
  const [offers, setOffers] = useState<ProfileOffer[] | null>(null);
  const [busy, setBusy] = useState(false);
  const [coverBusy, setCoverBusy] = useState(false);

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

  if (state === 'loading') return <p role="status" style={{ padding: 24 }}>Loading profile…</p>;
  if (state === 'missing' || state === 'error' || !profile) {
    return (
      <div className="pf-card" style={{ padding: 28, textAlign: 'center', maxWidth: 520, margin: '24px auto' }}>
        <style>{CSS}</style>
        <h1 style={{ fontSize: 22, margin: '0 0 8px' }}>{state === 'missing' ? 'This profile is not available' : 'Could not load this profile'}</h1>
        <p className="pf-muted">{state === 'missing' ? 'It may not exist, or its owner limited who can see it.' : 'Please try again in a moment.'}</p>
        <Link to="/community" className="btn btn-primary" style={{ marginTop: 12 }}>Back to the Community Hub</Link>
      </div>
    );
  }

  const staff = ['lgu_staff', 'tenant_admin', 'super_admin'].includes(profile.role);
  const place = [profile.barangay, profile.municipality, profile.province].filter(Boolean).join(', ');
  const since = new Date(profile.memberSince).toLocaleDateString('en-PH', { month: 'long', year: 'numeric' });
  const offersLabel = OFFERS[profile.role];

  return (
    <div style={{ maxWidth: 860, margin: '0 auto' }}>
      <style>{CSS}</style>
      <article className="pf-card" aria-label={`${profile.name}'s profile`}>
        <div className="pf-cover-wrap">
          {profile.coverUrl ? <div className="pf-cover-img" role="img" aria-label="Cover picture" style={{ backgroundImage: `url("${getImageUrl(profile.coverUrl)}")` }} /> : <div className="pf-cover" aria-hidden="true" />}
          {profile.isMe && !staff && (
            <div className="pf-cover-actions">
              <label className="btn btn-secondary" style={{ padding: '6px 12px', fontSize: 13, cursor: coverBusy ? 'wait' : 'pointer', background: 'rgba(255,255,255,0.92)' }}>
                <Icon name="camera" /> {coverBusy ? 'Saving…' : 'Change cover'}
                <input type="file" accept="image/*" disabled={coverBusy} onChange={(e) => { const f = e.target.files?.[0]; e.target.value = ''; if (f) changeCover(f); }} style={{ display: 'none' }} />
              </label>
              {profile.coverUrl && <button type="button" className="btn btn-secondary" disabled={coverBusy} onClick={() => changeCover(undefined, true)} style={{ padding: '6px 12px', fontSize: 13, background: 'rgba(255,255,255,0.92)' }}>Remove</button>}
            </div>
          )}
        </div>
        <div className="pf-body">
          <div className="pf-avatar">
            <span aria-hidden="true">{profile.name.charAt(0).toUpperCase()}</span>
            {profile.photoUrl && <img src={getImageUrl(profile.photoUrl)} alt={profile.name} onError={(e) => { e.currentTarget.style.display = 'none'; }} />}
          </div>

          <div className="pf-head">
            <div style={{ minWidth: 0, flex: '1 1 320px' }}>
              <h1 className="pf-name">{profile.name}</h1>
              <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', margin: '6px 0' }}>
                <span className="pf-pill">{ROLE_LABEL[profile.role] ?? profile.role}</span>
                {profile.isVerified && <span className="badge badge-verified" style={{ fontSize: 12 }}>✓ Verified</span>}
              </div>
              {profile.position && <div style={{ fontSize: 15, fontWeight: 700 }}>{profile.position}</div>}
              {profile.headline && <div style={{ fontSize: 16, margin: '2px 0 4px' }}>{profile.headline}</div>}
              <div className="pf-muted">
                {place && <><Icon name="location" /> {place} · </>}Member since {since}
              </div>
              <div className="pf-muted" style={{ marginTop: 4 }}>
                {profile.postCount} post{profile.postCount === 1 ? '' : 's'} · {profile.followers} follower{profile.followers === 1 ? '' : 's'} · {profile.following} following
              </div>
              {profile.openTo && profile.openTo.length > 0 && (
                <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', marginTop: 8 }} aria-label="Open to">
                  {profile.openTo.map((c) => <span key={c} className="pf-open"><Icon name="approved" /> {OPEN_TO_LABEL[c] ?? c}</span>)}
                </div>
              )}
            </div>
            {profile.municipality && (
              <div className="pf-side">
                <span style={{ fontSize: 22, color: '#166534', display: 'flex' }}><Icon name="government" /></span>
                <div>
                  <div style={{ fontWeight: 800, fontSize: 14 }}>{profile.municipality}</div>
                  {profile.province && <div className="pf-muted" style={{ fontSize: 12.5 }}>{profile.province}</div>}
                </div>
              </div>
            )}
          </div>

          <div className="pf-actions">
            {profile.isMe ? (
              <>
                {!staff && <button type="button" className="btn btn-primary" onClick={() => setEditing(true)}><Icon name="edit" /> Edit profile</button>}
                <button type="button" className="btn btn-secondary" onClick={() => navigate('/profile')}><Icon name="settings" /> Account settings</button>
                <button type="button" className="btn btn-secondary" onClick={() => setBlockedOpen(true)}><Icon name="blocked" /> Blocked people</button>
              </>
            ) : (
              <>
                {!profile.isBlocked && <button type="button" className="btn btn-primary" onClick={() => openChatWith(profile.id)}><Icon name="message" /> Message</button>}
                {!profile.isBlocked && <button type="button" className="btn btn-secondary" disabled={busy} aria-pressed={profile.isFollowing} onClick={toggleFollow}><Icon name="users" /> {profile.isFollowing ? 'Following' : 'Follow'}</button>}
              </>
            )}
            <button type="button" className="btn btn-secondary" onClick={share}><Icon name="link" /> Share profile</button>
            <button type="button" className="btn btn-secondary" onClick={() => setFindOpen(true)}><Icon name="search" /> Find people</button>
            {!profile.isMe && !staff && <button type="button" className="btn btn-secondary" disabled={busy} onClick={toggleBlock}><Icon name="blocked" /> {profile.isBlocked ? 'Unblock' : 'Block'}</button>}
            {!profile.isMe && <button type="button" className="btn btn-secondary" onClick={() => setReporting(true)}><Icon name="flag" /> Report</button>}
          </div>
          {profile.isBlocked && <p role="status" className="pf-muted" style={{ margin: '12px 0 0' }}>You blocked {profile.name}. You cannot message each other and you do not see each other&apos;s posts.</p>}
        </div>
      </article>

      <div role="tablist" aria-label="Profile sections" className="pf-tabs">
        <button type="button" role="tab" className="pf-tab" aria-selected={tab === 'posts'} onClick={() => setTab('posts')}>Posts</button>
        <button type="button" role="tab" className="pf-tab" aria-selected={tab === 'about'} onClick={() => setTab('about')}>About</button>
        {offersLabel && <button type="button" role="tab" className="pf-tab" aria-selected={tab === 'offers'} onClick={openOffers}>{offersLabel}</button>}
      </div>

      {tab === 'posts' && (
        <section aria-label="Posts">
          {posts.length === 0 && !loadingPosts && (
            <div className="pf-card" style={{ padding: 24, textAlign: 'center' }}>
              <p className="pf-muted" style={{ margin: 0 }}>{profile.isMe ? 'You have not posted anything yet.' : `${profile.name} has not posted anything yet.`}</p>
              {profile.isMe && <Link to="/community" className="btn btn-primary" style={{ marginTop: 12 }}>Share an update</Link>}
            </div>
          )}
          {posts.map((p) => (
            <article key={p.id} className="pf-card pf-post">
              <div className="pf-muted" style={{ marginBottom: 6 }}>{ago(p.createdAt)} · {p.category}</div>
              {p.title && p.title !== p.body && <h2 style={{ fontSize: 17, margin: '0 0 4px' }}>{p.title}</h2>}
              {p.body && <p style={{ margin: '0 0 8px', whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{p.body}</p>}
              {p.imageUrl && <img src={getImageUrl(p.imageUrl)} alt="" style={{ width: '100%', maxHeight: 360, objectFit: 'cover', borderRadius: 12 }} />}
              {p.videoUrl && <video src={getImageUrl(p.videoUrl)} controls style={{ width: '100%', maxHeight: 360, borderRadius: 12 }} />}
              <div className="pf-muted" style={{ display: 'flex', gap: 16, marginTop: 10, alignItems: 'center' }}>
                <span>{p.totalReactions ?? 0} reaction{(p.totalReactions ?? 0) === 1 ? '' : 's'}</span>
                <span>{p.commentsCount} comment{p.commentsCount === 1 ? '' : 's'}</span>
                <Link to={`/community/posts/${p.id}`} style={{ marginLeft: 'auto', fontWeight: 700, color: '#166534' }}>Open post</Link>
              </div>
            </article>
          ))}
          {more && <button type="button" className="btn btn-secondary" disabled={loadingPosts} onClick={() => loadPosts(profile.id, posts[posts.length - 1]?.id)} style={{ width: '100%' }}>{loadingPosts ? 'Loading…' : 'Show more posts'}</button>}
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
              {o.image ? <img src={getImageUrl(o.image)} alt="" /> : <span style={{ width: 72, height: 72, borderRadius: 12, background: '#EAF6EE', display: 'inline-flex', alignItems: 'center', justifyContent: 'center', fontSize: 28, color: '#166534', flexShrink: 0 }}><Icon name={o.kind === 'crop' ? 'crop' : 'package'} /></span>}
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

      {tab === 'about' && (
        <section aria-label="About" className="pf-card" style={{ padding: 22 }}>
          {staff ? (
            <p className="pf-muted" style={{ margin: 0 }}>Staff profiles show only a name, photo, job title and municipality.</p>
          ) : (
            <>
              {profile.bio ? <p style={{ margin: '0 0 14px', whiteSpace: 'pre-wrap', overflowWrap: 'anywhere', fontSize: 16, lineHeight: 1.55 }}>{profile.bio}</p> : <p className="pf-muted" style={{ marginTop: 0 }}>{profile.isMe ? 'Tell other members about yourself: press Edit profile.' : 'Nothing written yet.'}</p>}
              {profile.crops && profile.crops.length > 0 && (
                <div>
                  <div style={{ fontWeight: 800, fontSize: 14, marginBottom: 6 }}>{offersLabel ?? 'Crops'}</div>
                  {profile.crops.map((c) => <span key={c} className="pf-chip">{c}</span>)}
                </div>
              )}
            </>
          )}
        </section>
      )}

      {reporting && <ReportModal targetId={profile.id} targetName={profile.name} onClose={() => setReporting(false)} />}
      {findOpen && <FindPeopleModal onClose={() => setFindOpen(false)} />}
      {blockedOpen && <BlockedPeopleModal onClose={() => setBlockedOpen(false)} />}
      {editing && <EditProfileModal profile={profile} onClose={() => setEditing(false)} onSaved={setProfile} />}
    </div>
  );
};

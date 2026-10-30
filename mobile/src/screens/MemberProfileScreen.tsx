import React, { useCallback, useEffect, useState } from 'react';
import { useNavigate, useParams } from 'react-router-dom';
import { communityApi, errorMessage, OPEN_TO_LABEL } from '../api/community';
import { EditProfileSheet } from '../components/community/EditProfileSheet';
import { PostCard } from '../components/community/PostCard';
import { ReportSheet } from '../components/community/ReportSheet';
import { img, Sheet } from '../components/community/Sheet';
import { useNotice } from '../components/community/useNotice';
import { Icon } from '../components/Icon';
import { Spinner } from '../components/Spinner';
import { useOffline } from '../contexts/OfflineContext';
import type { BlockedPerson, MemberProfile, Post } from '../types/app';

const ROLE: Record<string, string> = { farmer: 'Farmer', buyer: 'Buyer', supplier: 'Supplier', lgu_staff: 'LGU Staff', tenant_admin: 'Municipal / City Admin', super_admin: 'Platform Admin' };

/** A person's community profile: posts, follow, block and report; for your own, editing and the list of people you blocked. */
export const MemberProfileScreen: React.FC = () => {
  const { id = '' } = useParams();
  const navigate = useNavigate();
  const { isOnline } = useOffline();
  const notice = useNotice();
  const [profile, setProfile] = useState<MemberProfile | null>(null);
  const [posts, setPosts] = useState<Post[]>([]);
  const [more, setMore] = useState(false);
  const [state, setState] = useState<'loading' | 'ready' | 'missing'>('loading');
  const [sheet, setSheet] = useState<null | 'edit' | 'menu' | 'report' | 'blocked'>(null);
  const [blocked, setBlocked] = useState<BlockedPerson[] | null>(null);
  const [busy, setBusy] = useState(false);

  const load = useCallback(async () => {
    try {
      const p = await communityApi.profile(id);
      setProfile(p);
      const first = p.isBlocked ? [] : await communityApi.profilePosts(p.id).catch(() => [] as Post[]);
      setPosts(first);
      setMore(first.length === 10);
      setState('ready');
    } catch {
      setState('missing');
    }
  }, [id]);

  useEffect(() => { setState('loading'); load(); }, [load]);

  const showMore = async () => {
    if (!profile || posts.length === 0) return;
    const next = await communityApi.profilePosts(profile.id, posts[posts.length - 1].id).catch(() => [] as Post[]);
    setPosts((cur) => [...cur, ...next]);
    setMore(next.length === 10);
  };

  const online = (): boolean => {
    if (isOnline) return true;
    notice.show('You are offline. Connect to the internet and try again.');
    return false;
  };

  const act = async (fn: () => Promise<unknown>, done?: string) => {
    if (!online()) return;
    setBusy(true);
    try {
      await fn();
      if (done) notice.show(done);
      await load();
    } catch (e) {
      notice.show(errorMessage(e, 'That did not work. Please try again.'));
    } finally {
      setBusy(false);
      setSheet(null);
    }
  };

  const openBlocked = async () => {
    setSheet('blocked');
    setBlocked(await communityApi.blocked().catch(() => []));
  };

  const staff = profile ? ['lgu_staff', 'tenant_admin', 'super_admin'].includes(profile.role) : false;
  const place = profile ? [profile.barangay, profile.municipality, profile.province].filter(Boolean).join(', ') : '';

  return (
    <div>
      <div className="top-bar">
        <button className="back-btn" onClick={() => navigate(-1)}><span aria-hidden="true">←</span> Back</button>
        <div className="top-bar-title">Profile</div>
        <span style={{ width: 60 }} />
      </div>
      {notice.node}

      <div className="scroll-content">
        {state === 'loading' && <Spinner />}
        {state === 'missing' && (
          <div className="empty-card">
            <div className="empty-icon"><Icon name="user" /></div>
            <div className="empty-title">This profile is not available</div>
            <div className="empty-desc">It may not exist, or its owner limited who can see it.</div>
          </div>
        )}
        {state === 'ready' && profile && (
          <>
            <div className="mp-card">
              <div className="mp-cover" style={profile.coverUrl ? { backgroundImage: `url("${img(profile.coverUrl)}")` } : undefined} aria-hidden="true" />
              <div className="mp-body">
                <div className="mp-avatar">
                  <span aria-hidden="true">{profile.name.charAt(0).toUpperCase()}</span>
                  {profile.photoUrl && <img src={img(profile.photoUrl)} alt={profile.name} onError={(e) => { e.currentTarget.style.display = 'none'; }} />}
                </div>
                <h1 className="mp-name">{profile.name}</h1>
                <div className="mp-pills">
                  <span className="mp-pill">{ROLE[profile.role] ?? profile.role}</span>
                  {profile.isVerified && <span className="mp-pill"><Icon name="approved" /> Verified</span>}
                </div>
                {profile.position && <div className="mp-line" style={{ fontWeight: 700 }}>{profile.position}</div>}
                {profile.headline && <div className="mp-line">{profile.headline}</div>}
                <div className="mp-muted">{place && <><Icon name="location" /> {place} · </>}Member since {new Date(profile.memberSince).toLocaleDateString('en-PH', { month: 'long', year: 'numeric' })}</div>
                <div className="mp-muted">{profile.postCount} posts · {profile.followers} followers · {profile.following} following</div>
                {profile.openTo && profile.openTo.length > 0 && (
                  <div className="mp-pills" style={{ marginTop: 8 }}>
                    {profile.openTo.map((c) => <span key={c} className="mp-open"><Icon name="approved" /> {OPEN_TO_LABEL[c] ?? c}</span>)}
                  </div>
                )}
                <div className="profile-actions">
                  {profile.isMe ? (
                    !staff && <button className="btn btn-primary" type="button" onClick={() => online() && setSheet('edit')}><Icon name="edit" /> Edit profile</button>
                  ) : profile.isBlocked ? (
                    <button className="btn btn-primary" type="button" disabled={busy} onClick={() => act(() => communityApi.unblock(profile.id), `${profile.name} is unblocked.`)}>Unblock</button>
                  ) : (
                    <button className="btn btn-primary" type="button" disabled={busy} aria-pressed={!!profile.isFollowing}
                      onClick={() => act(() => (profile.isFollowing ? communityApi.unfollow(profile.id) : communityApi.follow(profile.id)))}>
                      {profile.isFollowing ? 'Following' : 'Follow'}
                    </button>
                  )}
                  <button className="btn btn-secondary" type="button" aria-label="More options" onClick={() => setSheet('menu')}>More</button>
                </div>
              </div>
            </div>

            {profile.isBlocked ? (
              <div className="empty-card"><div className="empty-title">You blocked {profile.name}</div><div className="empty-desc">You will not see each other's posts or messages.</div></div>
            ) : (
              <>
                {!staff && (profile.bio || (profile.crops && profile.crops.length > 0)) && (
                  <div className="mp-card" style={{ padding: 16 }}>
                    <div className="mp-section">About</div>
                    {profile.bio && <p style={{ margin: '0 0 10px', whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{profile.bio}</p>}
                    {(profile.crops ?? []).map((c) => <span key={c} className="mp-chip">{c}</span>)}
                  </div>
                )}
                <div className="mp-section" style={{ margin: '14px 4px 8px' }}>Posts</div>
                {posts.length === 0 && <div className="mp-muted" style={{ padding: '0 4px' }}>No posts yet.</div>}
                {posts.map((p) => (
                  <PostCard key={p.id} post={p} onChange={(np) => setPosts((cur) => cur.map((x) => (x.id === np.id ? { ...x, ...np } : x)))}
                    onRemove={(pid) => { setPosts((cur) => cur.filter((x) => x.id !== pid)); load(); }} onNotice={notice.show} onGone={() => navigate(-1)} />
                ))}
                {more && <button className="btn btn-secondary" type="button" onClick={showMore}>Show more posts</button>}
              </>
            )}
          </>
        )}
      </div>

      {sheet === 'edit' && profile && <EditProfileSheet profile={profile} onClose={() => setSheet(null)} onSaved={() => { load(); notice.show('Profile saved.'); }} />}
      {sheet === 'report' && profile && <ReportSheet targetId={profile.id} targetName={profile.name} onClose={() => setSheet(null)} onDone={(m) => { setSheet(null); notice.show(m); }} />}
      {sheet === 'menu' && profile && (
        <Sheet title="More" onClose={() => setSheet(null)}>
          <div className="menu-list">
            {profile.isMe ? (
              <button type="button" className="btn btn-secondary" onClick={openBlocked}><Icon name="blocked" /> People I blocked</button>
            ) : (
              <>
                {!profile.isBlocked && <button type="button" className="btn btn-secondary" disabled={busy} onClick={() => act(() => communityApi.block(profile.id), `${profile.name} is blocked.`)}><Icon name="blocked" /> Block {profile.name}</button>}
                <button type="button" className="btn btn-secondary" onClick={() => online() && setSheet('report')}><Icon name="flag" /> Report {profile.name}</button>
              </>
            )}
          </div>
        </Sheet>
      )}
      {sheet === 'blocked' && (
        <Sheet title="People I blocked" onClose={() => setSheet(null)}>
          {blocked === null ? <Spinner /> : blocked.length === 0 ? <div className="mp-muted">You have not blocked anyone.</div> : blocked.map((b) => (
            <div key={b.id} className="blocked-row">
              <span>{b.name}</span>
              <button type="button" className="btn btn-secondary" onClick={async () => { await communityApi.unblock(b.id).catch(() => undefined); setBlocked((cur) => (cur ?? []).filter((x) => x.id !== b.id)); }}>Unblock</button>
            </div>
          ))}
        </Sheet>
      )}
    </div>
  );
};

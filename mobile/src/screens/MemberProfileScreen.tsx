import React, { useEffect, useState } from 'react';
import { useNavigate, useParams } from 'react-router-dom';
import { api } from '../api';
import type { MemberProfile, Post } from '../types/app';
import { Spinner } from '../components/Spinner';
import { Icon } from '../components/Icon';

const OPEN_TO: Record<string, string> = {
  selling_produce: 'Selling produce',
  buying_supplies: 'Buying farm supplies',
  buying_produce: 'Looking to buy produce',
  selling_supplies: 'Selling supplies',
};
const ROLE: Record<string, string> = { farmer: 'Farmer', buyer: 'Buyer', supplier: 'Supplier', lgu_staff: 'LGU Staff', tenant_admin: 'Municipal / City Admin', super_admin: 'Platform Admin' };
const API_URL = import.meta.env.VITE_API_URL || '';
const img = (p?: string) => (!p ? '' : p.startsWith('http') || p.startsWith('data:') ? p : `${API_URL}${p}`);

/** A member's profile, read-only (editing, following, blocking and reporting are on the web app). */
export const MemberProfileScreen: React.FC = () => {
  const { id = '' } = useParams();
  const navigate = useNavigate();
  const [profile, setProfile] = useState<MemberProfile | null>(null);
  const [posts, setPosts] = useState<Post[]>([]);
  const [more, setMore] = useState(false);
  const [state, setState] = useState<'loading' | 'ready' | 'missing'>('loading');

  useEffect(() => {
    let live = true;
    setState('loading');
    api.getMemberProfile(id)
      .then(async (p) => {
        if (!live) return;
        setProfile(p);
        const first = await api.listMemberPosts(p.id).catch(() => [] as Post[]);
        if (!live) return;
        setPosts(first);
        setMore(first.length === 10);
        setState('ready');
      })
      .catch(() => live && setState('missing'));
    return () => { live = false; };
  }, [id]);

  const showMore = async () => {
    if (!profile || posts.length === 0) return;
    const next = await api.listMemberPosts(profile.id, posts[posts.length - 1].id).catch(() => [] as Post[]);
    setPosts((cur) => [...cur, ...next]);
    setMore(next.length === 10);
  };

  const staff = profile ? ['lgu_staff', 'tenant_admin', 'super_admin'].includes(profile.role) : false;
  const place = profile ? [profile.barangay, profile.municipality, profile.province].filter(Boolean).join(', ') : '';

  return (
    <div>
      <div className="top-bar">
        <button className="back-btn" onClick={() => navigate(-1)}><span>←</span> Back</button>
        <div className="top-bar-title">Profile</div>
        <span style={{ width: 60 }} />
      </div>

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
                    {profile.openTo.map((c) => <span key={c} className="mp-open"><Icon name="approved" /> {OPEN_TO[c] ?? c}</span>)}
                  </div>
                )}
              </div>
            </div>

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
              <div key={p.id} className="community-card">
                <div className="mp-muted" style={{ marginBottom: 4 }}>{new Date(p.createdAt).toLocaleDateString('en-PH', { month: 'short', day: 'numeric' })} · {p.category.replace('_', ' ')}</div>
                {p.title && p.title !== p.body && <div className="post-title">{p.title}</div>}
                <div className="post-body">{p.body}</div>
                {p.imageUrl && <img src={img(p.imageUrl)} alt="" style={{ width: '100%', borderRadius: 12, marginTop: 8 }} />}
              </div>
            ))}
            {more && <button className="btn-action" style={{ width: '100%', margin: '8px 0' }} onClick={showMore}>Show more posts</button>}
          </>
        )}
      </div>
    </div>
  );
};

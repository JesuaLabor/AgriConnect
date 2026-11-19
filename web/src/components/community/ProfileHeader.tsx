import React from 'react';
import { getImageUrl } from '../../api';
import type { PublicProfile } from '../../types/profile';
import { Icon } from '../Icon';
import { PresenceDot } from '../PresenceDot';
import { MoreMenu } from './MoreMenu';
import type { MenuEntry } from './MoreMenu';

const ROLE_LABEL: Record<string, string> = {
  farmer: 'Farmer', buyer: 'Buyer', supplier: 'Supplier', lgu_staff: 'LGU Staff', tenant_admin: 'Municipal / City Admin', super_admin: 'Platform Admin',
};

export interface ProfileHeaderActions {
  onEdit: () => void;
  onPickCover: () => void;
  onRemoveCover: () => void;
  onPickPhoto: () => void;
  onFollow: () => void;
  onMessage: () => void;
  onShare: () => void;
  onBlockToggle: () => void;
  onReport: () => void;
  onSettings: () => void;
  onBlockedList: () => void;
  onShowPosts: () => void;
}

/**
 * The top of a profile: cover, photo, who the person is, their numbers and the actions. One primary button (Edit profile on your own page,
 * Message on someone else's); everything else is in the "More" menu. The cover and photo are changed in place by their owner.
 */
export const ProfileHeader: React.FC<{
  profile: PublicProfile;
  staff: boolean;
  busy: boolean;
  coverBusy: boolean;
  photoBusy: boolean;
  actions: ProfileHeaderActions;
}> = ({ profile, staff, busy, coverBusy, photoBusy, actions }) => {
  const canEditLook = profile.isMe && !staff;
  const place = [profile.barangay, profile.municipality, profile.province].filter(Boolean).join(', ');
  const since = new Date(profile.memberSince).toLocaleDateString('en-PH', { month: 'long', year: 'numeric' });

  const coverEntries: MenuEntry[] = [
    { key: 'upload', label: 'Upload a picture', icon: 'camera', onSelect: actions.onPickCover },
    ...(profile.coverUrl ? [{ key: 'remove', label: 'Remove the picture', icon: 'trash' as const, danger: true, onSelect: actions.onRemoveCover }] : []),
  ];

  const moreEntries: MenuEntry[] = profile.isMe
    ? [
        { key: 'share', label: 'Share profile', icon: 'link', onSelect: actions.onShare },
        { key: 'settings', label: 'Account settings', icon: 'settings', onSelect: actions.onSettings },
        { key: 'blocked', label: 'Blocked people', icon: 'blocked', onSelect: actions.onBlockedList },
      ]
    : [
        { key: 'share', label: 'Share profile', icon: 'link', onSelect: actions.onShare },
        ...(!staff ? [{ key: 'block', label: profile.isBlocked ? 'Unblock' : 'Block', icon: 'blocked' as const, onSelect: actions.onBlockToggle }] : []),
        { key: 'report', label: 'Report', icon: 'flag', danger: true, onSelect: actions.onReport },
      ];

  return (
    <article className="pf-card" aria-label={`${profile.name}'s profile`}>
      <div
        className={`pf-cover${profile.coverUrl ? ' has-image' : ''}`}
        style={profile.coverUrl ? { backgroundImage: `url("${getImageUrl(profile.coverUrl)}")` } : undefined}
      >
        {profile.coverUrl && <div role="img" aria-label="Cover picture" style={{ position: 'absolute', inset: 0 }} />}
        {canEditLook && (
          <div className="pf-cover-actions">
            <MoreMenu
              entries={coverEntries}
              trigger={{ label: 'Change cover picture', className: 'pf-round-btn', content: <Icon name="camera" />, disabled: coverBusy }}
            />
          </div>
        )}
      </div>

      <div className="pf-head-wrap">
        <div className="pf-avatar-wrap">
          <div className="pf-avatar">
            <span aria-hidden="true">{profile.name.charAt(0).toUpperCase()}</span>
            {profile.photoUrl && <img loading="lazy" decoding="async" src={getImageUrl(profile.photoUrl)} alt={profile.name} onError={(e) => { e.currentTarget.style.display = 'none'; }} />}
          </div>
          <PresenceDot userId={profile.id} size={16} offset={10} />
          {canEditLook && (
            <button type="button" className="pf-round-btn pf-avatar-badge" aria-label="Change profile photo" disabled={photoBusy} onClick={actions.onPickPhoto}>
              <Icon name="camera" />
            </button>
          )}
        </div>

        <div className="pf-head">
          <div className="pf-id">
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
            <div className="pf-stats" aria-label="Numbers">
              <button type="button" className="pf-stat pf-stat-btn" onClick={actions.onShowPosts}>
                <strong>{profile.postCount}</strong>{profile.postCount === 1 ? 'post' : 'posts'}
              </button>
              <div className="pf-stat"><strong>{profile.followers}</strong>{profile.followers === 1 ? 'follower' : 'followers'}</div>
              <div className="pf-stat"><strong>{profile.following}</strong>following</div>
            </div>
          </div>

          <div className="pf-actions">
            {profile.isMe ? (
              !staff && <button type="button" className="btn btn-primary" onClick={actions.onEdit}><Icon name="edit" /> Edit profile</button>
            ) : (
              !profile.isBlocked && (
                <>
                  <button type="button" className="btn btn-primary" onClick={actions.onMessage}><Icon name="message" /> Message</button>
                  <button type="button" className="btn btn-secondary" disabled={busy} aria-pressed={profile.isFollowing} onClick={actions.onFollow}><Icon name="users" /> {profile.isFollowing ? 'Following' : 'Follow'}</button>
                </>
              )
            )}
            <MoreMenu entries={moreEntries} trigger={{ label: 'More', className: 'btn btn-secondary', content: <>More <Icon name="down" /></> }} />
          </div>
        </div>
        {profile.isBlocked && <p role="status" className="pf-muted" style={{ margin: '12px 0 0' }}>You blocked {profile.name}. You cannot message each other and you do not see each other&apos;s posts.</p>}
      </div>
    </article>
  );
};


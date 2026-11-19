import React from 'react';
import { useNavigate } from 'react-router-dom';
import { getImageUrl } from '../../api';
import { useAuth } from '../../contexts/AuthContext';
import type { Post } from '../../types/community';
import { isLguRole } from '../../utils/roles';
import { Icon } from '../Icon';
import { PresenceDot } from '../PresenceDot';
import { RoleIcon } from '../RoleIcon';
import { formatTimeAgo, getCategoryLabel, getRoleBadge } from './postHelpers';
import { ReactionBadgeList, ReactionPicker } from './ReactionPicker';
import type { PostThread } from './usePostThread';
import { UserLink } from './UserLink';
import { VideoPlayer } from './VideoPlayer';

/** One post of the community feed (also used on profile pages): author, text, media, reactions, comments, share, and edit and delete for the author. */
export const PostCard: React.FC<{ post: Post; thread: PostThread }> = ({ post, thread }) => {
  const navigate = useNavigate();
  const { user } = useAuth();
  const {
    showInlineCommentsList, inlineCommentInputs, setInlineCommentInputs, submittingComment, inlineComments, loadingInlineComments,
    activeCommentPostId, setActiveReactionModalPost, postMenuOpen, setPostMenuOpen,
    handleOpenEdit, handleDeletePost, handleReact, handleShare, handleClickExistingComments, handleClickCommentButton, handleInlineCommentSubmit,
  } = thread;
  const rBadge = getRoleBadge(post.authorRole);
  const isLGU = isLguRole(post.authorRole);
  const isCommentOpen = activeCommentPostId === post.id;

  return (
      <div
        className="feed-post-card"
        role="article"
        aria-label={`Post by ${post.authorName}`}
        style={{
          borderLeft: isLGU ? '6px solid #0D9488' : '4px solid #16a34a',
        }}
      >
        {/* Author Header */}
        <div
          style={{
            display: 'flex',
            justifyContent: 'space-between',
            alignItems: 'center',
            marginBottom: '14px',
            flexWrap: 'wrap',
            gap: '10px',
          }}
        >
          <div style={{ display: 'flex', alignItems: 'center', gap: '12px' }}>
            <UserLink userId={post.authorId} label={post.authorName} style={{ display: 'block', flexShrink: 0, position: 'relative' }}>
            <div
              style={{
                width: '44px',
                height: '44px',
                borderRadius: '50%',
                overflow: 'hidden',
                backgroundColor: isLGU ? '#0D9488' : '#16a34a',
                color: '#FFFFFF',
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'center',
                fontWeight: 800,
                fontSize: '17px',
                position: 'relative',
                flexShrink: 0,
              }}
            >
              <span>{post.authorName ? post.authorName.charAt(0).toUpperCase() : 'U'}</span>
              {post.authorPhotoUrl && (
                <img loading="lazy" decoding="async"
                  src={getImageUrl(post.authorPhotoUrl)}
                  alt={post.authorName}
                  onError={(e) => {
                    e.currentTarget.style.display = 'none';
                  }}
                  style={{
                    position: 'absolute',
                    top: 0,
                    left: 0,
                    width: '100%',
                    height: '100%',
                    objectFit: 'cover',
                  }}
                />
              )}
            </div>
            <PresenceDot userId={post.authorId} />
            </UserLink>

            <div style={{ minWidth: 0 }}>
              <div style={{ display: 'flex', alignItems: 'center', gap: '2px 8px', flexWrap: 'wrap', marginBottom: '2px' }}>
                <UserLink userId={post.authorId} label={post.authorName} style={{ display: 'flex', alignItems: 'center', lineHeight: 1.3 }}>
                <span style={{ fontSize: '16px', fontWeight: 800, color: '#0F172A' }}>
                  {post.authorName}
                </span>
                </UserLink>
                <span
                  style={{
                    fontSize: '11px',
                    fontWeight: 800,
                    color: rBadge.color,
                    backgroundColor: rBadge.bg,
                    padding: '2px 8px',
                    borderRadius: '10px',
                  }}
                >
                  {rBadge.label}
                </span>
                {post.authorPosition && <span style={{ fontSize: '12px', fontWeight: 600, color: '#475569' }}>{post.authorPosition}</span>}
              </div>
              <div style={{ fontSize: '12px', color: '#64748B', display: 'flex', alignItems: 'center', gap: '6px' }}>
                <span>{formatTimeAgo(post.createdAt)}</span>
                <span>•</span>
                <span
                  style={{
                    color: '#0E4A27',
                    fontWeight: 700,
                  }}
                >
                  {getCategoryLabel(post.category)}
                </span>
              </div>
            </div>
          </div>

          {/* ⋯ Kebab menu — only for the post author */}
          {user && post.authorId === user.id && (
            <div style={{ position: 'relative' }}>
              <button
                onClick={(e) => {
                  e.stopPropagation();
                  setPostMenuOpen(postMenuOpen === post.id ? null : post.id);
                }}
                title="Post options"
                aria-label="Post options"
                aria-haspopup="menu"
                aria-expanded={postMenuOpen === post.id}
                style={{
                  background: 'none', border: 'none', cursor: 'pointer',
                  fontSize: '22px', color: '#94A3B8', lineHeight: 1,
                  padding: '4px 8px', borderRadius: '8px',
                  transition: 'background 0.15s ease',
                }}
                onMouseEnter={(e) => { e.currentTarget.style.background = '#F1F5F9'; }}
                onMouseLeave={(e) => { e.currentTarget.style.background = 'none'; }}
              >
                ⋯
              </button>
              {postMenuOpen === post.id && (
                <div
                  style={{
                    position: 'absolute', top: '100%', right: 0, zIndex: 50,
                    background: '#FFFFFF', borderRadius: '14px',
                    boxShadow: '0 8px 30px rgba(0,0,0,0.14)',
                    border: '1px solid #E2E8F0',
                    minWidth: '160px', overflow: 'hidden', marginTop: '4px',
                  }}
                >
                  <button
                    onClick={(e) => { e.stopPropagation(); handleOpenEdit(post); }}
                    style={{
                      display: 'flex', alignItems: 'center', gap: '10px',
                      width: '100%', padding: '12px 16px', border: 'none',
                      background: 'none', textAlign: 'left', cursor: 'pointer',
                      fontSize: '14px', color: '#15803D', fontWeight: 700,
                      transition: 'background 0.12s ease',
                    }}
                    onMouseEnter={(e) => { e.currentTarget.style.background = '#F0FDF4'; }}
                    onMouseLeave={(e) => { e.currentTarget.style.background = 'none'; }}
                  >
                    <Icon name="edit" /> Edit Post
                  </button>
                  <div style={{ height: '1px', background: '#F1F5F9', margin: '0 12px' }} />
                  <button
                    onClick={(e) => { e.stopPropagation(); handleDeletePost(post.id); }}
                    style={{
                      display: 'flex', alignItems: 'center', gap: '10px',
                      width: '100%', padding: '12px 16px', border: 'none',
                      background: 'none', textAlign: 'left', cursor: 'pointer',
                      fontSize: '14px', color: '#BE123C', fontWeight: 700,
                      transition: 'background 0.12s ease',
                    }}
                    onMouseEnter={(e) => { e.currentTarget.style.background = '#FFF1F2'; }}
                    onMouseLeave={(e) => { e.currentTarget.style.background = 'none'; }}
                  >
                    <Icon name="trash" /> Delete Post
                  </button>
                </div>
              )}
            </div>
          )}
        </div>

        {/* Post Title (if custom title provided and differs from short body) */}
        {post.title && post.title !== post.body && !post.title.startsWith('Shared a') && (
          <h2
            onClick={() => navigate(`/community/posts/${post.id}`)}
            style={{
              fontSize: '19px',
              fontWeight: 800,
              color: '#0E4A27',
              marginBottom: '8px',
              lineHeight: 1.35,
              cursor: 'pointer',
            }}
          >
            {post.title}
          </h2>
        )}

        {/* Post Text Description */}
        {post.body && (
          <p
            style={{
              fontSize: '15px',
              color: '#334155',
              lineHeight: 1.6,
              marginBottom: '16px',
              whiteSpace: 'pre-wrap',
            }}
          >
            {post.body}
          </p>
        )}

        {/* Video Player Media Rendering */}
        {post.videoUrl && (
          <div style={{ marginBottom: '16px' }}>
            <VideoPlayer src={post.videoUrl} />
          </div>
        )}

        {/* Image Media Rendering */}
        {!post.videoUrl && post.imageUrl && (
          <div
            onClick={() => navigate(`/community/posts/${post.id}`)}
            style={{
              marginBottom: '16px',
              borderRadius: '16px',
              overflow: 'hidden',
              cursor: 'pointer',
              background: '#000000',
            }}
          >
            <img loading="lazy" decoding="async"
              src={getImageUrl(post.imageUrl)}
              alt={post.title || 'Post attachment'}
              style={{
                width: '100%',
                maxHeight: '520px',
                objectFit: 'contain',
                display: 'block',
                margin: '0 auto',
              }}
            />
          </div>
        )}

        {/* Embedded Quoted Post (if this is a repost) */}
        {post.sharedPost && (
          <div
            onClick={() => navigate(`/community/posts/${post.sharedPost?.id}`)}
            style={{
              marginBottom: '16px',
              border: '1.5px solid #E2E8F0',
              borderRadius: '16px',
              padding: '16px',
              backgroundColor: '#F8FAFC',
              cursor: 'pointer',
              transition: 'border-color 0.15s ease',
            }}
            onMouseEnter={(e) => { e.currentTarget.style.borderColor = '#16A34A'; }}
            onMouseLeave={(e) => { e.currentTarget.style.borderColor = '#E2E8F0'; }}
          >
            <div style={{ display: 'flex', alignItems: 'center', gap: '10px', marginBottom: '10px' }}>
              <UserLink userId={post.sharedPost.authorId} label={post.sharedPost.authorName} style={{ display: 'block', flexShrink: 0 }}>
              <div
                style={{
                  width: '34px',
                  height: '34px',
                  borderRadius: '50%',
                  overflow: 'hidden',
                  backgroundColor: '#0E4A27',
                  color: '#FFFFFF',
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'center',
                  fontWeight: 800,
                  fontSize: '13px',
                  flexShrink: 0,
                  position: 'relative',
                }}
              >
                <span>{post.sharedPost.authorName ? post.sharedPost.authorName.charAt(0).toUpperCase() : 'U'}</span>
                {post.sharedPost.authorPhotoUrl && (
                  <img loading="lazy" decoding="async"
                    src={getImageUrl(post.sharedPost.authorPhotoUrl)}
                    alt={post.sharedPost.authorName}
                    onError={(e) => { e.currentTarget.style.display = 'none'; }}
                    style={{ position: 'absolute', top: 0, left: 0, width: '100%', height: '100%', objectFit: 'cover' }}
                  />
                )}
              </div>
              </UserLink>
              <div>
                <div style={{ display: 'flex', alignItems: 'center', gap: '6px' }}>
                  <UserLink userId={post.sharedPost.authorId} label={post.sharedPost.authorName}>
                  <span style={{ fontSize: '13px', fontWeight: 800, color: '#0F172A' }}>
                    {post.sharedPost.authorName}
                  </span>
                  </UserLink>
                  <span
                    style={{
                      fontSize: '10px',
                      fontWeight: 800,
                      color: getRoleBadge(post.sharedPost.authorRole).color,
                      backgroundColor: getRoleBadge(post.sharedPost.authorRole).bg,
                      padding: '1px 6px',
                      borderRadius: '8px',
                    }}
                  >
                    {getRoleBadge(post.sharedPost.authorRole).label}
                  </span>
                </div>
                <span style={{ fontSize: '11px', color: '#64748B' }}>
                  {formatTimeAgo(post.sharedPost.createdAt)}
                </span>
              </div>
            </div>

            {post.sharedPost.title && post.sharedPost.title !== post.sharedPost.body && !post.sharedPost.title.startsWith('Shared a') && (
              <h4 style={{ margin: '0 0 6px 0', fontSize: '15px', fontWeight: 800, color: '#0E4A27' }}>
                {post.sharedPost.title}
              </h4>
            )}

            {post.sharedPost.body && (
              <p style={{ margin: 0, fontSize: '13px', color: '#334155', lineHeight: 1.5, whiteSpace: 'pre-wrap' }}>
                {post.sharedPost.body}
              </p>
            )}

            {post.sharedPost.videoUrl && (
              <div style={{ marginTop: '10px' }} onClick={(e) => e.stopPropagation()}>
                <VideoPlayer src={post.sharedPost.videoUrl} />
              </div>
            )}

            {!post.sharedPost.videoUrl && post.sharedPost.imageUrl && (
              <div style={{ marginTop: '10px', borderRadius: '12px', overflow: 'hidden', maxHeight: '350px', background: '#000' }}>
                <img loading="lazy" decoding="async"
                  src={getImageUrl(post.sharedPost.imageUrl)}
                  alt={post.sharedPost.title || 'Attached media'}
                  style={{ width: '100%', maxHeight: '350px', objectFit: 'contain', display: 'block', margin: '0 auto' }}
                />
              </div>
            )}
          </div>
        )}

        {/* LinkedIn-Style Reaction Counts & Comment Metrics Bar */}
        <div
          style={{
            display: 'flex',
            justifyContent: 'space-between',
            alignItems: 'center',
            padding: '10px 4px 12px 4px',
            borderBottom: '1px solid #F1F5F9',
            fontSize: '13px',
            color: '#64748B',
          }}
        >
          <div>
            <ReactionBadgeList
              reactionCounts={post.reactionCounts}
              totalReactions={post.totalReactions || post.upvotes || 0}
              onClick={() => setActiveReactionModalPost(post)}
            />
          </div>

          <div style={{ display: 'flex', gap: '14px' }}>
            <span
              onClick={() => handleClickExistingComments(post.id)}
              style={{ cursor: 'pointer', fontWeight: 600 }}
              className="hover:underline"
              title="View existing comments"
            >
              {post.commentsCount || 0} {post.commentsCount === 1 ? 'comment' : 'comments'}
            </span>
          </div>
        </div>

        {/* Interactive Action Bar: LinkedIn Multi-Reaction + Comment + Share */}
        <div className="post-action-bar">
          {/* LinkedIn Multi-Reaction Picker */}
          <ReactionPicker
            myReaction={post.myReaction}
            totalReactions={post.totalReactions}
            reactionCounts={post.reactionCounts}
            onReact={(r) => handleReact(post.id, r)}
          />

          {/* Comment Button (Opens input-only composer: Image 2) */}
          <button
            type="button"
            onClick={() => handleClickCommentButton(post.id)}
            className={`post-action-btn ${isCommentOpen && !showInlineCommentsList[post.id] ? 'active-like' : ''}`}
          >
            <svg width="20" height="20" fill="none" stroke="currentColor" viewBox="0 0 24 24" style={{ flexShrink: 0 }}>
              <path
                strokeLinecap="round"
                strokeLinejoin="round"
                strokeWidth={1.8}
                d="M8 12h.01M12 12h.01M16 12h.01M21 12c0 4.418-4.03 8-9 8a9.863 9.863 0 01-4.255-.949L3 20l1.395-3.72C3.512 15.042 3 13.574 3 12c0-4.418 4.03-8 9-8s9 3.582 9 8z"
              />
            </svg>
            <span>Comment</span>
          </button>

          {/* Share Button */}
          <button
            type="button"
            onClick={(e) => handleShare(e, post)}
            className="post-action-btn"
          >
            <svg width="20" height="20" fill="none" stroke="currentColor" viewBox="0 0 24 24" style={{ flexShrink: 0 }}>
              <path
                strokeLinecap="round"
                strokeLinejoin="round"
                strokeWidth={1.8}
                d="M8.684 13.342C8.886 12.938 9 12.482 9 12c0-.482-.114-.938-.316-1.342m0 2.684a3 3 0 110-2.684m0 2.684l6.632 3.316m-6.632-6l6.632-3.316m0 0a3 3 0 105.367-2.684 3 3 0 00-5.367 2.684zm0 9.316a3 3 0 105.368 2.684 3 3 0 00-5.368-2.684z"
              />
            </svg>
            <span>Share</span>
          </button>
        </div>

        {/* Inline Comment Thread & Input Box (Facebook-style) */}
        {isCommentOpen && (
          <div
            style={{
              marginTop: '14px',
              paddingTop: '14px',
              borderTop: '1px solid #F1F5F9',
            }}
          >
            {/* Inline Comments from Others: ONLY displayed if user clicked existing comments (Image 1) */}
            {showInlineCommentsList[post.id] && (
              loadingInlineComments[post.id] ? (
                <div style={{ padding: '12px 0', textAlign: 'center', color: '#64748B', fontSize: '13px' }}>
                  Loading comments...
                </div>
              ) : inlineComments[post.id] && inlineComments[post.id].length > 0 ? (
                <div style={{ display: 'flex', flexDirection: 'column', gap: '10px', marginBottom: '14px' }}>
                  {inlineComments[post.id].map((c) => {
                    const cBadge = getRoleBadge(c.authorRole);
                    return (
                      <div key={c.id} style={{ display: 'flex', gap: '10px', alignItems: 'flex-start' }}>
                        <UserLink userId={c.authorId} label={c.authorName} style={{ display: 'block', flexShrink: 0, position: 'relative' }}>
                        <div
                          style={{
                            width: '34px',
                            height: '34px',
                            borderRadius: '50%',
                            overflow: 'hidden',
                            backgroundColor: isLguRole(c.authorRole) ? '#0D9488' : '#0E4A27',
                            color: '#FFFFFF',
                            display: 'flex',
                            alignItems: 'center',
                            justifyContent: 'center',
                            fontWeight: 800,
                            fontSize: '13px',
                            flexShrink: 0,
                            position: 'relative',
                          }}
                        >
                          <span>{c.authorName ? c.authorName.charAt(0).toUpperCase() : 'U'}</span>
                          {c.authorPhotoUrl && (
                            <img loading="lazy" decoding="async"
                              src={getImageUrl(c.authorPhotoUrl)}
                              alt={c.authorName}
                              onError={(e) => {
                                e.currentTarget.style.display = 'none';
                              }}
                              style={{
                                position: 'absolute',
                                top: 0,
                                left: 0,
                                width: '100%',
                                height: '100%',
                                objectFit: 'cover',
                              }}
                            />
                          )}
                        </div>
                        <PresenceDot userId={c.authorId} size={8} />
                        </UserLink>
                        <div
                          style={{
                            flex: 1,
                            backgroundColor: '#F1F5F9',
                            borderRadius: '16px',
                            padding: '8px 14px',
                          }}
                        >
                          <div style={{ display: 'flex', alignItems: 'center', gap: '6px', marginBottom: '3px', flexWrap: 'wrap' }}>
                            <UserLink userId={c.authorId} label={c.authorName}>
                            <span style={{ fontSize: '13px', fontWeight: 800, color: '#0F172A' }}>
                              {c.authorName}
                            </span>
                            </UserLink>
                            <span
                              style={{
                                fontSize: '10px',
                                fontWeight: 800,
                                color: cBadge.color,
                                backgroundColor: cBadge.bg,
                                padding: '1px 6px',
                                borderRadius: '8px',
                              }}
                            >
                              {cBadge.label}
                            </span>
                            <span style={{ fontSize: '11px', color: '#94A3B8', marginLeft: 'auto' }}>
                              {formatTimeAgo(c.createdAt)}
                            </span>
                          </div>
                          <p style={{ margin: 0, fontSize: '13px', color: '#334155', whiteSpace: 'pre-wrap' }}>
                            {c.body}
                          </p>
                        </div>
                      </div>
                    );
                  })}
                </div>
              ) : (
                <div style={{ padding: '8px 0 14px 0', textAlign: 'center', color: '#94A3B8', fontSize: '13px' }}>
                  No comments yet. Be the first to share your thoughts!
                </div>
              )
            )}

            {/* Comment Input Composer (Image 2 portion) */}
            <div style={{ display: 'flex', gap: '10px', alignItems: 'center', marginBottom: 0 }}>
              <div
                style={{
                  width: '36px',
                  height: '36px',
                  borderRadius: '50%',
                  overflow: 'hidden',
                  backgroundColor: '#0E4A27',
                  color: '#FFFFFF',
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'center',
                  fontWeight: 800,
                  fontSize: '14px',
                  flexShrink: 0,
                  position: 'relative',
                }}
              >
                <span>{user?.firstName ? user.firstName.charAt(0).toUpperCase() : <RoleIcon role={user?.role} size={36} fallback={<Icon name="farmer" />} />}</span>
                {user?.photoUrl && (
                  <img loading="lazy" decoding="async"
                    src={getImageUrl(user.photoUrl)}
                    alt={user.firstName}
                    onError={(e) => {
                      e.currentTarget.style.display = 'none';
                    }}
                    style={{
                      position: 'absolute',
                      top: 0,
                      left: 0,
                      width: '100%',
                      height: '100%',
                      objectFit: 'cover',
                    }}
                  />
                )}
              </div>

              <div style={{ flex: 1, display: 'flex', gap: '8px' }}>
                <input
                  id={`comment-input-${post.id}`}
                  type="text"
                  placeholder={`Comment as ${user?.firstName || 'farmer'}...`}
                  value={inlineCommentInputs[post.id] || ''}
                  onChange={(e) =>
                    setInlineCommentInputs((prev) => ({ ...prev, [post.id]: e.target.value }))
                  }
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' && !e.shiftKey) {
                      e.preventDefault();
                      handleInlineCommentSubmit(post.id);
                    }
                  }}
                  style={{
                    flex: 1,
                    padding: '9px 16px',
                    borderRadius: '20px',
                    border: '1px solid #CBD5E1',
                    background: '#F8FAFC',
                    fontSize: '14px',
                    outline: 'none',
                  }}
                />
                <button
                  type="button"
                  onClick={() => handleInlineCommentSubmit(post.id)}
                  disabled={submittingComment[post.id] || !inlineCommentInputs[post.id]?.trim()}
                  className="btn btn-primary"
                  style={{
                    padding: '8px 16px',
                    borderRadius: '18px',
                    fontSize: '13px',
                    fontWeight: 800,
                  }}
                >
                  {submittingComment[post.id] ? 'Posting...' : 'Reply'}
                </button>
              </div>
            </div>
          </div>
        )}
      </div>
  );
};

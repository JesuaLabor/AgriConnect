import React from 'react';
import type { PostCategory } from '../../types/community';
import { CloseButton } from '../CloseButton';
import { Icon } from '../Icon';
import { ReactionModal } from './ReactionModal';
import { ShareModal } from './ShareModal';
import type { PostThread } from './usePostThread';

/** The dialogs of a list of posts: who reacted, share, edit and delete. Render once per page next to the cards. */
export const PostModals: React.FC<{ thread: PostThread }> = ({ thread }) => {
  const {
    activeReactionModalPost, setActiveReactionModalPost, activeShareModalPost, setActiveShareModalPost, onPostShared,
    editingPost, setEditingPost, editTitle, setEditTitle, editBody, setEditBody, editCategory, setEditCategory, savingEdit, handleSaveEdit,
    deletingPostId, setDeletingPostId, confirmDeletePost,
  } = thread;

  return (
    <>
      {/* ─── Reaction Details Modal ─── */}
      {activeReactionModalPost && (
        <ReactionModal
          postId={activeReactionModalPost.id}
          isOpen={!!activeReactionModalPost}
          onClose={() => setActiveReactionModalPost(null)}
          initialReactions={activeReactionModalPost.reactions}
        />
      )}

      {/* ─── Social Share Modal ─── */}
      {activeShareModalPost && (
        <ShareModal
          post={activeShareModalPost}
          isOpen={!!activeShareModalPost}
          onClose={() => setActiveShareModalPost(null)}
          onPostShared={onPostShared}
        />
      )}

        {/* ─── Edit Post Modal ─── */}
        {editingPost && (
          <div
            style={{
              position: 'fixed', inset: 0, zIndex: 1000,
              background: 'rgba(0,0,0,0.55)', backdropFilter: 'blur(4px)',
              display: 'flex', alignItems: 'center', justifyContent: 'center',
              padding: '20px',
            }}
            onClick={(e) => { if (e.target === e.currentTarget) setEditingPost(null); }}
          >
            <div
              style={{
                background: '#FFFFFF', borderRadius: '24px',
                padding: '32px', width: '100%', maxWidth: '580px',
                boxShadow: '0 24px 60px rgba(0,0,0,0.25)',
              }}
            >
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '24px' }}>
                <h2 style={{ margin: 0, fontSize: '22px', fontWeight: 800, color: '#0E4A27' }}><Icon name="edit" /> Edit Post</h2>
                <CloseButton onClick={() => setEditingPost(null)} label="Close" />
              </div>

              <form onSubmit={handleSaveEdit}>
                {/* Category */}
                <div style={{ marginBottom: '16px' }}>
                  <label style={{ display: 'block', fontSize: '13px', fontWeight: 700, color: '#374151', marginBottom: '6px' }}>Category</label>
                  <select
                    value={editCategory}
                    onChange={(e) => setEditCategory(e.target.value as PostCategory)}
                    style={{
                      width: '100%', padding: '10px 14px', borderRadius: '12px',
                      border: '1.5px solid #D1E7D8', fontSize: '14px', color: '#1E293B',
                      background: '#F8FAFC', outline: 'none',
                    }}
                  >
                    <option value="general">General Farming</option>
                    <option value="crop_advice">Crop Care & Advice</option>
                    <option value="pest_control">Pest & Disease Control</option>
                    <option value="market_talk">Market & Prices</option>
                    <option value="equipment">Equipment & Tools</option>
                  </select>
                </div>

                {/* Optional title */}
                <div style={{ marginBottom: '14px' }}>
                  <label style={{ display: 'block', fontSize: '13px', fontWeight: 700, color: '#374151', marginBottom: '6px' }}>Title (optional)</label>
                  <input
                    type="text"
                    value={editTitle}
                    onChange={(e) => setEditTitle(e.target.value)}
                    placeholder="Give your post a headline…"
                    style={{
                      width: '100%', padding: '10px 14px', borderRadius: '12px',
                      border: '1.5px solid #D1E7D8', fontSize: '14px', color: '#1E293B',
                      background: '#F8FAFC', outline: 'none', boxSizing: 'border-box',
                    }}
                  />
                </div>

                {/* Body */}
                <div style={{ marginBottom: '24px' }}>
                  <label style={{ display: 'block', fontSize: '13px', fontWeight: 700, color: '#374151', marginBottom: '6px' }}>Post Content *</label>
                  <textarea
                    value={editBody}
                    onChange={(e) => setEditBody(e.target.value)}
                    rows={5}
                    placeholder="What would you like to share…"
                    style={{
                      width: '100%', padding: '12px 14px', borderRadius: '12px',
                      border: '1.5px solid #D1E7D8', fontSize: '14px', color: '#1E293B',
                      background: '#F8FAFC', outline: 'none', resize: 'vertical',
                      lineHeight: 1.6, boxSizing: 'border-box',
                    }}
                  />
                </div>

                <div style={{ display: 'flex', gap: '12px' }}>
                  <button
                    type="button"
                    onClick={() => setEditingPost(null)}
                    style={{
                      flex: 1, padding: '12px', borderRadius: '12px',
                      border: '1.5px solid #D1FAE5', background: '#F0FDF4',
                      color: '#15803D', fontWeight: 700, fontSize: '15px', cursor: 'pointer',
                    }}
                  >
                    Cancel
                  </button>
                  <button
                    type="submit"
                    disabled={savingEdit}
                    style={{
                      flex: 1, padding: '12px', borderRadius: '12px',
                      border: 'none', background: savingEdit ? '#86EFAC' : '#0E4A27',
                      color: '#FFFFFF', fontWeight: 700, fontSize: '15px',
                      cursor: savingEdit ? 'not-allowed' : 'pointer', transition: 'all 0.2s ease',
                    }}
                  >
                    {savingEdit ? 'Saving…' : <><Icon name="approved" /> Save Changes</>}
                  </button>
                </div>
              </form>
            </div>
          </div>
        )}

        {/* ─── Delete Confirmation Modal ─── */}
        {deletingPostId && (
          <div
            style={{
              position: 'fixed', inset: 0, zIndex: 1001,
              background: 'rgba(0,0,0,0.55)', backdropFilter: 'blur(4px)',
              display: 'flex', alignItems: 'center', justifyContent: 'center',
              padding: '20px',
            }}
            onClick={(e) => { if (e.target === e.currentTarget) setDeletingPostId(null); }}
          >
            <div
              style={{
                background: '#FFFFFF', borderRadius: '24px',
                padding: '32px', width: '100%', maxWidth: '440px',
                boxShadow: '0 24px 60px rgba(0,0,0,0.25)', textAlign: 'center',
              }}
            >
              <div style={{ fontSize: '52px', marginBottom: '16px' }}><Icon name="trash" /></div>
              <h2 style={{ margin: '0 0 10px', fontSize: '22px', fontWeight: 800, color: '#1E293B' }}>Delete Post?</h2>
              <p style={{ margin: '0 0 28px', fontSize: '15px', color: '#64748B', lineHeight: 1.6 }}>
                This post will be removed from the community feed. This action cannot be undone.
              </p>
              <div style={{ display: 'flex', gap: '12px' }}>
                <button
                  onClick={() => setDeletingPostId(null)}
                  style={{
                    flex: 1, padding: '12px', borderRadius: '12px',
                    border: '1.5px solid #E2E8F0', background: '#F8FAFC',
                    color: '#475569', fontWeight: 700, fontSize: '15px', cursor: 'pointer',
                  }}
                >
                  Cancel
                </button>
                <button
                  onClick={confirmDeletePost}
                  style={{
                    flex: 1, padding: '12px', borderRadius: '12px',
                    border: 'none', background: '#DC2626',
                    color: '#FFFFFF', fontWeight: 700, fontSize: '15px', cursor: 'pointer',
                  }}
                >
                  <Icon name="trash" /> Delete
                </button>
              </div>
            </div>
          </div>
        )}
    </>
  );
};

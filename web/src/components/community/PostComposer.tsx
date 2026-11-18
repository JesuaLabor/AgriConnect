import React, { useRef, useState } from 'react';
import { getImageUrl } from '../../api';
import { communityApi } from '../../api/community';
import { useAuth } from '../../contexts/AuthContext';
import { useToast } from '../../contexts/ToastContext';
import type { Post, PostCategory } from '../../types/community';
import { CloseButton } from '../CloseButton';
import { Icon } from '../Icon';
import { RoleIcon } from '../RoleIcon';

/**
 * The post box ("What's happening on your farm?"): text, an optional title, a photo or a video, and a category. `expanded` is controlled by
 * the page so that an empty state can open it. `onPublished` receives the new post.
 */
export const PostComposer: React.FC<{ expanded: boolean; setExpanded: (v: boolean) => void; onPublished: (post: Post) => void }> = ({ expanded: composerExpanded, setExpanded: setComposerExpanded, onPublished }) => {
  const { success, error } = useToast();
  const { user } = useAuth();
  const [composerTitle, setComposerTitle] = useState('');
  const [composerBody, setComposerBody] = useState('');
  const [composerCategory, setComposerCategory] = useState<PostCategory>('crop_advice');
  const [mediaFile, setMediaFile] = useState<File | null>(null);
  const [mediaPreview, setMediaPreview] = useState<string | null>(null);
  const [mediaType, setMediaType] = useState<'image' | 'video' | null>(null);
  const [uploadingMedia, setUploadingMedia] = useState(false);
  const [publishingPost, setPublishingPost] = useState(false);
  const fileInputRef = useRef<HTMLInputElement>(null);

  // File Picker Trigger
  const triggerFileSelect = (acceptType: 'image/*' | 'video/*') => {
    if (fileInputRef.current) {
      fileInputRef.current.accept = acceptType;
      fileInputRef.current.click();
    }
  };

  const handleFileChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;

    // Check size limit (max 60MB)
    if (file.size > 60 * 1024 * 1024) {
      error('File Too Large', 'Maximum upload size is 60MB. Please choose a smaller photo or video.');
      return;
    }

    const isVideo = file.type.startsWith('video/') || /\.(mp4|webm|mov|m4v)$/i.test(file.name);
    setMediaFile(file);
    setMediaType(isVideo ? 'video' : 'image');
    setMediaPreview(URL.createObjectURL(file));
    setComposerExpanded(true);
  };

  const clearMediaAttachment = () => {
    if (mediaPreview) URL.revokeObjectURL(mediaPreview);
    setMediaFile(null);
    setMediaPreview(null);
    setMediaType(null);
    if (fileInputRef.current) fileInputRef.current.value = '';
  };

  // Publish Post via Facebook-style Composer
  const handlePublishPost = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!composerBody.trim() && !mediaFile) {
      error('Post Content Required', 'Please write something or attach a photo/video.');
      return;
    }

    setPublishingPost(true);
    try {
      let imageUrl: string | undefined;
      let videoUrl: string | undefined;

      // Upload media if present
      if (mediaFile) {
        setUploadingMedia(true);
        const uploadRes = await communityApi.uploadMedia(mediaFile);
        if (uploadRes.fileType === 'video' || mediaType === 'video') {
          videoUrl = uploadRes.url;
        } else {
          imageUrl = uploadRes.url;
        }
        setUploadingMedia(false);
      }

      const newPost = await communityApi.createPost({
        title: composerTitle.trim() || undefined,
        body: composerBody.trim(),
        category: composerCategory,
        imageUrl,
        videoUrl,
      });

      onPublished(newPost);

      // Reset composer
      setComposerTitle('');
      setComposerBody('');
      setComposerCategory('crop_advice');
      clearMediaAttachment();
      setComposerExpanded(false);

      success('Post Published!', 'Your post has been shared with the community.');
    } catch (err: any) {
      console.error('Failed to create post:', err);
      error('Failed to Post', err.response?.data?.error || 'Please check your connection and try again.');
    } finally {
      setPublishingPost(false);
      setUploadingMedia(false);
    }
  };

  return (
    <>
      {/* Hidden File Input for Image/Video Attachments */}
      <input
        type="file"
        ref={fileInputRef}
        onChange={handleFileChange}
        style={{ display: 'none' }}
      />

      {/* ─── Facebook-Style Rich Feed Composer Card ─── */}
      <div
        className={`card community-composer-card ${composerExpanded ? 'expanded' : 'collapsed'}`}
        style={{
          padding: '20px',
          marginBottom: '24px',
          borderRadius: '20px',
          border: '1.5px solid #D1E7D8',
          background: '#FFFFFF',
          boxShadow: '0 4px 18px rgba(14, 74, 39, 0.06)',
        }}
      >
        <form onSubmit={handlePublishPost}>
          {/* Top Row: User Avatar & Input / Textarea */}
          <div className="community-composer-row" style={{ display: 'flex', gap: '14px', alignItems: 'flex-start' }}>
            <div
              className="community-composer-avatar"
              style={{
                width: '46px',
                height: '46px',
                borderRadius: '50%',
                overflow: 'hidden',
                flexShrink: 0,
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'center',
                backgroundColor: '#0E4A27',
                color: '#FFFFFF',
                fontWeight: 800,
                fontSize: '18px',
                border: '2px solid #C8E6D2',
              }}
            >
              {user?.photoUrl ? (
                <img
                  src={getImageUrl(user.photoUrl)}
                  alt={user.firstName}
                  style={{ width: '100%', height: '100%', objectFit: 'cover' }}
                />
              ) : (
                user?.firstName ? user.firstName.charAt(0).toUpperCase() : <RoleIcon role={user?.role} size={36} fallback={<Icon name="farmer" />} />
              )}
            </div>

            <div className="community-composer-main" style={{ flex: 1 }}>
              {!composerExpanded ? (
                <div
                  className="community-composer-pill"
                  role="button"
                  tabIndex={0}
                  onClick={() => setComposerExpanded(true)}
                  onKeyDown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); setComposerExpanded(true); } }}
                  style={{
                    background: '#F8FAFC',
                    borderRadius: '24px',
                    padding: '12px 20px',
                    border: '1px solid #CBD5E1',
                    color: '#64748B',
                    fontSize: '15px',
                    cursor: 'pointer',
                    transition: 'all 0.15s ease',
                  }}
                  onMouseEnter={(e) => {
                    e.currentTarget.style.background = '#F1F5F9';
                    e.currentTarget.style.borderColor = '#176B3A';
                  }}
                  onMouseLeave={(e) => {
                    e.currentTarget.style.background = '#F8FAFC';
                    e.currentTarget.style.borderColor = '#CBD5E1';
                  }}
                >
                  <span className="community-composer-placeholder-full">What's happening on your farm, {user?.firstName || 'farmer'}? Share photo, video or advice...</span>
                  <span className="community-composer-placeholder-compact">What's on your farm?</span>
                </div>
              ) : (
                <div style={{ display: 'flex', flexDirection: 'column', gap: '12px' }}>
                  <input
                    type="text"
                    placeholder="Post Title (optional)"
                    value={composerTitle}
                    onChange={(e) => setComposerTitle(e.target.value)}
                    className="community-composer-title-input"
                    style={{
                      width: '100%',
                      padding: '10px 14px',
                      borderRadius: '12px',
                      border: '1.5px solid #E2E8F0',
                      fontSize: '16px',
                      fontWeight: 700,
                      outline: 'none',
                    }}
                  />
                  <textarea
                    rows={3}
                    autoFocus
                    placeholder={`What's happening on your farm, ${user?.firstName || 'farmer'}? Write details, ask questions, or describe your video/photo...`}
                    value={composerBody}
                    onChange={(e) => setComposerBody(e.target.value)}
                    className="community-composer-body-input"
                    style={{
                      width: '100%',
                      padding: '12px 14px',
                      borderRadius: '12px',
                      border: '1.5px solid #E2E8F0',
                      fontSize: '15px',
                      outline: 'none',
                      resize: 'vertical',
                      lineHeight: 1.5,
                    }}
                  />
                </div>
              )}
            </div>
          </div>

          {/* Media Attachment Live Preview (Image or Video) */}
          {mediaPreview && (
            <div
              style={{
                position: 'relative',
                marginTop: '16px',
                borderRadius: '14px',
                overflow: 'hidden',
                border: '1px solid #E2E8F0',
                background: '#000000',
              }}
            >
              {mediaType === 'video' ? (
                <video
                  src={mediaPreview}
                  controls
                  style={{ width: '100%', maxHeight: '380px', objectFit: 'contain' }}
                />
              ) : (
                <img
                  src={mediaPreview}
                  alt="Upload preview"
                  style={{ width: '100%', maxHeight: '380px', objectFit: 'contain', background: '#F8FAFC' }}
                />
              )}

              {/* Remove Button */}
              <CloseButton onClick={clearMediaAttachment} label="Remove attachment" size="sm" variant="overlay" style={{ position: 'absolute', top: '12px', right: '12px' }} />

              <div
                style={{
                  position: 'absolute',
                  bottom: '10px',
                  left: '12px',
                  background: 'rgba(0,0,0,0.7)',
                  color: '#FFFFFF',
                  padding: '4px 10px',
                  borderRadius: '8px',
                  fontSize: '12px',
                  fontWeight: 700,
                  backdropFilter: 'blur(4px)',
                }}
              >
                {mediaType === 'video' ? <><Icon name="video" /> Video Attached</> : <><Icon name="camera" /> Photo Attached</>}
                {mediaFile && ` • ${(mediaFile.size / (1024 * 1024)).toFixed(1)} MB`}
              </div>
            </div>
          )}

          {/* Upload Progress Alert */}
          {uploadingMedia && (
            <div
              style={{
                marginTop: '14px',
                padding: '10px 14px',
                background: '#EAF6EE',
                borderRadius: '10px',
                color: '#0E4A27',
                fontSize: '14px',
                fontWeight: 700,
                display: 'flex',
                alignItems: 'center',
                gap: '8px',
              }}
            >
              <span className="animate-spin"><Icon name="pending" /></span>
              <span>Uploading media to Cloudflare R2 storage... please wait.</span>
            </div>
          )}

          {/* Bottom Quick Attachment & Post Controls */}
          <div
            className="community-composer-actions"
            style={{
              display: 'flex',
              justifyContent: 'space-between',
              alignItems: 'center',
              marginTop: '16px',
              paddingTop: '12px',
              borderTop: '1px solid #F1F5F9',
              flexWrap: 'wrap',
              gap: '10px',
            }}
          >
            {/* Left Attachment Buttons */}
            <div className="community-composer-tools" style={{ display: 'flex', alignItems: 'center', gap: '8px', flexWrap: 'wrap' }}>
              <button
                type="button"
                onClick={() => triggerFileSelect('image/*')}
                aria-label="Photo"
                className="community-composer-tool-btn community-composer-btn-photo"
                style={{
                  display: 'inline-flex',
                  alignItems: 'center',
                  gap: '6px',
                  padding: '8px 14px',
                  borderRadius: '12px',
                  border: '1px solid #CBD5E1',
                  background: '#FFFFFF',
                  color: '#15803d',
                  fontSize: '14px',
                  fontWeight: 700,
                  cursor: 'pointer',
                  transition: 'all 0.15s ease',
                }}
                onMouseEnter={(e) => { e.currentTarget.style.background = '#DCFCE7'; }}
                onMouseLeave={(e) => { e.currentTarget.style.background = '#FFFFFF'; }}
              >
                <span><Icon name="camera" /></span>
                <span>Photo</span>
              </button>

              <button
                type="button"
                onClick={() => triggerFileSelect('video/*')}
                aria-label="Video"
                className="community-composer-tool-btn community-composer-btn-video"
                style={{
                  display: 'inline-flex',
                  alignItems: 'center',
                  gap: '6px',
                  padding: '8px 14px',
                  borderRadius: '12px',
                  border: '1px solid #CBD5E1',
                  background: '#FFFFFF',
                  color: '#2563EB',
                  fontSize: '14px',
                  fontWeight: 700,
                  cursor: 'pointer',
                  transition: 'all 0.15s ease',
                }}
                onMouseEnter={(e) => { e.currentTarget.style.background = '#DBEAFE'; }}
                onMouseLeave={(e) => { e.currentTarget.style.background = '#FFFFFF'; }}
              >
                <span><Icon name="video" /></span>
                <span>Video</span>
              </button>

              {/* Category Selector */}
              <select
                value={composerCategory}
                onChange={(e) => {
                  setComposerCategory(e.target.value as PostCategory);
                  setComposerExpanded(true);
                }}
                aria-label="Post topic"
                className="community-composer-category-select"
                style={{
                  padding: '8px 12px',
                  borderRadius: '12px',
                  border: '1px solid #CBD5E1',
                  background: '#F8FAFC',
                  color: '#334155',
                  fontSize: '13px',
                  fontWeight: 700,
                  cursor: 'pointer',
                }}
              >
                <option value="crop_advice">Crop Care</option>
                <option value="pest_control">Pest Control</option>
                <option value="market_talk">Market & Prices</option>
                <option value="equipment">Equipment</option>
                <option value="general">General Farming</option>
              </select>
            </div>

            {/* Right Post Trigger Button */}
            <div className="community-composer-submit-wrap" style={{ display: 'flex', gap: '8px' }}>
              {composerExpanded && (
                <button
                  type="button"
                  onClick={() => {
                    setComposerExpanded(false);
                    clearMediaAttachment();
                  }}
                  className="btn btn-secondary community-composer-cancel-btn"
                  style={{ padding: '8px 16px', borderRadius: '12px', fontSize: '14px' }}
                >
                  Cancel
                </button>
              )}
              <button
                type="submit"
                disabled={publishingPost || (!composerBody.trim() && !mediaFile)}
                className="btn btn-primary community-composer-post-btn"
                style={{
                  padding: '8px 22px',
                  borderRadius: '12px',
                  fontSize: '14px',
                  fontWeight: 800,
                  boxShadow: '0 2px 8px rgba(23, 107, 58, 0.25)',
                  opacity: publishingPost || (!composerBody.trim() && !mediaFile) ? 0.6 : 1,
                  cursor: publishingPost || (!composerBody.trim() && !mediaFile) ? 'not-allowed' : 'pointer',
                }}
              >
                {publishingPost ? 'Publishing...' : 'Post Update'}
              </button>
            </div>
          </div>
        </form>
      </div>
    </>
  );
};

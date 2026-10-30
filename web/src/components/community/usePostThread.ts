import { useCallback, useEffect, useState } from 'react';
import type { Dispatch, SetStateAction } from 'react';
import { communityApi } from '../../api/community';
import { useToast } from '../../contexts/ToastContext';
import type { Comment, Post, PostCategory, ReactionType, UpdatePostPayload } from '../../types/community';

/**
 * Everything a list of post cards can do: react, comment, share, edit and delete. The Community Feed and the profile page each keep their
 * own list of posts and pass it in, so both behave exactly the same. Render the dialogs with <PostModals thread={...} />.
 */
export const usePostThread = (
  posts: Post[],
  setPosts: Dispatch<SetStateAction<Post[]>>,
  opts: { onShared?: (post: Post) => void; onDeleted?: (postId: string) => void } = {},
) => {
  const { success, error } = useToast();

  // Inline comment state (per post)
  const [activeCommentPostId, setActiveCommentPostId] = useState<string | null>(null);
  const [showInlineCommentsList, setShowInlineCommentsList] = useState<Record<string, boolean>>({});
  const [inlineCommentInputs, setInlineCommentInputs] = useState<Record<string, string>>({});
  const [submittingComment, setSubmittingComment] = useState<Record<string, boolean>>({});
  const [inlineComments, setInlineComments] = useState<Record<string, Comment[]>>({});
  const [loadingInlineComments, setLoadingInlineComments] = useState<Record<string, boolean>>({});

  // Dialogs
  const [activeReactionModalPost, setActiveReactionModalPost] = useState<Post | null>(null);
  const [activeShareModalPost, setActiveShareModalPost] = useState<Post | null>(null);
  const [editingPost, setEditingPost] = useState<Post | null>(null);
  const [editTitle, setEditTitle] = useState('');
  const [editBody, setEditBody] = useState('');
  const [editCategory, setEditCategory] = useState<PostCategory>('crop_advice');
  const [savingEdit, setSavingEdit] = useState(false);
  const [postMenuOpen, setPostMenuOpen] = useState<string | null>(null);
  const [deletingPostId, setDeletingPostId] = useState<string | null>(null);

  // Close the post menu when clicking outside
  useEffect(() => {
    if (!postMenuOpen) return;
    const handleClickAway = () => setPostMenuOpen(null);
    document.addEventListener('click', handleClickAway);
    return () => document.removeEventListener('click', handleClickAway);
  }, [postMenuOpen]);

  // Open the edit dialog pre-filled with the post
  const handleOpenEdit = (post: Post) => {
    setPostMenuOpen(null);
    setEditingPost(post);
    setEditTitle(post.title || '');
    setEditBody(post.body || '');
    setEditCategory((post.category as PostCategory) || 'general');
  };

  const handleSaveEdit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!editingPost) return;
    if (!editBody.trim()) {
      error('Content Required', 'Post text cannot be empty.');
      return;
    }
    setSavingEdit(true);
    try {
      const payload: UpdatePostPayload = {
        title: editTitle.trim() || undefined,
        body: editBody.trim(),
        category: editCategory,
      };
      const updated = await communityApi.updatePost(editingPost.id, payload);
      setPosts((prev) => prev.map((p) => (p.id === updated.id ? updated : p)));
      setEditingPost(null);
      success('Post Updated', 'Your post has been updated successfully.');
    } catch (err: any) {
      error('Update Failed', err.response?.data?.error || 'Please try again.');
    } finally {
      setSavingEdit(false);
    }
  };

  // Delete with confirmation
  const handleDeletePost = async (postId: string) => {
    setPostMenuOpen(null);
    setDeletingPostId(postId);
  };

  const confirmDeletePost = async () => {
    if (!deletingPostId) return;
    try {
      await communityApi.deletePost(deletingPostId);
      setPosts((prev) => prev.filter((p) => p.id !== deletingPostId));
      opts.onDeleted?.(deletingPostId);
      success('Post Deleted', 'Your post has been removed.');
    } catch (err: any) {
      error('Delete Failed', err.response?.data?.error || 'Please try again.');
    } finally {
      setDeletingPostId(null);
    }
  };

  // LinkedIn-style reaction (optimistic, rolled back when the server refuses)
  const handleReact = async (postId: string, reaction: ReactionType) => {
    const prevPosts = posts;

    const updatePostReaction = (p: Post) => {
      if (p.id !== postId) return p;

      const currentReaction = p.myReaction;
      const counts = { ...(p.reactionCounts || ({} as Record<ReactionType, number>)) };
      let total = p.totalReactions || 0;
      let newReaction: ReactionType | undefined = reaction;

      if (currentReaction === reaction) {
        // Toggle off
        newReaction = undefined;
        counts[reaction] = Math.max(0, (counts[reaction] || 1) - 1);
        total = Math.max(0, total - 1);
      } else {
        // If replacing previous reaction
        if (currentReaction) {
          counts[currentReaction] = Math.max(0, (counts[currentReaction] || 1) - 1);
        } else {
          total += 1;
        }
        counts[reaction] = (counts[reaction] || 0) + 1;
      }

      return {
        ...p,
        myReaction: newReaction,
        reactionCounts: counts,
        totalReactions: total,
      };
    };

    setPosts((prev) => prev.map(updatePostReaction));

    try {
      const updated = await communityApi.reactToPost(postId, reaction);
      setPosts((prev) => prev.map((p) => (p.id === postId ? updated : p)));
    } catch (err) {
      console.error('Failed to react to post:', err);
      setPosts(prevPosts);
    }
  };

  const handleShare = (e: React.MouseEvent, post: Post) => {
    e.stopPropagation();
    setActiveShareModalPost(post);
  };

  const loadInlineComments = useCallback(async (postId: string) => {
    setLoadingInlineComments((prev) => ({ ...prev, [postId]: true }));
    try {
      const data = await communityApi.listComments(postId);
      setInlineComments((prev) => ({ ...prev, [postId]: data || [] }));
    } catch (err) {
      console.error('Failed to load inline comments:', err);
    } finally {
      setLoadingInlineComments((prev) => ({ ...prev, [postId]: false }));
    }
  }, []);

  // Click on the existing comments count ("2 comments"): show the comments, the reply box and the thread link
  const handleClickExistingComments = (postId: string) => {
    if (activeCommentPostId === postId && showInlineCommentsList[postId]) {
      setActiveCommentPostId(null);
      setShowInlineCommentsList((prev) => ({ ...prev, [postId]: false }));
    } else {
      setActiveCommentPostId(postId);
      setShowInlineCommentsList((prev) => ({ ...prev, [postId]: true }));
      if (!inlineComments[postId]) {
        loadInlineComments(postId);
      }
    }
  };

  // Click on the "Comment" button: show only the reply box
  const handleClickCommentButton = (postId: string) => {
    if (activeCommentPostId === postId && !showInlineCommentsList[postId]) {
      setActiveCommentPostId(null);
    } else {
      setActiveCommentPostId(postId);
      setShowInlineCommentsList((prev) => ({ ...prev, [postId]: false }));
      setTimeout(() => {
        document.getElementById(`comment-input-${postId}`)?.focus();
      }, 50);
    }
  };

  const handleInlineCommentSubmit = async (postId: string) => {
    const text = inlineCommentInputs[postId]?.trim();
    if (!text) return;

    setSubmittingComment((prev) => ({ ...prev, [postId]: true }));
    try {
      const newComment = await communityApi.createComment(postId, { body: text });
      setInlineCommentInputs((prev) => ({ ...prev, [postId]: '' }));
      setPosts((prev) =>
        prev.map((p) => (p.id === postId ? { ...p, commentsCount: (p.commentsCount || 0) + 1 } : p))
      );
      setInlineComments((prev) => ({
        ...prev,
        [postId]: [...(prev[postId] || []), newComment],
      }));
      success('Comment Posted', 'Your reply has been added.');
    } catch (err: any) {
      error('Failed to post reply', err.response?.data?.error || 'Please try again.');
    } finally {
      setSubmittingComment((prev) => ({ ...prev, [postId]: false }));
    }
  };

  return {
    activeCommentPostId, showInlineCommentsList, inlineCommentInputs, setInlineCommentInputs, submittingComment, inlineComments, loadingInlineComments,
    activeReactionModalPost, setActiveReactionModalPost, activeShareModalPost, setActiveShareModalPost,
    editingPost, setEditingPost, editTitle, setEditTitle, editBody, setEditBody, editCategory, setEditCategory, savingEdit,
    postMenuOpen, setPostMenuOpen, deletingPostId, setDeletingPostId,
    handleOpenEdit, handleSaveEdit, handleDeletePost, confirmDeletePost, handleReact, handleShare,
    handleClickExistingComments, handleClickCommentButton, handleInlineCommentSubmit,
    onPostShared: (post: Post) => opts.onShared?.(post),
  };
};

export type PostThread = ReturnType<typeof usePostThread>;

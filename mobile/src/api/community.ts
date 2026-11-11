import { apiClient } from './index';
import type { BlockedPerson, MemberProfile, PersonResult, Post, PostComment, ProfileSettings, ReactionType } from '../types/app';

export interface PostPayload {
  title?: string;
  body: string;
  category: string;
  imageUrl?: string;
  videoUrl?: string;
  sharedPostId?: string;
}

/** The community: feed, posts, comments, reactions, profiles, follows, blocks and reports (the same endpoints as the web app). */
export const communityApi = {
  /** One page of the feed, newest first: `before` is the id of the last post already shown (no page = the server's newest 100). */
  listPosts: async (category?: string, followingOnly = false, page?: { limit: number; before?: string }): Promise<Post[]> => {
    const params = new URLSearchParams();
    if (category && category !== 'all') params.set('category', category);
    if (followingOnly) params.set('following', 'true');
    if (page) {
      params.set('limit', String(page.limit));
      if (page.before) params.set('before', page.before);
    }
    const q = params.toString();
    return (await apiClient.get<Post[]>(`/api/community/posts${q ? `?${q}` : ''}`)).data ?? [];
  },
  createPost: async (p: PostPayload): Promise<Post> => (await apiClient.post<Post>('/api/community/posts', p)).data,
  updatePost: async (id: string, p: PostPayload): Promise<Post> => (await apiClient.put<Post>(`/api/community/posts/${id}`, p)).data,
  deletePost: async (id: string): Promise<void> => { await apiClient.delete(`/api/community/posts/${id}`); },
  react: async (id: string, reaction: ReactionType): Promise<Post> => (await apiClient.post<Post>(`/api/community/posts/${id}/react`, { reaction })).data,
  comments: async (id: string): Promise<PostComment[]> => (await apiClient.get<PostComment[]>(`/api/community/posts/${id}/comments`)).data ?? [],
  addComment: async (id: string, body: string): Promise<PostComment> => (await apiClient.post<PostComment>(`/api/community/posts/${id}/comments`, { body })).data,

  profile: async (id: string): Promise<MemberProfile> => (await apiClient.get<MemberProfile>(`/api/community/profiles/${id}`)).data,
  profilePosts: async (id: string, before?: string): Promise<Post[]> =>
    (await apiClient.get<Post[]>(`/api/community/profiles/${id}/posts?limit=10${before ? `&before=${encodeURIComponent(before)}` : ''}`)).data ?? [],
  updateProfile: async (p: Partial<ProfileSettings>): Promise<MemberProfile> => (await apiClient.put<MemberProfile>('/api/community/profiles/me', p)).data,
  follow: async (id: string): Promise<MemberProfile> => (await apiClient.post<MemberProfile>(`/api/community/profiles/${id}/follow`)).data,
  unfollow: async (id: string): Promise<MemberProfile> => (await apiClient.delete<MemberProfile>(`/api/community/profiles/${id}/follow`)).data,
  block: async (id: string): Promise<void> => { await apiClient.post(`/api/community/blocks/${id}`); },
  unblock: async (id: string): Promise<void> => { await apiClient.delete(`/api/community/blocks/${id}`); },
  blocked: async (): Promise<BlockedPerson[]> => (await apiClient.get<BlockedPerson[]>('/api/community/blocks')).data ?? [],
  people: async (q: string): Promise<PersonResult[]> => (await apiClient.get<PersonResult[]>(`/api/community/people?q=${encodeURIComponent(q)}`)).data ?? [],
  report: async (targetId: string, reason: string, note: string): Promise<void> => { await apiClient.post('/api/community/reports', { targetId, reason, note }); },
};

export const errorMessage = (e: unknown, fallback: string): string => (e as { response?: { data?: { error?: string } } })?.response?.data?.error ?? fallback;

export const REACTIONS: { key: ReactionType; label: string }[] = [
  { key: 'like', label: 'Like' }, { key: 'love', label: 'Love' }, { key: 'support', label: 'Support' },
  { key: 'celebrate', label: 'Celebrate' }, { key: 'insight', label: 'Insight' }, { key: 'funny', label: 'Funny' },
];

export const REPORT_REASONS = [
  { key: 'spam', label: 'Spam or scam' }, { key: 'harassment', label: 'Harassment or bullying' }, { key: 'fake', label: 'Fake account or false information' },
  { key: 'inappropriate', label: 'Inappropriate content' }, { key: 'other', label: 'Something else' },
];

export const OPEN_TO_LABEL: Record<string, string> = {
  selling_produce: 'Selling produce', buying_supplies: 'Buying farm supplies', buying_produce: 'Looking to buy produce', selling_supplies: 'Selling supplies',
};

export const TOPICS = [
  { key: 'all', label: 'All' }, { key: 'crop_advice', label: 'Crop care' }, { key: 'pest_control', label: 'Pest control' },
  { key: 'market_talk', label: 'Market & prices' }, { key: 'equipment', label: 'Equipment' }, { key: 'general', label: 'General' },
];

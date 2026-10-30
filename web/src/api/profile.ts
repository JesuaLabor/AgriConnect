import { apiClient } from './index';
import type { Post } from '../types/community';
import type { ProfilePayload, PublicProfile } from '../types/profile';

/** Community profile pages. `id` is a user id, or "me" for your own. */
export const profileApi = {
  get: async (id: string): Promise<PublicProfile> => (await apiClient.get<PublicProfile>(`/api/community/profiles/${id}`)).data,
  posts: async (id: string, before?: string, limit = 10): Promise<Post[]> => {
    const params = new URLSearchParams({ limit: String(limit) });
    if (before) params.set('before', before);
    return (await apiClient.get<Post[]>(`/api/community/profiles/${id}/posts?${params.toString()}`)).data;
  },
  update: async (payload: ProfilePayload): Promise<PublicProfile> => (await apiClient.put<PublicProfile>('/api/community/profiles/me', payload)).data,
};

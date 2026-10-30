import { apiClient } from './index';
import type { Post } from '../types/community';
import type { BlockedPerson, MemberReport, PersonResult, ProfileOffer, ProfilePayload, PublicProfile, ReportReason } from '../types/profile';

/** Community profile pages. `id` is a user id, or "me" for your own. */
export const profileApi = {
  get: async (id: string): Promise<PublicProfile> => (await apiClient.get<PublicProfile>(`/api/community/profiles/${id}`)).data,
  posts: async (id: string, before?: string, limit = 10): Promise<Post[]> => {
    const params = new URLSearchParams({ limit: String(limit) });
    if (before) params.set('before', before);
    return (await apiClient.get<Post[]>(`/api/community/profiles/${id}/posts?${params.toString()}`)).data;
  },
  update: async (payload: ProfilePayload): Promise<PublicProfile> => (await apiClient.put<PublicProfile>('/api/community/profiles/me', payload)).data,
  offers: async (id: string): Promise<ProfileOffer[]> => (await apiClient.get<ProfileOffer[]>(`/api/community/profiles/${id}/offers`)).data,
  follow: async (id: string): Promise<PublicProfile> => (await apiClient.post<PublicProfile>(`/api/community/profiles/${id}/follow`)).data,
  unfollow: async (id: string): Promise<PublicProfile> => (await apiClient.delete<PublicProfile>(`/api/community/profiles/${id}/follow`)).data,
  block: async (id: string): Promise<void> => { await apiClient.post(`/api/community/blocks/${id}`); },
  unblock: async (id: string): Promise<void> => { await apiClient.delete(`/api/community/blocks/${id}`); },
  blocked: async (): Promise<BlockedPerson[]> => (await apiClient.get<BlockedPerson[]>('/api/community/blocks')).data,
  people: async (q: string): Promise<PersonResult[]> => (await apiClient.get<PersonResult[]>(`/api/community/people?q=${encodeURIComponent(q)}`)).data,
  report: async (targetId: string, reason: ReportReason, note: string): Promise<void> => { await apiClient.post('/api/community/reports', { targetId, reason, note }); },
};

/** Platform Admin: reports about members. */
export const reportsApi = {
  list: async (status: 'open' | 'resolved' | ''): Promise<MemberReport[]> => (await apiClient.get<MemberReport[]>(`/api/platform/reports${status ? `?status=${status}` : ''}`)).data,
  resolve: async (id: string, note: string): Promise<MemberReport> => (await apiClient.put<MemberReport>(`/api/platform/reports/${id}/resolve`, { note })).data,
};

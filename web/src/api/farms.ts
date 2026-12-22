import { apiClient } from './index';
import type { Farm, FarmPayload, TeamFarm, FarmStatus, FarmStats } from '../types/farm';

// A farm's outline is the farmer's land: it travels in request bodies and answers only, never in a URL.
export const farmsApi = {
  list: async (): Promise<Farm[]> => (await apiClient.get<Farm[]>('/api/farms')).data,
  create: async (p: FarmPayload): Promise<Farm> => (await apiClient.post<Farm>('/api/farms', p)).data,
  update: async (id: string, p: FarmPayload): Promise<Farm> => (await apiClient.put<Farm>(`/api/farms/${id}`, p)).data,
  remove: async (id: string): Promise<void> => {
    await apiClient.delete(`/api/farms/${id}`);
  },
  submit: async (id: string): Promise<Farm> => (await apiClient.post<Farm>(`/api/farms/${id}/submit`, { acceptShare: true })).data,
};

export interface AssistPayload extends FarmPayload {
  farmerId: string;
}

/** A verifier marks a farm WITH a farmer: it is saved as the farmer's draft, and only the farmer can send it. */
export interface AssistFarmer {
  id: string;
  name: string;
  barangay?: string;
}

export const assistApi = {
  farmers: async (q: string): Promise<AssistFarmer[]> => (await apiClient.get<AssistFarmer[]>('/api/lgu/farms/assist/farmers', { params: { q } })).data,
  list: async (): Promise<Farm[]> => (await apiClient.get<Farm[]>('/api/lgu/farms/assist')).data,
  create: async (p: AssistPayload): Promise<Farm> => (await apiClient.post<Farm>('/api/lgu/farms/assist', p)).data,
  update: async (id: string, p: FarmPayload, version: number): Promise<Farm> => (await apiClient.put<Farm>(`/api/lgu/farms/assist/${id}`, { ...p, version })).data,
  remove: async (id: string): Promise<void> => {
    await apiClient.delete(`/api/lgu/farms/assist/${id}`);
  },
};

export interface TeamListQuery {
  status?: Exclude<FarmStatus, 'draft'>;
  barangayCode?: string;
  before?: string;
  limit?: number;
}

export const teamFarmsApi = {
  list: async (q: TeamListQuery = {}): Promise<TeamFarm[]> => {
    const params = new URLSearchParams();
    if (q.status) params.set('status', q.status);
    if (q.barangayCode) params.set('barangayCode', q.barangayCode);
    if (q.before) params.set('before', q.before);
    if (q.limit) params.set('limit', String(q.limit));
    return (await apiClient.get<TeamFarm[]>(`/api/lgu/farms?${params.toString()}`)).data;
  },
  pending: async (): Promise<number> => (await apiClient.get<{ pending: number }>('/api/lgu/farms/pending-count')).data.pending,
  get: async (id: string): Promise<TeamFarm> => (await apiClient.get<TeamFarm>(`/api/lgu/farms/${id}`)).data,
  verify: async (id: string, version: number, visited?: string): Promise<TeamFarm> => (await apiClient.post<TeamFarm>(`/api/lgu/farms/${id}/verify`, { version, visited: visited ?? '' })).data,
  revoke: async (id: string, version: number, reason: string): Promise<TeamFarm> => (await apiClient.post<TeamFarm>(`/api/lgu/farms/${id}/revoke`, { version, reason })).data,
  reject: async (id: string, version: number, reason: string): Promise<TeamFarm> => (await apiClient.post<TeamFarm>(`/api/lgu/farms/${id}/reject`, { version, reason })).data,
  stats: async (): Promise<FarmStats> => (await apiClient.get<FarmStats>('/api/lgu/farms/stats')).data,
  export: async (format: 'csv' | 'geojson', status?: string): Promise<Blob> =>
    (await apiClient.get<Blob>(`/api/lgu/farms/export?format=${format}${status ? `&status=${status}` : ''}`, { responseType: 'blob' })).data,
};

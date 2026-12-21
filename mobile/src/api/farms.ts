import { apiClient } from './index';
import type { Farm, FarmPayload } from '../types/farm';

// A farm's outline is the farmer's land: it travels in request bodies and answers only, never in a URL, a log line or storage.
export const farmsApi = {
  list: async (): Promise<Farm[]> => (await apiClient.get<Farm[]>('/api/farms')).data,
  create: async (p: FarmPayload): Promise<Farm> => (await apiClient.post<Farm>('/api/farms', p)).data,
  update: async (id: string, p: FarmPayload): Promise<Farm> => (await apiClient.put<Farm>(`/api/farms/${encodeURIComponent(id)}`, p)).data,
  remove: async (id: string): Promise<void> => { await apiClient.delete(`/api/farms/${encodeURIComponent(id)}`); },
  submit: async (id: string): Promise<Farm> => (await apiClient.post<Farm>(`/api/farms/${encodeURIComponent(id)}/submit`, { acceptShare: true })).data,
};

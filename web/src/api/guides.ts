import { apiClient } from './index';
import type { Guide, GuideInput } from '../types/guide';

/** Learn & Field Guides. The server decides which guides a person may read or change. */
export const guidesApi = {
  list: async (): Promise<Guide[]> => (await apiClient.get<Guide[]>('/api/guides')).data,
  get: async (id: string): Promise<Guide> => (await apiClient.get<Guide>(`/api/guides/${id}`)).data,
  create: async (input: GuideInput): Promise<Guide> => (await apiClient.post<Guide>('/api/guides', input)).data,
  update: async (id: string, input: GuideInput): Promise<Guide> => (await apiClient.put<Guide>(`/api/guides/${id}`, input)).data,
  publish: async (id: string): Promise<Guide> => (await apiClient.post<Guide>(`/api/guides/${id}/publish`)).data,
  archive: async (id: string): Promise<Guide> => (await apiClient.post<Guide>(`/api/guides/${id}/archive`)).data,
};

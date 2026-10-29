import { apiClient } from './index';
import { withCache, clientCache } from '../utils/cache';
import type {
  CreateCropRequestPayload, Crop, CropInput, CropListItem, CropRequest, CropRequestStatus, UnmatchedPriceName,
} from '../types/crop';

/** The crops everyone can pick (retired ones are not included). */
export const cropApi = {
  list: async (): Promise<Crop[]> =>
    withCache('crops_active', async () => (await apiClient.get<Crop[]>('/api/crops')).data, 60_000),

  /** Staff: ask the Platform Admin to add a crop that is missing. */
  request: async (payload: CreateCropRequestPayload): Promise<CropRequest> =>
    (await apiClient.post<CropRequest>('/api/crop-requests', payload)).data,

  /** A team sees its own requests; the Platform Admin sees every municipality's. */
  listRequests: async (status?: CropRequestStatus): Promise<CropRequest[]> =>
    (await apiClient.get<CropRequest[]>('/api/crop-requests', { params: status ? { status } : undefined })).data,
};

/** Platform Admin: the catalog itself. */
export const catalogApi = {
  listAll: async (): Promise<CropListItem[]> => (await apiClient.get<CropListItem[]>('/api/platform/crops')).data,

  create: async (input: CropInput): Promise<Crop> => {
    const res = await apiClient.post<Crop>('/api/platform/crops', input);
    clientCache.invalidate('crops');
    return res.data;
  },

  update: async (id: string, input: CropInput): Promise<Crop> => {
    const res = await apiClient.put<Crop>(`/api/platform/crops/${id}`, input);
    clientCache.invalidate('crops');
    clientCache.invalidate('market_prices');
    return res.data;
  },

  retire: async (id: string): Promise<Crop> => {
    const res = await apiClient.put<Crop>(`/api/platform/crops/${id}/retire`);
    clientCache.invalidate('crops');
    return res.data;
  },

  reactivate: async (id: string): Promise<Crop> => {
    const res = await apiClient.put<Crop>(`/api/platform/crops/${id}/reactivate`);
    clientCache.invalidate('crops');
    return res.data;
  },

  pendingCount: async (): Promise<number> =>
    (await apiClient.get<{ count: number }>('/api/crop-requests/pending-count')).data.count,

  approve: async (id: string, body: CropInput & { linkCropId?: string; note?: string }): Promise<CropRequest> => {
    const res = await apiClient.put<CropRequest>(`/api/crop-requests/${id}/approve`, body);
    clientCache.invalidate('crops');
    return res.data;
  },

  reject: async (id: string, note: string): Promise<CropRequest> =>
    (await apiClient.put<CropRequest>(`/api/crop-requests/${id}/reject`, { note })).data,

  listUnmatched: async (): Promise<UnmatchedPriceName[]> =>
    (await apiClient.get<UnmatchedPriceName[]>('/api/platform/crops/unmatched')).data,

  assignUnmatched: async (name: string, cropId: string): Promise<number> => {
    const res = await apiClient.post<{ updated: number }>('/api/platform/crops/unmatched/assign', { name, cropId });
    clientCache.invalidate('market_prices');
    return res.data.updated;
  },
};

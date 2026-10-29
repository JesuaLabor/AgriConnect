import { apiClient } from './index';
import type { CreatePriceWatchPayload, PriceWatch, WatchDirection } from '../types/priceWatch';

/** A member's price alerts. */
export const priceWatchApi = {
  list: async (): Promise<PriceWatch[]> => (await apiClient.get<PriceWatch[]>('/api/price-watches')).data,

  follow: async (payload: CreatePriceWatchPayload): Promise<PriceWatch> =>
    (await apiClient.post<PriceWatch>('/api/price-watches', payload)).data,

  update: async (id: string, patch: { thresholdPct?: number; direction?: WatchDirection }): Promise<void> => {
    await apiClient.put(`/api/price-watches/${id}`, patch);
  },

  unfollow: async (id: string): Promise<void> => {
    await apiClient.delete(`/api/price-watches/${id}`);
  },
};

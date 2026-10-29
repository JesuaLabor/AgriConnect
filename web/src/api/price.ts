import { apiClient } from './index';
import { withCache, clientCache } from '../utils/cache';
import type {
  BulkPricePayload, BulkPriceResult, CreateMarketPricePayload, LatestPriceResponse, MarketPrice, PriceReference, UpdateMarketPricePayload,
} from '../types/price';

/** The server's "this price is far from the usual one" answer (HTTP 409), or null for any other error. */
export interface OutlierInfo { message: string; median: number; count: number; unit: string }
export const outlierOf = (err: any): OutlierInfo | null =>
  err?.response?.status === 409 && err.response.data?.code === 'price_outlier'
    ? { message: err.response.data.error, median: err.response.data.median, count: err.response.data.count, unit: err.response.data.unit }
    : null;

export interface PriceFilterOptions {
  cropId?: string;
  cropName?: string;
  tenantId?: string;
  region?: string;
  startDate?: string;
  endDate?: string;
}

export const priceApi = {
  listHistory: async (options?: PriceFilterOptions): Promise<MarketPrice[]> => {
    const params = new URLSearchParams();
    if (options?.cropId) params.append('cropId', options.cropId);
    if (options?.cropName) params.append('cropName', options.cropName);
    if (options?.tenantId) params.append('tenantId', options.tenantId);
    if (options?.region) params.append('region', options.region);
    if (options?.startDate) params.append('startDate', options.startDate);
    if (options?.endDate) params.append('endDate', options.endDate);

    const cacheKey = `market_prices_history_${params.toString()}`;
    return withCache(cacheKey, async () => {
      const res = await apiClient.get<MarketPrice[]>(`/api/market-prices?${params.toString()}`);
      return res.data;
    }, 60_000);
  },

  getLatestPrice: async (crop: { cropId?: string; cropName?: string }, region?: string): Promise<LatestPriceResponse> => {
    const params = new URLSearchParams();
    if (crop.cropId) params.append('cropId', crop.cropId);
    if (crop.cropName) params.append('cropName', crop.cropName);
    if (region) params.append('region', region);

    const cacheKey = `market_prices_latest_${params.toString()}`;
    return withCache(cacheKey, async () => {
      const res = await apiClient.get<LatestPriceResponse>(`/api/market-prices/latest?${params.toString()}`);
      return res.data;
    }, 60_000);
  },

  createRecord: async (payload: CreateMarketPricePayload): Promise<MarketPrice> => {
    const res = await apiClient.post<MarketPrice>('/api/market-prices', payload);
    clientCache.invalidate('market_prices');
    return res.data;
  },

  /** The usual price of a crop in a region, for the hint under the price field. */
  reference: async (cropId: string, unit: string, region: string): Promise<PriceReference> => {
    const params = new URLSearchParams({ cropId, unit, region });
    return withCache(`market_prices_reference_${params.toString()}`, async () => (await apiClient.get<PriceReference>(`/api/market-prices/reference?${params.toString()}`)).data, 60_000);
  },

  /** Record a market survey. Each row is saved, rejected or asks for confirmation on its own. */
  createBulk: async (payload: BulkPricePayload): Promise<BulkPriceResult[]> => {
    const res = await apiClient.post<{ results: BulkPriceResult[] }>('/api/market-prices/bulk', payload);
    clientCache.invalidate('market_prices');
    return res.data.results;
  },

  /** The team that recorded a price may correct it at any time; the change is audited and the record shows as edited. */
  updateRecord: async (id: string, payload: UpdateMarketPricePayload): Promise<MarketPrice> => {
    const res = await apiClient.put<MarketPrice>(`/api/market-prices/${id}`, payload);
    clientCache.invalidate('market_prices');
    return res.data;
  },

  /** Hides a record (it stays in the audit trail). The Platform Admin may do this too, but never edit. */
  deleteRecord: async (id: string, reason: string): Promise<void> => {
    await apiClient.delete(`/api/market-prices/${id}`, { data: { reason } });
    clientCache.invalidate('market_prices');
  },
};

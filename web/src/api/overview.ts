import { apiClient } from './index';
import type { PlatformOverview } from '../types/overview';

export const overviewApi = {
  get: async (): Promise<PlatformOverview> => (await apiClient.get<PlatformOverview>('/api/platform/overview')).data,
};

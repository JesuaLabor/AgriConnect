import { apiClient } from './index';
import type { FieldReport } from '../types/fieldReport';

// The outline is the farmer's location: it goes in the request body only (never a URL), and is not kept anywhere.
export const fieldReportApi = {
  // A reading takes 10 to 40 s, so the call may be cancelled and waits longer than the usual limit.
  analyze: async (polygon: [number, number][], signal?: AbortSignal): Promise<FieldReport> =>
    (await apiClient.post<FieldReport>('/api/field-report/analyze', { polygon }, { signal, timeout: 100_000 })).data,
};

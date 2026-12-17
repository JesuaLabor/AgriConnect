import { apiClient } from './index';
import type { RotationApplyPayload, RotationApplyResponse, RotationCropsResponse, RotationSuggestPayload, RotationSuggestResponse } from '../types/rotation';

export const rotationApi = {
  crops: async (): Promise<RotationCropsResponse> => (await apiClient.get<RotationCropsResponse>('/api/rotation-planner/crops')).data,
  suggest: async (payload: RotationSuggestPayload): Promise<RotationSuggestResponse> => (await apiClient.post<RotationSuggestResponse>('/api/rotation-planner/suggest', payload)).data,
  apply: async (payload: RotationApplyPayload): Promise<RotationApplyResponse> => (await apiClient.post<RotationApplyResponse>('/api/rotation-planner/apply', payload)).data,
};

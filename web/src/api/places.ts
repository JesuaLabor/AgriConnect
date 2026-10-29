import { apiClient } from './index';

/** A place written by hand that could not be matched to the PSGC, and how many records use it. */
export interface UnmatchedPlace {
  region: string;
  province: string;
  municipality: string;
  users: number;
  tenants: number;
  programs: number;
}

export const placesApi = {
  listUnmatched: async (): Promise<UnmatchedPlace[]> => (await apiClient.get<UnmatchedPlace[]>('/api/platform/places/unmatched')).data,

  /** Gives every record whose place is written exactly like `place` the PSGC place `locationCode`. */
  assign: async (place: Pick<UnmatchedPlace, 'region' | 'province' | 'municipality'>, locationCode: string): Promise<number> =>
    (await apiClient.post<{ updated: number }>('/api/platform/places/assign', { ...place, locationCode })).data.updated,
};

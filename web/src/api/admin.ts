import { apiClient } from './index';
import type { User } from '../types/auth';

export interface ListUsersParams {
  role?: string;
  status?: string;
  /** Text search on the server (name, email, place, phone). */
  q?: string;
  /** PSGC codes (never names): the Platform Admin narrows the list by place. */
  regionCode?: string;
  provinceCode?: string;
  municipalityCode?: string;
  barangayCode?: string;
  /** Paging: newest first, `before` is the id of the last account already shown. */
  limit?: number;
  before?: string;
}

export const adminApi = {
  listUsers: async (params?: ListUsersParams): Promise<User[]> => {
    const res = await apiClient.get<User[]>('/api/admin/users', { params });
    return res.data;
  },

  approveUser: async (userId: string): Promise<{ message: string }> => {
    const res = await apiClient.put<{ message: string }>(`/api/admin/users/${userId}/approve`);
    return res.data;
  },

  rejectUser: async (userId: string, reason: string): Promise<{ message: string }> => {
    const res = await apiClient.put<{ message: string }>(`/api/admin/users/${userId}/reject`, { reason });
    return res.data;
  },

  suspendUser: async (userId: string): Promise<{ message: string }> => {
    const res = await apiClient.put<{ message: string }>(`/api/admin/users/${userId}/suspend`);
    return res.data;
  },

  unsuspendUser: async (userId: string): Promise<{ message: string }> => {
    const res = await apiClient.put<{ message: string }>(`/api/admin/users/${userId}/unsuspend`);
    return res.data;
  },

  deleteUser: async (userId: string): Promise<{ message: string }> => {
    const res = await apiClient.delete<{ message: string }>(`/api/admin/users/${userId}`);
    return res.data;
  },
};

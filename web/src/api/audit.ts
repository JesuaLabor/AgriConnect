import { apiClient } from './index';
import type { AuditPage, AuditQuery } from '../types/audit';

export const auditApi = {
  list: async (params?: AuditQuery): Promise<AuditPage> => {
    const res = await apiClient.get<AuditPage>('/api/audit-logs', { params });
    return res.data;
  },
};

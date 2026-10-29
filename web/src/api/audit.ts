import { apiClient } from './index';
import type { AuditPage, AuditQuery } from '../types/audit';

export interface AuditExportResult {
  blob: Blob;
  filename: string;
  rows: number;
  truncated: boolean;
}

/** An error body arrives as a Blob when a download is requested; read its message. */
const exportError = async (e: any): Promise<string> => {
  const data = e?.response?.data;
  if (data instanceof Blob) {
    try {
      return JSON.parse(await data.text()).error || 'Could not export the audit trail.';
    } catch {
      /* not JSON */
    }
  }
  return e?.response?.data?.error || 'Could not export the audit trail.';
};

export const auditApi = {
  /** CSV of the entries in a date range (both dates required), with the same visibility and filters as the list. */
  exportCsv: async (params: AuditQuery): Promise<AuditExportResult> => {
    try {
      const res = await apiClient.get<Blob>('/api/audit-logs/export', { params, responseType: 'blob' });
      const disposition: string = res.headers['content-disposition'] || '';
      const filename = /filename="([^"]+)"/.exec(disposition)?.[1] || 'audit-trail.csv';
      return { blob: res.data, filename, rows: Number(res.headers['x-export-rows'] || 0), truncated: res.headers['x-export-truncated'] === 'true' };
    } catch (e) {
      throw new Error(await exportError(e));
    }
  },

  list: async (params?: AuditQuery): Promise<AuditPage> => {
    const res = await apiClient.get<AuditPage>('/api/audit-logs', { params });
    return res.data;
  },
};

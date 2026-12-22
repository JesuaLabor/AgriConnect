import { apiClient } from './index';
import type { User } from '../types/auth';
import type {
  CreateStaffPayload,
  CreateTenantPayload,
  InviteMemberPayload,
  InviteResult,
  TenantMe,
  TenantSummary,
  UpdateTenantPayload,
} from '../types/tenant';

export interface DataExport {
  blob: Blob;
  filename: string;
}

/** Reads the error of a failed file download (the body arrives as a Blob). */
const downloadError = async (e: any): Promise<string> => {
  const data = e?.response?.data;
  if (data instanceof Blob) {
    try {
      return JSON.parse(await data.text()).error || 'Could not export the data.';
    } catch {
      /* not JSON */
    }
  }
  return e?.response?.data?.error || 'Could not export the data.';
};

const download = async (url: string): Promise<DataExport> => {
  try {
    const res = await apiClient.get<Blob>(url, { responseType: 'blob' });
    const filename = /filename="([^"]+)"/.exec(String(res.headers['content-disposition'] || ''))?.[1] || 'data-export.zip';
    return { blob: res.data, filename };
  } catch (e: any) {
    throw new Error(await downloadError(e));
  }
};

/** Platform Admin: subscribing municipalities and cities. */
export const platformApi = {
  listTenants: async (): Promise<TenantSummary[]> => (await apiClient.get<TenantSummary[]>('/api/platform/tenants')).data,

  createTenant: async (payload: CreateTenantPayload): Promise<{ tenant: TenantSummary; admin?: InviteResult }> =>
    (await apiClient.post('/api/platform/tenants', payload)).data,

  updateTenant: async (id: string, payload: UpdateTenantPayload): Promise<TenantSummary> =>
    (await apiClient.put<TenantSummary>(`/api/platform/tenants/${id}`, payload)).data,

  setStatus: async (id: string, status: string, note?: string): Promise<TenantSummary> =>
    (await apiClient.put<TenantSummary>(`/api/platform/tenants/${id}/status`, { status, note })).data,

  listStaff: async (id: string): Promise<User[]> => (await apiClient.get<User[]>(`/api/platform/tenants/${id}/staff`)).data,

  exportData: (id: string): Promise<DataExport> => download(`/api/platform/tenants/${id}/export`),

  createAdmin: async (id: string, admin: { email: string; firstName: string; lastName: string; position?: string }): Promise<InviteResult> =>
    (await apiClient.post<InviteResult>(`/api/platform/tenants/${id}/admin`, admin)).data,

  resendInvite: async (userId: string): Promise<InviteResult> =>
    (await apiClient.post<InviteResult>(`/api/platform/invites/${userId}/resend`)).data,
};

/** A municipality's own team: staff and invitations. */
export const tenantApi = {
  me: async (): Promise<TenantMe> => (await apiClient.get<TenantMe>('/api/tenant/me')).data,

  exportData: (): Promise<DataExport> => download('/api/tenant/export'),

  setFarmTarget: async (days: number): Promise<void> => {
    await apiClient.put('/api/tenant/settings/farm-target', { days });
  },

  listStaff: async (): Promise<User[]> => (await apiClient.get<User[]>('/api/tenant/staff')).data,

  createStaff: async (payload: CreateStaffPayload): Promise<InviteResult> =>
    (await apiClient.post<InviteResult>('/api/tenant/staff', payload)).data,

  updateStaff: async (id: string, payload: { firstName?: string; lastName?: string; position?: string; preset?: string; permissions?: string[] }): Promise<User> =>
    (await apiClient.put<User>(`/api/tenant/staff/${id}`, payload)).data,

  listInvites: async (): Promise<User[]> => (await apiClient.get<User[]>('/api/tenant/invites')).data,

  invite: async (payload: InviteMemberPayload): Promise<InviteResult> =>
    (await apiClient.post<InviteResult>('/api/tenant/invites', payload)).data,

  // The batch runs on the server (up to 500 rows, it survives a restart); this waits for it and returns every row's outcome.
  bulkInvite: async (rows: InviteMemberPayload[]): Promise<InviteResult[]> => {
    const started = (await apiClient.post<{ id: string }>('/api/tenant/invites/bulk-jobs', { rows })).data;
    for (;;) {
      await new Promise((r) => setTimeout(r, 1500));
      const job = (await apiClient.get<{ state: string; results: InviteResult[] }>(`/api/tenant/invites/bulk-jobs/${started.id}`)).data;
      if (job.state === 'done') return job.results;
    }
  },

  resendInvite: async (userId: string): Promise<InviteResult> =>
    (await apiClient.post<InviteResult>(`/api/tenant/invites/${userId}/resend`)).data,
};

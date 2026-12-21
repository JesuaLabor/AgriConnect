import { apiClient } from './index';
import { withCache, clientCache } from '../utils/cache';
import type {
  CreateProgramPayload,
  GovernmentProgram,
  ProgramApplication,
  ReviewApplicationPayload,
  SubmitApplicationPayload,
} from '../types/program';

// Beneficiary-list PDFs can be large and users may be on slow mobile data, so they get a long timeout
// instead of the 15 s default of apiClient.
const LIST_TRANSFER_TIMEOUT_MS = 5 * 60 * 1000;

/**
 * Reads the server's error message from a failed request. With responseType 'blob' the error body is a
 * Blob, so it has to be decoded first.
 */
export async function requestErrorMessage(err: any, fallback: string): Promise<string> {
  const data = err?.response?.data;
  try {
    if (data instanceof Blob) {
      return JSON.parse(await data.text())?.error || fallback;
    }
  } catch {
    return fallback;
  }
  return data?.error || fallback;
}

/**
 * Message for a failed list upload. A file far above the server's size limit makes the server drop the
 * connection while the browser is still sending, so there is no response to read; say what likely happened.
 */
export function listUploadErrorMessage(err: any): string {
  if (err?.response?.data?.error) return err.response.data.error;
  return 'The upload was interrupted. If the PDF is large, it may be above the allowed size (10 MB by default): compress it or export a text PDF, then try again.';
}

export const programApi = {
  /** `municipalityCode` is a PSGC city or municipality code. */
  listPrograms: async (status?: string, municipalityCode?: string, exact?: boolean): Promise<GovernmentProgram[]> => {
    const params = new URLSearchParams();
    if (status) params.append('status', status);
    if (municipalityCode) params.append('municipalityCode', municipalityCode);
    if (exact) params.append('exact', 'true');

    const cacheKey = `gov_programs_${params.toString()}`;
    return withCache(cacheKey, async () => {
      const res = await apiClient.get<GovernmentProgram[]>(`/api/programs?${params.toString()}`);
      return res.data;
    }, 60_000);
  },

  getProgramByID: async (id: string): Promise<GovernmentProgram> => {
    return withCache(`gov_program_${id}`, async () => {
      const res = await apiClient.get<GovernmentProgram>(`/api/programs/${id}`);
      return res.data;
    }, 60_000);
  },

  createProgram: async (payload: CreateProgramPayload): Promise<GovernmentProgram> => {
    const res = await apiClient.post<GovernmentProgram>('/api/programs', payload);
    clientCache.invalidate('gov_program');
    return res.data;
  },

  updateProgramStatus: async (id: string, status: 'open' | 'closed'): Promise<void> => {
    await apiClient.put(`/api/programs/${id}/status`, { status });
    clientCache.invalidate('gov_program');
  },

  /** The team's unpublished programs (never part of the public list). */
  listDrafts: async (): Promise<GovernmentProgram[]> => (await apiClient.get<GovernmentProgram[]>('/api/programs/drafts')).data,

  /** Publishing a draft is the status route with "open". */
  publishDraft: async (id: string): Promise<void> => {
    await apiClient.put(`/api/programs/${id}/status`, { status: 'open' });
    clientCache.invalidate('gov_program');
  },

  deleteDraft: async (id: string): Promise<void> => {
    await apiClient.delete(`/api/programs/${id}`);
    clientCache.invalidate('gov_program');
  },

  submitApplication: async (programId: string, payload: SubmitApplicationPayload): Promise<ProgramApplication> => {
    const res = await apiClient.post<ProgramApplication>(`/api/programs/${programId}/applications`, payload);
    return res.data;
  },

  listMyApplications: async (): Promise<ProgramApplication[]> => {
    const res = await apiClient.get<ProgramApplication[]>('/api/programs/applications/my');
    return res.data;
  },

  listProgramApplications: async (programId: string, page?: { limit?: number; before?: string }): Promise<ProgramApplication[]> => {
    const res = await apiClient.get<ProgramApplication[]>(`/api/programs/${programId}/applications`, { params: page });
    return res.data;
  },

  reviewApplication: async (appId: string, payload: ReviewApplicationPayload): Promise<void> => {
    await apiClient.put(`/api/programs/applications/${appId}/status`, payload);
  },

  uploadList: async (programId: string, file: File): Promise<GovernmentProgram> => {
    const formData = new FormData();
    formData.append('file', file);
    const res = await apiClient.put<GovernmentProgram>(`/api/programs/${programId}/list`, formData, {
      headers: { 'Content-Type': 'multipart/form-data' },
      timeout: LIST_TRANSFER_TIMEOUT_MS,
    });
    clientCache.invalidate('gov_program');
    return res.data;
  },

  // Not cached: the file is private to the logged-in user.
  downloadList: async (programId: string): Promise<Blob> => {
    const res = await apiClient.get<Blob>(`/api/programs/${programId}/list`, {
      responseType: 'blob',
      timeout: LIST_TRANSFER_TIMEOUT_MS,
    });
    return new Blob([res.data], { type: 'application/pdf' });
  },

  removeList: async (programId: string): Promise<void> => {
    await apiClient.delete(`/api/programs/${programId}/list`);
    clientCache.invalidate('gov_program');
  },
};

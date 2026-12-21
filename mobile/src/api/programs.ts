import { apiClient } from './index';
import type { GovernmentProgram, ProgramApplication, SubmitApplicationPayload } from '../types/program';

const LIST_TRANSFER_TIMEOUT_MS = 5 * 60 * 1000;

export const programsApi = {
  list: async (): Promise<GovernmentProgram[]> => (await apiClient.get<GovernmentProgram[]>('/api/programs')).data,
  myApplications: async (): Promise<ProgramApplication[]> => (await apiClient.get<ProgramApplication[]>('/api/programs/applications/my')).data,
  apply: async (programId: string, p: SubmitApplicationPayload): Promise<ProgramApplication> =>
    (await apiClient.post<ProgramApplication>(`/api/programs/${encodeURIComponent(programId)}/applications`, p)).data,
  /** A private file: never cached or prefetched; the caller turns it into a Blob URL and releases it. */
  downloadList: async (programId: string): Promise<Blob> => {
    const res = await apiClient.get<Blob>(`/api/programs/${encodeURIComponent(programId)}/list`, { responseType: 'blob', timeout: LIST_TRANSFER_TIMEOUT_MS });
    return new Blob([res.data], { type: 'application/pdf' });
  },
};

/** The server's reason from a failed call (a Blob body is decoded), or ''. */
export async function reasonOf(err: unknown): Promise<string> {
  const data = (err as { response?: { data?: unknown } })?.response?.data;
  try {
    if (data instanceof Blob) return String(JSON.parse(await data.text())?.error ?? '');
  } catch { return ''; }
  const e = (data as { error?: unknown } | undefined)?.error;
  return typeof e === 'string' ? e : '';
}

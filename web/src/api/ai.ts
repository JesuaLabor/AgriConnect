import { apiClient, getAccessToken, refreshSession } from './index';
import type {
  AiActionResult, AiConversation, AiMessage, AiPlatformState, AiSettings, AiSettingsPayload, AiStatus, AiStreamEvent, AiTestResult, AiUsage,
} from '../types/ai';

/** A connection to an AI provider: the Municipal/City Admin's own, or (platform = true) the Platform Admin's. */
export const aiSettingsApiFor = (platform: boolean) => {
  const base = platform ? '/api/platform/ai' : '/api/tenant/ai';
  return {
    get: async (): Promise<AiSettings> => (await apiClient.get<AiSettings>(`${base}/settings`)).data,
    save: async (payload: AiSettingsPayload): Promise<AiSettings> => (await apiClient.put<AiSettings>(`${base}/settings`, payload)).data,
    test: async (): Promise<AiTestResult> => (await apiClient.post<AiTestResult>(`${base}/test`)).data,
    remove: async (): Promise<void> => {
      await apiClient.delete(`${base}/settings`);
    },
    usage: async (): Promise<AiUsage> => (await apiClient.get<AiUsage>(`${base}/usage`)).data,
  };
};

/** Platform Admin: the switch for one municipality's assistant (no key, no conversations). */
export const aiPlatformApi = {
  state: async (tenantId: string): Promise<AiPlatformState> => (await apiClient.get<AiPlatformState>(`/api/platform/tenants/${tenantId}/ai`)).data,
  setDisabled: async (tenantId: string, disabled: boolean): Promise<AiPlatformState> =>
    (await apiClient.put<AiPlatformState>(`/api/platform/tenants/${tenantId}/ai`, { disabled })).data,
};

export const aiApi = {
  status: async (): Promise<AiStatus> => (await apiClient.get<AiStatus>('/api/ai/status')).data,
  conversations: async (): Promise<AiConversation[]> => (await apiClient.get<AiConversation[]>('/api/ai/conversations')).data,
  messages: async (id: string): Promise<AiMessage[]> => (await apiClient.get<AiMessage[]>(`/api/ai/conversations/${id}`)).data,
  remove: async (id: string): Promise<void> => {
    await apiClient.delete(`/api/ai/conversations/${id}`);
  },
  /** Where a proposed write stands (an old answer in the history may be answered, cancelled or expired by now). */
  actionStatus: async (id: string): Promise<AiActionResult> => (await apiClient.get<AiActionResult>(`/api/ai/actions/${id}`)).data,
  /** The person pressed Confirm: the server runs what it stored (the browser sends only the id). */
  confirmAction: async (id: string): Promise<AiActionResult> => (await apiClient.post<AiActionResult>(`/api/ai/actions/${id}/confirm`)).data,
  cancelAction: async (id: string): Promise<AiActionResult> => (await apiClient.post<AiActionResult>(`/api/ai/actions/${id}/cancel`)).data,
  /** Members: accept the notice about sending their questions to the municipality's AI provider. */
  acceptConsent: async (): Promise<void> => {
    await apiClient.post('/api/ai/consent');
  },
  /** Members: withdraw consent; every conversation of theirs is deleted. */
  withdrawConsent: async (): Promise<void> => {
    await apiClient.delete('/api/ai/consent');
  },
};

/** Reads the server-sent events of one chat message. axios cannot stream, so this uses fetch. */
export async function streamChat(
  body: { conversationId?: string; message: string },
  onEvent: (e: AiStreamEvent) => void,
  signal: AbortSignal,
): Promise<void> {
  const base = apiClient.defaults.baseURL ?? '';
  const open = (token: string | null) => fetch(`${base}/api/ai/chat`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', ...(token ? { Authorization: `Bearer ${token}` } : {}) },
    body: JSON.stringify(body),
    signal,
  });
  let res = await open(getAccessToken());
  if (res.status === 401 && (res.headers.get('www-authenticate') ?? '').includes('invalid_token')) {
    res = await open((await refreshSession()).token); // the access token expired while the assistant drawer was open
  }
  if (!res.ok || !res.body) {
    let message = 'The assistant could not answer.';
    try {
      message = (await res.json()).error || message;
    } catch {
      /* not JSON */
    }
    throw new Error(message);
  }
  const reader = res.body.getReader();
  const decoder = new TextDecoder();
  let buffer = '';
  for (;;) {
    const { value, done } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true });
    let cut: number;
    while ((cut = buffer.indexOf('\n\n')) >= 0) {
      const block = buffer.slice(0, cut);
      buffer = buffer.slice(cut + 2);
      let event = '';
      let data = '';
      for (const line of block.split('\n')) {
        if (line.startsWith('event:')) event = line.slice(6).trim();
        else if (line.startsWith('data:')) data += line.slice(5).trim();
      }
      if (!event || !data) continue;
      try {
        const parsed = JSON.parse(data);
        if (event === 'conversation') onEvent({ type: 'conversation', id: parsed.id });
        else if (event === 'delta') onEvent({ type: 'delta', text: parsed.text });
        else if (event === 'tool') onEvent({ type: 'tool', label: parsed.label });
        else if (event === 'action') onEvent({ type: 'action', action: parsed });
        else if (event === 'done') onEvent({ type: 'done', conversationId: parsed.conversationId, tokens: parsed.tokens });
        else if (event === 'error') onEvent({ type: 'error', message: parsed.message });
      } catch {
        /* a damaged event is skipped */
      }
    }
  }
}

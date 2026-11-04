import { apiClient, getToken, refreshSession } from './index';

export interface AiStatus { available: boolean; member?: boolean; needsConsent?: boolean; notice?: string; reason?: string }
export interface AiConversation { id: string; title: string; updatedAt: string }
export interface AiMessage { role: 'user' | 'assistant'; text: string; tools?: string[] }
export type AiEvent =
  | { type: 'conversation'; id: string }
  | { type: 'delta'; text: string }
  | { type: 'tool'; label: string }
  | { type: 'done' }
  | { type: 'error'; message: string };

/** The assistant for farmers, buyers and suppliers (the same endpoints as the web app; only the smaller member assistant is on the phone). */
export const aiApi = {
  status: async (): Promise<AiStatus> => (await apiClient.get<AiStatus>('/api/ai/status')).data,
  conversations: async (): Promise<AiConversation[]> => (await apiClient.get<AiConversation[]>('/api/ai/conversations')).data ?? [],
  messages: async (id: string): Promise<AiMessage[]> => (await apiClient.get<AiMessage[]>(`/api/ai/conversations/${encodeURIComponent(id)}`)).data ?? [],
  remove: async (id: string): Promise<void> => { await apiClient.delete(`/api/ai/conversations/${encodeURIComponent(id)}`); },
  acceptConsent: async (): Promise<void> => { await apiClient.post('/api/ai/consent'); },
  /** Withdraws consent; every conversation of the person is deleted. */
  withdrawConsent: async (): Promise<void> => { await apiClient.delete('/api/ai/consent'); },
};

/** Sends one message and reads the server-sent events of the answer. axios cannot stream, so this uses fetch. */
export async function streamChat(body: { conversationId?: string; message: string }, onEvent: (e: AiEvent) => void, signal: AbortSignal): Promise<void> {
  const base = apiClient.defaults.baseURL ?? '';
  const open = (token: string | null) => fetch(`${base}/api/ai/chat`, {
    method: 'POST',
    credentials: 'omit', // the access token is sent as a header; the refresh cookie is not needed here
    headers: { 'Content-Type': 'application/json', ...(token ? { Authorization: `Bearer ${token}` } : {}) },
    body: JSON.stringify(body),
    signal,
  });
  let res = await open(getToken());
  if (res.status === 401 && (res.headers.get('www-authenticate') ?? '').includes('invalid_token')) {
    res = await open((await refreshSession()).token); // the access token expired while the screen was open
  }
  if (!res.ok || !res.body) {
    let message = 'The assistant could not answer.';
    try { message = (await res.json()).error || message; } catch { /* not JSON */ }
    const err = new Error(message) as Error & { status?: number };
    err.status = res.status;
    throw err;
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
        const p = JSON.parse(data);
        if (event === 'conversation') onEvent({ type: 'conversation', id: p.id });
        else if (event === 'delta') onEvent({ type: 'delta', text: p.text });
        else if (event === 'tool') onEvent({ type: 'tool', label: p.label });
        else if (event === 'done') onEvent({ type: 'done' });
        else if (event === 'error') onEvent({ type: 'error', message: p.message });
        // "action" events open web pages (buttons); the phone app does not show them
      } catch { /* a damaged event is skipped */ }
    }
  }
}

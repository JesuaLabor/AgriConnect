import { apiClient } from './index';

export interface ChatContext { type: 'produce' | 'supply' | 'produce_order' | 'supply_order' | 'general'; referenceId?: string; title?: string; image?: string; price?: number; unit?: string; status?: string }
export interface Participant { userId: string; name: string; role: string; photoUrl?: string; position?: string }
export interface Conversation {
  id: string; participantIds: string[]; participants: Participant[]; context?: ChatContext;
  lastMessage?: { senderId: string; content: string; createdAt: string }; unreadCounts: Record<string, number>; updatedAt: string;
}
export interface ChatMessage { id: string; conversationId: string; senderId: string; senderName: string; content: string; isRead: boolean; createdAt: string }

/** One-to-one chat (the same endpoints as the web app). A paged call returns the newest page, oldest first within it. */
export const chatApi = {
  open: async (recipientId: string, context?: ChatContext): Promise<Conversation> => (await apiClient.post<Conversation>('/api/chat/conversations', { recipientId, context })).data,
  list: async (): Promise<Conversation[]> => (await apiClient.get<Conversation[]>('/api/chat/conversations')).data ?? [],
  get: async (id: string): Promise<Conversation> => (await apiClient.get<Conversation>(`/api/chat/conversations/${encodeURIComponent(id)}`)).data,
  messages: async (id: string, before?: string): Promise<ChatMessage[]> =>
    (await apiClient.get<ChatMessage[]>(`/api/chat/conversations/${encodeURIComponent(id)}/messages`, { params: { limit: 30, ...(before ? { before } : {}) } })).data ?? [],
  send: async (id: string, content: string): Promise<ChatMessage> => (await apiClient.post<ChatMessage>(`/api/chat/conversations/${encodeURIComponent(id)}/messages`, { content })).data,
  markRead: async (id: string): Promise<void> => { await apiClient.put(`/api/chat/conversations/${encodeURIComponent(id)}/read`); },
  unread: async (): Promise<number> => (await apiClient.get<{ unreadCount: number }>('/api/chat/unread-count')).data.unreadCount,
};

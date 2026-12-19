import { http } from "./http";
import type { ConversationDTO, MessageDTO, PageResult, SyncItem, SyncResult } from "@/types";

export interface SendMessagePayload {
  clientMsgId: string;
  msgType: number;
  content: unknown;
  replyToId?: number;
}

export const conversationApi = {
  listConversations(cursor = "", limit?: number): Promise<PageResult<ConversationDTO>> {
    const query = new URLSearchParams();
    if (cursor) query.set("cursor", cursor);
    if (limit !== undefined) query.set("limit", String(limit));
    const suffix = query.toString();
    return http.get<PageResult<ConversationDTO>>(`/conversations${suffix ? `?${suffix}` : ""}`);
  },
  createSingle(peerUserId: number): Promise<{ conversationId: number }> {
    return http.post<{ conversationId: number }>("/conversations/single", { peerUserId });
  },
  listMessages(conversationId: number, beforeSeq?: number, limit?: number): Promise<PageResult<MessageDTO>> {
    const query = new URLSearchParams();
    if (beforeSeq !== undefined) query.set("beforeSeq", String(beforeSeq));
    if (limit !== undefined) query.set("limit", String(limit));
    const suffix = query.toString();
    return http.get<PageResult<MessageDTO>>(`/conversations/${conversationId}/messages${suffix ? `?${suffix}` : ""}`);
  },
  sync(items: SyncItem[]): Promise<{ items: SyncResult[] }> {
    return http.post<{ items: SyncResult[] }>("/conversations/sync", { items });
  },
  sendMessage(conversationId: number, payload: SendMessagePayload): Promise<MessageDTO> {
    return http.post<MessageDTO>(`/conversations/${conversationId}/messages`, payload);
  },
  markRead(conversationId: number, readSeq: number): Promise<{ readSeq: number }> {
    return http.post<{ readSeq: number }>(`/conversations/${conversationId}/read`, { readSeq });
  },
  pin(conversationId: number, pinned: boolean): Promise<{ conversationId: number; pinned: boolean; pinnedAt: number }> {
    return http.put<{ conversationId: number; pinned: boolean; pinnedAt: number }>(
      `/conversations/${conversationId}/pin`,
      { pinned }
    );
  },
  recall(messageId: number): Promise<{ messageId: number; recalledAt: number }> {
    return http.post<{ messageId: number; recalledAt: number }>(`/messages/${messageId}/recall`);
  },
  editMessage(messageId: number, content: { text: string }): Promise<MessageDTO> {
    return http.post<MessageDTO>(`/messages/${messageId}/edit`, { content });
  },
  getMessage(messageId: number): Promise<MessageDTO> {
    return http.get<MessageDTO>(`/messages/${messageId}`);
  },
  forwardMessage(messageId: number, payload: { conversationId: number; clientMsgId: string }): Promise<MessageDTO> {
    return http.post<MessageDTO>(`/messages/${messageId}/forward`, payload);
  },
  deleteConversation(conversationId: number): Promise<Record<string, never>> {
    return http.delete<Record<string, never>>(`/conversations/${conversationId}`);
  }
};
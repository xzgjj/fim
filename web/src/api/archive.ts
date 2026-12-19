import { http } from "@/api/http";
import type { ChatFileDTO, FavoriteDTO, PageResult } from "@/types";

export interface ChatFileQuery {
  conversationId?: number;
  keyword?: string;
  beforeId?: number;
  limit?: number;
}

/** 聊天文件：只包含图片/文件/语音/视频四类消息，按消息 id 倒序分页。 */
export function listChatFiles(query: ChatFileQuery = {}): Promise<PageResult<ChatFileDTO>> {
  const params = new URLSearchParams();
  if (query.conversationId) params.set("conversationId", String(query.conversationId));
  if (query.keyword) params.set("keyword", query.keyword);
  if (query.beforeId) params.set("beforeId", String(query.beforeId));
  if (query.limit) params.set("limit", String(query.limit));
  const suffix = params.toString();
  return http.get<PageResult<ChatFileDTO>>(`/chat-files${suffix ? `?${suffix}` : ""}`);
}

export function listFavorites(cursor = 0, limit?: number): Promise<PageResult<FavoriteDTO>> {
  const params = new URLSearchParams();
  if (cursor) params.set("cursor", String(cursor));
  if (limit) params.set("limit", String(limit));
  const suffix = params.toString();
  return http.get<PageResult<FavoriteDTO>>(`/favorites${suffix ? `?${suffix}` : ""}`);
}

/** 收藏一条消息：内容由服务端按消息快照写入，重复收藏幂等。 */
export function addFavorite(messageId: number): Promise<{ favorite: FavoriteDTO }> {
  return http.post<{ favorite: FavoriteDTO }>("/favorites", { messageId });
}

export function removeFavorite(favoriteId: number): Promise<{ favoriteId: number }> {
  return http.delete<{ favoriteId: number }>(`/favorites/${favoriteId}`);
}
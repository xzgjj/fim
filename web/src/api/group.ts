import { http } from "./http";
import type { GroupDTO, GroupMemberDTO, GroupNoticeDTO, JoinRequestDTO } from "@/types/social";

export interface ListResult<T> {
  items: T[];
  hasMore: boolean;
}

export interface CreateGroupPayload {
  name: string;
  avatarFileId?: number;
  memberIds: number[];
}

export interface UpdateGroupPayload {
  name?: string;
  avatarFileId?: number;
}

export const groupApi = {
  create(payload: CreateGroupPayload): Promise<{ group: GroupDTO }> {
    return http.post<{ group: GroupDTO }>("/groups", payload);
  },
  get(groupId: number): Promise<{ group: GroupDTO }> {
    return http.get<{ group: GroupDTO }>(`/groups/${groupId}`);
  },
  update(groupId: number, payload: UpdateGroupPayload): Promise<{ group: GroupDTO }> {
    return http.put<{ group: GroupDTO }>(`/groups/${groupId}`, payload);
  },
  disband(groupId: number): Promise<Record<string, never>> {
    return http.delete<Record<string, never>>(`/groups/${groupId}`);
  },
  mine(type: "created" | "joined", page = 1, pageSize?: number): Promise<ListResult<GroupDTO>> {
    const query = new URLSearchParams({ type, page: String(page) });
    if (pageSize !== undefined) query.set("pageSize", String(pageSize));
    return http.get<ListResult<GroupDTO>>(`/groups/mine?${query.toString()}`);
  },
  search(keyword: string, limit?: number): Promise<{ items: GroupDTO[] }> {
    const query = new URLSearchParams({ keyword });
    if (limit !== undefined) query.set("limit", String(limit));
    return http.get<{ items: GroupDTO[] }>(`/groups/search?${query.toString()}`);
  },
  members(groupId: number, keyword = "", page = 1, pageSize?: number): Promise<ListResult<GroupMemberDTO>> {
    const query = new URLSearchParams({ keyword, page: String(page) });
    if (pageSize !== undefined) query.set("pageSize", String(pageSize));
    return http.get<ListResult<GroupMemberDTO>>(`/groups/${groupId}/members?${query.toString()}`);
  },
  invite(groupId: number, userIds: number[]): Promise<{ added: number }> {
    return http.post<{ added: number }>(`/groups/${groupId}/members`, { userIds });
  },
  kick(groupId: number, userId: number): Promise<Record<string, never>> {
    return http.delete<Record<string, never>>(`/groups/${groupId}/members/${userId}`);
  },
  leave(groupId: number): Promise<Record<string, never>> {
    return http.post<Record<string, never>>(`/groups/${groupId}/leave`);
  },
  setRole(groupId: number, userId: number, role: number): Promise<Record<string, never>> {
    return http.put<Record<string, never>>(`/groups/${groupId}/members/${userId}/role`, { role });
  },
  muteMember(groupId: number, userId: number, muted: boolean, minutes = 0): Promise<Record<string, never>> {
    return http.put<Record<string, never>>(`/groups/${groupId}/members/${userId}/mute`, { muted, minutes });
  },
  muteAll(groupId: number, enabled: boolean): Promise<Record<string, never>> {
    return http.put<Record<string, never>>(`/groups/${groupId}/mute-all`, { enabled });
  },
  applyJoin(groupId: number, message: string): Promise<{ requestId: number }> {
    return http.post<{ requestId: number }>(`/groups/${groupId}/join-requests`, { message });
  },
  joinRequests(type: "received" | "sent" = "received", page = 1, pageSize?: number): Promise<ListResult<JoinRequestDTO>> {
    const query = new URLSearchParams({ type, page: String(page) });
    if (pageSize !== undefined) query.set("pageSize", String(pageSize));
    return http.get<ListResult<JoinRequestDTO>>(`/groups/join-requests?${query.toString()}`);
  },
  handleJoinRequest(requestId: number, action: "accept" | "reject"): Promise<{ requestId: number; status: number }> {
    return http.post<{ requestId: number; status: number }>(`/groups/join-requests/${requestId}/handle`, { action });
  },
  publishNotice(groupId: number, content: string): Promise<{ notice: GroupNoticeDTO }> {
    return http.post<{ notice: GroupNoticeDTO }>(`/groups/${groupId}/notices`, { content });
  },
  updateNotice(groupId: number, noticeId: number, content: string): Promise<{ notice: GroupNoticeDTO }> {
    return http.put<{ notice: GroupNoticeDTO }>(`/groups/${groupId}/notices/${noticeId}`, { content });
  },
  deleteNotice(groupId: number, noticeId: number): Promise<Record<string, never>> {
    return http.delete<Record<string, never>>(`/groups/${groupId}/notices/${noticeId}`);
  },
  notices(groupId: number, page = 1, pageSize?: number): Promise<ListResult<GroupNoticeDTO>> {
    const query = new URLSearchParams({ page: String(page) });
    if (pageSize !== undefined) query.set("pageSize", String(pageSize));
    return http.get<ListResult<GroupNoticeDTO>>(`/groups/${groupId}/notices?${query.toString()}`);
  }
};
/** 群头像短期签名地址（仅群成员可取）。 */
export function groupAvatar(groupId: number): Promise<{ fileId: number; url: string; expiresAt: number }> {
  return http.get<{ fileId: number; url: string; expiresAt: number }>(`/groups/${groupId}/avatar`);
}

import { http } from "./http";
import type { FriendDTO, FriendRequestDTO, PublicUserDTO } from "@/types/social";

export interface FriendListResult {
  items: FriendDTO[];
  hasMore: boolean;
}

export interface FriendRequestListResult {
  items: FriendRequestDTO[];
  hasMore: boolean;
}

export const friendApi = {
  list(page = 1, pageSize?: number): Promise<FriendListResult> {
    const query = new URLSearchParams({ page: String(page) });
    if (pageSize !== undefined) query.set("pageSize", String(pageSize));
    return http.get<FriendListResult>(`/friends?${query.toString()}`);
  },
  requests(type: "received" | "sent" = "received", page = 1, pageSize?: number): Promise<FriendRequestListResult> {
    const query = new URLSearchParams({ type, page: String(page) });
    if (pageSize !== undefined) query.set("pageSize", String(pageSize));
    return http.get<FriendRequestListResult>(`/friends/requests?${query.toString()}`);
  },
  apply(toUserId: number, message: string): Promise<{ requestId: number }> {
    return http.post<{ requestId: number }>("/friends/apply", { toUserId, message });
  },
  handle(requestId: number, action: "accept" | "reject"): Promise<{ requestId: number; status: number }> {
    return http.post<{ requestId: number; status: number }>(`/friends/requests/${requestId}/handle`, { action });
  },
  cancel(requestId: number): Promise<Record<string, never>> {
    return http.post<Record<string, never>>(`/friends/requests/${requestId}/cancel`);
  },
  remove(friendId: number): Promise<Record<string, never>> {
    return http.delete<Record<string, never>>(`/friends/${friendId}`);
  },
  block(userId: number): Promise<Record<string, never>> {
    return http.post<Record<string, never>>(`/users/${userId}/block`);
  },
  unblock(userId: number): Promise<Record<string, never>> {
    return http.delete<Record<string, never>>(`/users/${userId}/block`);
  }
};

export type { PublicUserDTO };
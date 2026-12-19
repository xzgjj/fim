import { http } from "./http";
import type { PresenceState, UserDTO } from "@/types";
import type { PublicUserDTO } from "@/types/social";

export interface AvatarAccess {
  fileId: number;
  url: string;
  expiresAt: number;
}

export interface UpdateMePayload {
  nickname?: string;
  signature?: string;
  avatarFileId?: number;
  gender?: number;
}

export const userApi = {
  me(): Promise<UserDTO> {
    return http.get<UserDTO>("/users/me");
  },
  get(userId: number): Promise<PublicUserDTO> {
    return http.get<PublicUserDTO>(`/users/${userId}`);
  },
  updateMe(payload: UpdateMePayload): Promise<UserDTO> {
    return http.put<UserDTO>("/users/me", payload);
  },
  search(keyword: string, limit?: number): Promise<{ items: PublicUserDTO[] }> {
    const query = new URLSearchParams({ keyword });
    if (limit !== undefined) query.set("limit", String(limit));
    return http.get<{ items: PublicUserDTO[] }>(`/users/search?${query.toString()}`);
  },
  presence(userId: number): Promise<PresenceState> {
    return http.get<PresenceState>(`/users/${userId}/presence`);
  },
  avatar(userId: number): Promise<AvatarAccess> {
    return http.get<AvatarAccess>(`/users/${userId}/avatar`);
  }
};
import { http } from "./http";
import type { PresenceState, UserDTO } from "@/types";

export const userApi = {
  me(): Promise<UserDTO> {
    return http.get<UserDTO>("/users/me");
  },
  get(userId: number): Promise<UserDTO> {
    return http.get<UserDTO>(`/users/${userId}`);
  },
  presence(userId: number): Promise<PresenceState> {
    return http.get<PresenceState>(`/users/${userId}/presence`);
  }
};
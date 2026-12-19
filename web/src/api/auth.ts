import { http } from "./http";
import type { LoginResult, RefreshResult, SessionDTO, WsTicket } from "@/types";

export const authApi = {
  register(
    account: string,
    password: string,
    nickname: string,
    deviceId: string
  ): Promise<{ userId: number }> {
    return http.post<{ userId: number }>(
      "/auth/register",
      { account, password, nickname },
      { skipAuthRefresh: true, headers: { "X-Device-Id": deviceId } }
    );
  },
  login(account: string, password: string, deviceId: string, deviceName: string): Promise<LoginResult> {
    return http.post<LoginResult>(
      "/auth/login",
      { account, password, deviceId, deviceName },
      { skipAuthRefresh: true, headers: { "X-Device-Id": deviceId } }
    );
  },
  refresh(refreshToken: string, deviceId: string): Promise<RefreshResult> {
    return http.post<RefreshResult>(
      "/auth/refresh",
      { refreshToken, deviceId },
      { skipAuthRefresh: true, headers: { "X-Device-Id": deviceId } }
    );
  },
  logout(): Promise<Record<string, never>> {
    return http.post<Record<string, never>>("/auth/logout");
  },
  wsTicket(): Promise<WsTicket> {
    return http.post<WsTicket>("/auth/ws-ticket");
  },
  /** 列出该账号当前有效的登录设备（多端登录会话管理）。 */
  listSessions(): Promise<{ items: SessionDTO[] }> {
    return http.get<{ items: SessionDTO[] }>("/auth/sessions");
  },
  /** 踢下线指定设备上的会话。 */
  kickSession(deviceId: string): Promise<Record<string, never>> {
    return http.delete<Record<string, never>>(`/auth/sessions/${encodeURIComponent(deviceId)}`);
  }
};
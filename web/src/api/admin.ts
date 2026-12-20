import { http } from "@/api/http";

export interface AdminProfile {
  adminId: number;
  username: string;
  role: string;
  mustChangePassword?: boolean;
}

export interface AdminSession {
  token: string;
  expiresIn: number;
  admin: AdminProfile;
}

export interface AdminUser {
  userId: number;
  account: string;
  nickname: string;
  status: number;
  createdAt: number;
}

export interface AdminGroup {
  groupId: number;
  groupNo: string;
  name: string;
  memberCount: number;
  status: number;
  ownerId: number;
}

export interface AdminStatsOverview {
  totalUsers: number;
  totalGroups: number;
  todayNewUsers: number;
  todayActiveUsers: number;
  todayMessages: number;
  todayFiles: number;
  todayRecalls: number;
  onlineConnections: number;
}

export interface AdminStatDaily {
  date: string;
  newUsers: number;
  activeUsers: number;
  messages: number;
  groups: number;
  files: number;
  recalls: number;
}

export interface AdminConfigItem {
  key: string;
  value: unknown;
  description: string;
  updatedBy: number;
  updatedAt: number;
}

export interface AdminAnnouncement {
  id: number;
  title: string;
  content: string;
  status: number;
  publisherId: number;
  publishedAt: number;
  createdAt: number;
  updatedAt: number;
}

export interface AdminLogItem {
  eventId: string;
  category: string;
  service: string;
  level: string;
  eventType: string;
  traceId: string;
  userId: number;
  source: string;
  detail: Record<string, unknown>;
  occurredAt: number;
}

export interface Page<T> {
  items: T[];
  total: number;
  hasMore: boolean;
}

let adminToken = "";

export function setAdminToken(token: string): void {
  adminToken = token;
}

function authOptions() {
  return {
    skipAuthRefresh: true,
    adminAuth: true,
    headers: adminToken ? { Authorization: `Bearer ${adminToken}` } : undefined
  };
}

export function adminLogin(username: string, password: string): Promise<AdminSession> {
  return http.post<AdminSession>("admin/login", { username, password }, { skipAuthRefresh: true });
}

export function adminChangePassword(oldPassword: string, newPassword: string): Promise<AdminSession> {
  return http.post<AdminSession>("admin/password", { oldPassword, newPassword }, authOptions());
}

export function listUsers(params: { keyword?: string; status?: number; page: number; pageSize: number }): Promise<Page<AdminUser>> {
  return http.get<Page<AdminUser>>(`admin/users?${query(params)}`, authOptions());
}

export function setUserStatus(userId: number, status: number, reason: string): Promise<unknown> {
  return http.put(`admin/users/${userId}/status`, { status, reason }, authOptions());
}

export function listGroups(params: { keyword?: string; status?: number; page: number; pageSize: number }): Promise<Page<AdminGroup>> {
  return http.get<Page<AdminGroup>>(`admin/groups?${query(params)}`, authOptions());
}

export function setGroupStatus(groupId: number, status: number, reason: string): Promise<unknown> {
  return http.put(`admin/groups/${groupId}/status`, { status, reason }, authOptions());
}

export function statsOverview(): Promise<AdminStatsOverview> {
  return http.get<AdminStatsOverview>("admin/stats/overview", authOptions());
}

export function statsDaily(from: string, to: string): Promise<{ items: AdminStatDaily[] }> {
  return http.get<{ items: AdminStatDaily[] }>(`admin/stats/daily?from=${encodeURIComponent(from)}&to=${encodeURIComponent(to)}`, authOptions());
}

export function listConfigs(): Promise<{ items: AdminConfigItem[] }> {
  return http.get<{ items: AdminConfigItem[] }>("admin/configs", authOptions());
}

export function setConfig(key: string, value: unknown, description: string): Promise<{ item: AdminConfigItem }> {
  return http.put<{ item: AdminConfigItem }>(`admin/configs/${encodeURIComponent(key)}`, { value, description }, authOptions());
}

export function deleteConfig(key: string): Promise<unknown> {
  return http.delete(`admin/configs/${encodeURIComponent(key)}`, authOptions());
}

export function listAnnouncements(page: number, pageSize: number): Promise<Page<AdminAnnouncement>> {
  return http.get<Page<AdminAnnouncement>>(`admin/announcements?page=${page}&pageSize=${pageSize}`, authOptions());
}

export function createAnnouncement(title: string, content: string): Promise<{ item: AdminAnnouncement }> {
  return http.post<{ item: AdminAnnouncement }>("admin/announcements", { title, content }, authOptions());
}

export function updateAnnouncement(id: number, title: string, content: string): Promise<unknown> {
  return http.put(`admin/announcements/${id}`, { title, content }, authOptions());
}

export function publishAnnouncement(id: number): Promise<unknown> {
  return http.post(`admin/announcements/${id}/publish`, {}, authOptions());
}

export function offlineAnnouncement(id: number): Promise<unknown> {
  return http.post(`admin/announcements/${id}/offline`, {}, authOptions());
}

export function deleteAnnouncement(id: number): Promise<unknown> {
  return http.delete(`admin/announcements/${id}`, authOptions());
}

export function queryLogs(filter: Record<string, string | number>): Promise<Page<AdminLogItem>> {
  return http.get<Page<AdminLogItem>>(`admin/logs?${query(filter)}`, authOptions());
}

export function reportClientLog(level: string, message: string, detail: Record<string, unknown>): Promise<unknown> {
  return http.post("logs/client", { level, message, detail });
}

export function query(query: Record<string, string | number | undefined>): string {
  const parts: string[] = [];
  for (const [key, value] of Object.entries(query)) {
    if (value !== undefined && value !== "") parts.push(`${encodeURIComponent(key)}=${encodeURIComponent(String(value))}`);
  }
  return parts.join("&");
}
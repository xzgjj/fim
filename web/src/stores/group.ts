import { defineStore } from "pinia";

import { groupApi, type UpdateGroupPayload } from "@/api/group";
import { runtime } from "@/config/runtime";
import { Cmd } from "@/realtime/frames";
import type { RealtimeClient } from "@/realtime/RealtimeClient";
import {
  GROUP_ROLE_ADMIN,
  GROUP_ROLE_OWNER,
  type GroupDTO,
  type GroupMemberDTO,
  type GroupNoticeDTO,
  type GroupNotifyPayload,
  type JoinRequestDTO
} from "@/types/social";

type RealtimeSubscriber = Pick<RealtimeClient, "on">;

function num(value: unknown, fallback = 0): number {
  return typeof value === "number" && Number.isFinite(value) ? value : fallback;
}

export const useGroupStore = defineStore("group", {
  state: () => ({
    mineCreated: [] as GroupDTO[],
    mineJoined: [] as GroupDTO[],
    createdLoaded: false,
    joinedLoaded: false,
    searchResults: [] as GroupDTO[],
    currentGroup: null as GroupDTO | null,
    members: [] as GroupMemberDTO[],
    notices: [] as GroupNoticeDTO[],
    joinRequests: [] as JoinRequestDTO[],
    loading: false,
    bound: false,
    lastDisbandedGroupId: null as number | null
  }),
  getters: {
    allGroups: (state): GroupDTO[] => {
      const seen = new Set<number>();
      const out: GroupDTO[] = [];
      for (const g of [...state.mineCreated, ...state.mineJoined, ...(state.currentGroup ? [state.currentGroup] : [])]) {
        if (seen.has(g.groupId)) continue;
        seen.add(g.groupId);
        out.push(g);
      }
      return out;
    },
    myRoleInCurrent: (state): number => state.currentGroup?.myRole ?? 0,
    canManageCurrent: (state): boolean => {
      const role = state.currentGroup?.myRole ?? 0;
      return role === GROUP_ROLE_OWNER || role === GROUP_ROLE_ADMIN;
    },
    canSetRoleCurrent: (state): boolean => (state.currentGroup?.myRole ?? 0) === GROUP_ROLE_OWNER
  },
  actions: {
    async fetchMine(type: "created" | "joined"): Promise<void> {
      const page = await groupApi.mine(type, 1, runtime.page.maxSize);
      if (type === "created") {
        this.mineCreated = page.items;
        this.createdLoaded = true;
      } else {
        this.mineJoined = page.items;
        this.joinedLoaded = true;
      }
    },
    async refreshLoadedMines(): Promise<void> {
      const tasks: Promise<void>[] = [];
      if (this.createdLoaded) tasks.push(this.fetchMine("created"));
      if (this.joinedLoaded) tasks.push(this.fetchMine("joined"));
      await Promise.all(tasks);
    },
    async searchGroups(keyword: string): Promise<void> {
      const trimmed = keyword.trim();
      if (!trimmed) {
        this.searchResults = [];
        return;
      }
      const resp = await groupApi.search(trimmed, runtime.search.maxResults);
      this.searchResults = resp.items;
    },
    async createGroup(name: string, memberIds: number[]): Promise<GroupDTO | undefined> {
      const resp = await groupApi.create({ name, memberIds });
      await this.fetchMine("created");
      return resp.group;
    },
    async fetchGroup(groupId: number): Promise<GroupDTO> {
      const resp = await groupApi.get(groupId);
      this.currentGroup = resp.group;
      return resp.group;
    },
    async updateGroup(groupId: number, payload: UpdateGroupPayload): Promise<void> {
      const resp = await groupApi.update(groupId, payload);
      if (this.currentGroup?.groupId === groupId) this.currentGroup = resp.group;
      await this.refreshLoadedMines();
    },
    async disbandGroup(groupId: number): Promise<void> {
      await groupApi.disband(groupId);
      if (this.currentGroup?.groupId === groupId) {
        this.currentGroup = null;
        this.members = [];
        this.notices = [];
      }
      await this.refreshLoadedMines();
    },
    async fetchMembers(groupId: number, keyword = ""): Promise<void> {
      const page = await groupApi.members(groupId, keyword, 1, runtime.page.maxSize);
      this.members = page.items;
    },
    async inviteMembers(groupId: number, userIds: number[]): Promise<number> {
      const resp = await groupApi.invite(groupId, userIds);
      await Promise.all([this.fetchGroup(groupId), this.fetchMembers(groupId)]);
      return resp.added;
    },
    async applyJoin(groupId: number, message: string): Promise<number> {
      const resp = await groupApi.applyJoin(groupId, message);
      await this.refreshLoadedMines();
      return resp.requestId;
    },
    async fetchJoinRequests(type: "received" | "sent" = "received"): Promise<void> {
      const page = await groupApi.joinRequests(type, 1, runtime.page.maxSize);
      this.joinRequests = page.items;
    },
    async handleJoinRequest(requestId: number, action: "accept" | "reject"): Promise<void> {
      await groupApi.handleJoinRequest(requestId, action);
      await this.fetchJoinRequests("received");
      if (this.currentGroup) {
        await Promise.all([this.fetchGroup(this.currentGroup.groupId), this.fetchMembers(this.currentGroup.groupId)]);
      }
    },
    async kickMember(groupId: number, userId: number): Promise<void> {
      await groupApi.kick(groupId, userId);
      await Promise.all([this.fetchGroup(groupId), this.fetchMembers(groupId)]);
    },
    async leaveGroup(groupId: number): Promise<void> {
      await groupApi.leave(groupId);
      if (this.currentGroup?.groupId === groupId) {
        this.currentGroup = null;
        this.members = [];
        this.notices = [];
      }
      await this.refreshLoadedMines();
    },
    async setRole(groupId: number, userId: number, role: number): Promise<void> {
      await groupApi.setRole(groupId, userId, role);
      await this.fetchMembers(groupId);
    },
    async muteMember(groupId: number, userId: number, muted: boolean, minutes = 0): Promise<void> {
      await groupApi.muteMember(groupId, userId, muted, minutes);
      await this.fetchMembers(groupId);
    },
    async setMuteAll(groupId: number, enabled: boolean): Promise<void> {
      await groupApi.muteAll(groupId, enabled);
      await this.fetchGroup(groupId);
    },
    async fetchNotices(groupId: number): Promise<void> {
      if (!(groupId > 0)) return;
      const page = await groupApi.notices(groupId, 1, runtime.page.maxSize);
      this.notices = page.items;
    },
    async publishNotice(groupId: number, content: string): Promise<void> {
      if (!(groupId > 0)) return;
      await groupApi.publishNotice(groupId, content);
      await this.fetchNotices(groupId);
    },
    async updateNotice(groupId: number, noticeId: number, content: string): Promise<void> {
      if (!(groupId > 0) || !(noticeId > 0)) return;
      await groupApi.updateNotice(groupId, noticeId, content);
      await this.fetchNotices(groupId);
    },
    async deleteNotice(groupId: number, noticeId: number): Promise<void> {
      if (!(groupId > 0) || !(noticeId > 0)) return;
      await groupApi.deleteNotice(groupId, noticeId);
      await this.fetchNotices(groupId);
    },
    async refreshCurrentGroup(): Promise<void> {
      const group = this.currentGroup;
      if (!group) return;
      const id = group.groupId;
      await Promise.all([
        this.fetchGroup(id),
        this.fetchMembers(id),
        this.fetchNotices(id),
        this.canManageCurrent ? this.fetchJoinRequests("received") : Promise.resolve()
      ]);
    },
    onGroupNotify(raw: Record<string, unknown>): void {
      const payload = raw as unknown as GroupNotifyPayload;
      const groupId = num(payload.groupId);
      if (groupId <= 0) return;
      if (payload.eventType === "group.disbanded") {
        this.lastDisbandedGroupId = groupId;
        this.mineCreated = this.mineCreated.filter((g) => g.groupId !== groupId);
        this.mineJoined = this.mineJoined.filter((g) => g.groupId !== groupId);
        this.searchResults = this.searchResults.filter((g) => g.groupId !== groupId);
        if (this.currentGroup?.groupId === groupId) {
          this.currentGroup = null;
          this.members = [];
          this.notices = [];
          this.joinRequests = [];
        }
      } else if (this.currentGroup?.groupId === groupId) {
        void this.refreshCurrentGroup().catch(() => undefined);
      }
      void this.refreshLoadedMines().catch(() => undefined);
    },
    bindRealtime(client: RealtimeSubscriber): void {
      if (this.bound) return;
      this.bound = true;
      client.on(Cmd.groupNotify, (raw) => this.onGroupNotify(raw));
    },
    resetData(): void {
      this.mineCreated = [];
      this.mineJoined = [];
      this.createdLoaded = false;
      this.joinedLoaded = false;
      this.searchResults = [];
      this.currentGroup = null;
      this.members = [];
      this.notices = [];
      this.joinRequests = [];
      this.lastDisbandedGroupId = null;
    }
  }
});
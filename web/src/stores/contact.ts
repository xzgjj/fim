import { defineStore } from "pinia";

import { friendApi } from "@/api/friend";
import { userApi } from "@/api/user";
import { runtime } from "@/config/runtime";
import { Cmd } from "@/realtime/frames";
import type { RealtimeClient } from "@/realtime/RealtimeClient";
import type {
  FriendAcceptPayload,
  FriendApplyPayload,
  FriendDTO,
  FriendDeletePayload,
  FriendRequestDTO,
  PresencePayload,
  PublicUserDTO
} from "@/types/social";

import { useAuthStore } from "./auth";

type RealtimeSubscriber = Pick<RealtimeClient, "on">;

export interface BlockedUser {
  userId: number;
  nickname: string;
  account: string;
}

function asNumber(value: unknown, fallback = 0): number {
  return typeof value === "number" && Number.isFinite(value) ? value : fallback;
}

function asString(value: unknown, fallback = ""): string {
  return typeof value === "string" ? value : fallback;
}

export const useContactStore = defineStore("contact", {
  state: () => ({
    friends: [] as FriendDTO[],
    requestsReceived: [] as FriendRequestDTO[],
    requestsSent: [] as FriendRequestDTO[],
    onlineMap: {} as Record<number, boolean>,
    blockedUsers: [] as BlockedUser[],
    searchResults: [] as PublicUserDTO[],
    requestBadge: 0,
    loading: false,
    searchLoading: false,
    bound: false
  }),
  getters: {
    pendingReceived: (state): FriendRequestDTO[] => state.requestsReceived.filter((r) => r.status === 0),
    friendIds: (state): number[] => state.friends.map((f) => f.userId)
  },
  actions: {
    async fetchFriends(): Promise<void> {
      this.loading = true;
      try {
        const page = await friendApi.list(1, runtime.page.maxSize);
        const friends: FriendDTO[] = [];
        const blocked: BlockedUser[] = [];
        const next: Record<number, boolean> = {};
        for (const friend of page.items) {
          next[friend.userId] = friend.online;
          if (friend.blockedByMe) {
            blocked.push({ userId: friend.userId, nickname: friend.nickname, account: friend.account });
          } else {
            friends.push(friend);
          }
        }
        this.friends = friends;
        this.blockedUsers = blocked;
        this.onlineMap = next;
      } finally {
        this.loading = false;
      }
    },
    async fetchRequests(type: "received" | "sent" = "received"): Promise<void> {
      const page = await friendApi.requests(type, 1, runtime.page.maxSize);
      if (type === "received") {
        this.requestsReceived = page.items;
        this.requestBadge = page.items.filter((r) => r.status === 0).length;
      } else {
        this.requestsSent = page.items;
      }
    },
    async searchUsers(keyword: string): Promise<void> {
      const trimmed = keyword.trim();
      if (!trimmed) {
        this.searchResults = [];
        return;
      }
      this.searchLoading = true;
      try {
        const resp = await userApi.search(trimmed, runtime.search.maxResults);
        this.searchResults = resp.items;
      } finally {
        this.searchLoading = false;
      }
    },
    async applyFriend(toUserId: number, message: string): Promise<number> {
      const resp = await friendApi.apply(toUserId, message);
      await this.fetchRequests("sent");
      return resp.requestId;
    },
    async handleRequest(requestId: number, action: "accept" | "reject"): Promise<void> {
      await friendApi.handle(requestId, action);
      await Promise.all([this.fetchRequests("received"), this.fetchFriends()]);
    },
    async cancelRequest(requestId: number): Promise<void> {
      await friendApi.cancel(requestId);
      await this.fetchRequests("sent");
    },
    async deleteFriend(friendId: number): Promise<void> {
      await friendApi.remove(friendId);
      this.friends = this.friends.filter((f) => f.userId !== friendId);
      delete this.onlineMap[friendId];
    },
    async blockUser(userId: number, info?: { nickname?: string; account?: string }): Promise<void> {
      await friendApi.block(userId);
      const existing = this.friends.find((f) => f.userId === userId);
      this.blockedUsers = [
        ...this.blockedUsers.filter((u) => u.userId !== userId),
        {
          userId,
          nickname: info?.nickname || existing?.nickname || "",
          account: info?.account || existing?.account || ""
        }
      ];
      this.friends = this.friends.filter((f) => f.userId !== userId);
      delete this.onlineMap[userId];
    },
    async unblockUser(userId: number): Promise<void> {
      await friendApi.unblock(userId);
      await this.fetchFriends();
    },
    applyPresence(payload: PresencePayload): void {
      if (payload.userId > 0 && payload.userId in this.onlineMap) {
        this.onlineMap[payload.userId] = payload.online;
      }
    },
    /** Registers realtime frame handlers exactly once per app lifetime. */
    bindRealtime(client: RealtimeSubscriber): void {
      if (this.bound) return;
      this.bound = true;
      client.on(Cmd.friendApply, (raw) => {
        const payload = raw as unknown as FriendApplyPayload;
        if (asNumber(payload.toUserId) <= 0) return;
        this.requestBadge += 1;
        void this.fetchRequests("received").catch(() => undefined);
      });
      client.on(Cmd.friendAccept, (raw) => {
        const payload = raw as unknown as FriendAcceptPayload;
        if (asString(payload.result) === "accept") {
          void this.fetchFriends().catch(() => undefined);
        }
        void this.fetchRequests("received").catch(() => undefined);
        void this.fetchRequests("sent").catch(() => undefined);
      });
      client.on(Cmd.friendDelete, (raw) => {
        const payload = raw as unknown as FriendDeletePayload;
        const operatorId = asNumber(payload.operatorId);
        const friendId = asNumber(payload.friendId);
        const meId = useAuthStore().userId;
        const other = operatorId === meId ? friendId : operatorId;
        if (other > 0) {
          this.friends = this.friends.filter((f) => f.userId !== other);
          delete this.onlineMap[other];
        }
      });
      client.on(Cmd.presenceUpdate, (raw) => {
        this.applyPresence(raw as unknown as PresencePayload);
      });
    },
    resetData(): void {
      this.friends = [];
      this.requestsReceived = [];
      this.requestsSent = [];
      this.onlineMap = {};
      this.blockedUsers = [];
      this.searchResults = [];
      this.requestBadge = 0;
    }
  }
});
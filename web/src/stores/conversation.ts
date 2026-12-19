import { defineStore } from "pinia";

import { conversationApi } from "@/api/conversation";
import { runtime } from "@/config/runtime";
import { usePreferencesStore } from "@/stores/preferences";
import type { ConversationDTO, MessageDTO, PresenceState } from "@/types";
import { displayTitle } from "@/utils/remark";

function sortConversations(list: ConversationDTO[]): void {
  list.sort((a, b) => {
    const ap = a.pinned ? 1 : 0;
    const bp = b.pinned ? 1 : 0;
    if (ap !== bp) return bp - ap;
    if (ap === 1 && (a.pinnedAt ?? 0) !== (b.pinnedAt ?? 0)) return (b.pinnedAt ?? 0) - (a.pinnedAt ?? 0);
    if ((a.lastMessageAt ?? 0) !== (b.lastMessageAt ?? 0)) return (b.lastMessageAt ?? 0) - (a.lastMessageAt ?? 0);
    return b.id - a.id;
  });
}

function conversationTitle(conv: ConversationDTO, remark = ""): string {
  return displayTitle(conv, remark);
}

export const useConversationStore = defineStore("conversation", {
  state: () => ({
    list: [] as ConversationDTO[],
    activeId: null as number | null,
    loading: false,
    hasMore: false,
    nextCursor: "",
    presenceByUser: {} as Record<number, PresenceState>
  }),
  getters: {
    activeConversation: (state): ConversationDTO | undefined =>
      state.list.find((c) => c.id === state.activeId),
    titleOf() {
      const prefs = usePreferencesStore();
      return (conv: ConversationDTO): string => conversationTitle(conv, prefs.remarkOfConversation(conv, conv.id));
    }
  },
  actions: {
    async fetchList(reset = true): Promise<void> {
      if (this.loading) return;
      this.loading = true;
      try {
        const cursor = reset ? "" : this.nextCursor;
        const page = await conversationApi.listConversations(cursor, runtime.conv.historyPageSize);
        if (reset) {
          this.list = page.items;
        } else {
          const known = new Set(this.list.map((c) => c.id));
          for (const item of page.items) {
            if (!known.has(item.id)) this.list.push(item);
          }
        }
        this.hasMore = page.hasMore;
        this.nextCursor = typeof page.nextCursor === "string" ? page.nextCursor : "";
        sortConversations(this.list);
      } finally {
        this.loading = false;
      }
    },
    select(conversationId: number): void {
      this.activeId = conversationId;
    },
    upsertConversation(patch: Partial<ConversationDTO> & { id: number }): void {
      const existing = this.list.find((c) => c.id === patch.id);
      if (existing) {
        // 增量推送（如 conv.update）可能缺少 type/groupId/peer/group，或携带零值；
        // 直接 Object.assign 会把已加载的群信息覆盖成 0，导致后续请求 /groups/0。
        const merged: Partial<ConversationDTO> = { ...patch };
        if (!merged.type) delete merged.type;
        if (!merged.groupId || merged.groupId <= 0) delete merged.groupId;
        if (!merged.peer) delete merged.peer;
        if (!merged.group) delete merged.group;
        Object.assign(existing, merged);
      } else {
        const created: ConversationDTO = {
          type: 0,
          groupId: 0,
          lastSeq: 0,
          ...patch,
          id: patch.id
        };
        this.list.push(created);
      }
      sortConversations(this.list);
    },
    applyConversationUpdate(patch: Partial<ConversationDTO> & { id?: number }): void {
      if (typeof patch.id !== "number") return;
      this.upsertConversation(patch as Partial<ConversationDTO> & { id: number });
    },
    applyMessage(
      conversationId: number,
      message: MessageDTO,
      isActive: boolean,
      selfId: number,
      isNew = true
    ): void {
      const conv = this.list.find((c) => c.id === conversationId);
      if (!conv) return;
      if (message.seq > conv.lastSeq) {
        conv.lastSeq = message.seq;
        conv.lastMessageId = message.id;
        conv.lastMessageAt = message.createdAt;
        conv.lastMessage = message;
      }
      if (isNew && message.senderId !== selfId && !isActive) {
        conv.unreadCount = (conv.unreadCount ?? 0) + 1;
      }
      sortConversations(this.list);
    },
    markReadLocal(conversationId: number): void {
      const conv = this.list.find((c) => c.id === conversationId);
      if (conv) conv.unreadCount = 0;
    },
    async pin(conversationId: number, pinned: boolean): Promise<void> {
      const resp = await conversationApi.pin(conversationId, pinned);
      this.upsertConversation({
        id: resp.conversationId,
        pinned: resp.pinned,
        pinnedAt: resp.pinnedAt
      });
    },
    applyPresence(payload: Record<string, unknown>): void {
      const userId = payload.userId;
      if (typeof userId !== "number") return;
      const online = Boolean(payload.online);
      const lastActiveAt = typeof payload.lastActiveAt === "number" ? payload.lastActiveAt : undefined;
      this.presenceByUser[userId] = { userId, online, lastActiveAt };
    }
  }
});
<script setup lang="ts">
import { computed, ref } from "vue";
import dayjs from "dayjs";

import BaseIcon from "@/components/BaseIcon.vue";
import GroupAvatar from "@/components/GroupAvatar.vue";
import UserAvatar from "@/components/UserAvatar.vue";
import type { ConversationDTO } from "@/types";
import type { GroupDTO } from "@/types/social";
import { usePreferencesStore } from "@/stores/preferences";
import { t } from "@/i18n/locales";
import { messagePreview } from "@/utils/format";
import { displayTitle } from "@/utils/remark";

const props = defineProps<{
  conversations: ConversationDTO[];
  activeId: number | null;
  groups?: GroupDTO[];
}>();

const emit = defineEmits<{
  (e: "select", conversationId: number): void;
  (e: "create-group"): void;
}>();

const prefs = usePreferencesStore();
const keyword = ref("");

function groupIdOf(conv: ConversationDTO): number {
  return props.groups?.find((g) => g.conversationId === conv.id)?.groupId ?? conv.groupId ?? 0;
}

function groupAvatarOf(conv: ConversationDTO): number {
  return props.groups?.find((g) => g.conversationId === conv.id)?.avatarFileId ?? conv.group?.avatarFileId ?? 0;
}

function isMuted(conv: ConversationDTO): boolean {
  return prefs.isMuted(conv.id);
}

function titleOf(conv: ConversationDTO): string {
  const groupName = conv.group?.name || props.groups?.find((g) => g.conversationId === conv.id)?.name;
  return displayTitle(conv, prefs.remarkOfConversation(conv, conv.id), groupName);
}

function previewOf(conv: ConversationDTO): string {
  const last = conv.lastMessage;
  if (!last) return "";
  if (last.status === 1) return t("[消息已撤回]");
  return messagePreview(last.msgType, last.content);
}

function timeOf(ms?: number): string {
  if (!ms) return "";
  const now = dayjs();
  const value = dayjs(ms);
  if (value.isSame(now, "day")) return value.format("HH:mm");
  if (value.isSame(now, "year")) return value.format("MM/DD");
  return value.format("YY/MM/DD");
}

const filtered = computed(() => {
  const q = keyword.value.trim().toLowerCase();
  if (!q) return props.conversations;
  return props.conversations.filter((conv) => {
    const text = `${titleOf(conv)} ${previewOf(conv)}`.toLowerCase();
    return text.includes(q);
  });
});
</script>

<template>
  <aside class="conversation-pane" data-testid="conversation-pane">
    <div class="pane-top">
      <div class="pane-search">
        <BaseIcon name="search" :size="15" />
        <input v-model="keyword" type="search" :placeholder="$t('搜索')" data-testid="conversation-search" />
      </div>
      <button
        type="button"
        class="pane-add"
        :title="$t('发起群聊')"
        :aria-label="$t('发起群聊')"
        data-testid="conversation-create-group"
        @click="emit('create-group')"
      >
        <BaseIcon name="plus" :size="18" />
      </button>
    </div>
    <div class="conversation-list" data-testid="conversation-list">
      <button
        v-for="conv in filtered"
        :key="conv.id"
        class="conversation-item"
        :class="{ active: conv.id === activeId }"
        data-testid="conversation-item"
        :data-conversation-id="conv.id"
        @click="emit('select', conv.id)"
      >
        <div class="conversation-avatar">
          <UserAvatar
            v-if="conv.type === 1 && conv.peer"
            :user-id="conv.peer.userId"
            :avatar-file-id="conv.peer.avatarFileId"
            :name="titleOf(conv)"
            :size="44"
          />
          <GroupAvatar
            v-else
            :group-id="groupIdOf(conv)"
            :avatar-file-id="groupAvatarOf(conv)"
            :name="titleOf(conv)"
            :size="44"
          />
          <span v-if="isMuted(conv)" class="muted-mark" :title="$t('消息免打扰')" data-testid="muted-mark"><BaseIcon name="bell" :size="11" /></span>
          <span v-if="(conv.unreadCount ?? 0) > 0" class="unread-badge" data-testid="unread-badge">
            {{ (conv.unreadCount ?? 0) > 99 ? "99+" : conv.unreadCount }}
          </span>
        </div>
        <div class="conversation-main">
          <div class="conversation-title">
            <span class="conversation-name">{{ titleOf(conv) }}</span>
            <span class="conversation-time">{{ timeOf(conv.lastMessageAt) }}</span>
          </div>
          <div class="conversation-preview">
            <BaseIcon v-if="conv.pinned" name="pin" :size="11" class="pinned-icon" />
            <span v-if="conv.pinned" class="pinned-tag">{{ $t("置顶") }}</span>
            <span class="preview-text">{{ previewOf(conv) || $t("暂无消息") }}</span>
          </div>
        </div>
      </button>
      <div v-if="filtered.length === 0" class="empty-hint">
        {{ keyword.trim() ? $t("没有找到相关会话") : $t("暂无会话，去通讯录找好友聊聊吧") }}
      </div>
    </div>
    <div class="pane-footer">
      <slot name="footer" />
    </div>
  </aside>
</template>
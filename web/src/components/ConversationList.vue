<script setup lang="ts">
import { ElButton } from "element-plus";

import type { ConversationDTO } from "@/types";

defineProps<{
  conversations: ConversationDTO[];
  activeId: number | null;
}>();

const emit = defineEmits<{
  (e: "select", conversationId: number): void;
}>();

function previewOf(conv: ConversationDTO): string {
  if (conv.lastMessage) {
    if (conv.lastMessage.status === 1) return "[消息已撤回]";
    const content = conv.lastMessage.content as { text?: unknown } | undefined;
    if (content && typeof content.text === "string") return content.text;
  }
  return "";
}
</script>

<template>
  <aside class="conversation-pane" data-testid="conversation-pane">
    <div class="pane-header">
      <span>会话</span>
    </div>
    <div class="conversation-list" data-testid="conversation-list">
      <button
        v-for="conv in conversations"
        :key="conv.id"
        class="conversation-item"
        :class="{ active: conv.id === activeId }"
        data-testid="conversation-item"
        :data-conversation-id="conv.id"
        @click="emit('select', conv.id)"
      >
        <div class="conversation-main">
          <div class="conversation-title">
            <span>{{ conv.peer?.nickname || conv.group?.name || `会话 ${conv.id}` }}</span>
            <span v-if="conv.pinned" class="pinned-tag">置顶</span>
          </div>
          <div class="conversation-preview">{{ previewOf(conv) }}</div>
        </div>
        <span v-if="(conv.unreadCount ?? 0) > 0" class="unread-badge" data-testid="unread-badge">
          {{ conv.unreadCount }}
        </span>
      </button>
      <div v-if="conversations.length === 0" class="chat-placeholder">暂无会话</div>
    </div>
  </aside>
</template>
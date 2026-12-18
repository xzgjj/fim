<script setup lang="ts">
import { ElButton } from "element-plus";
import { computed, nextTick, onMounted, ref, watch } from "vue";

import { runtime } from "@/config/runtime";
import type { LocalMessage } from "@/types";
import type { ChatUserBrief } from "@/types/social";
import MessageItem from "./MessageItem.vue";

const props = defineProps<{
  messages: LocalMessage[];
  selfId: number;
  peerReadSeq: number;
  hasMore: boolean;
  loadingMore: boolean;
  selfUser?: ChatUserBrief;
  peerUser?: ChatUserBrief;
  senderMap?: Record<number, ChatUserBrief>;
  showSenderName?: boolean;
}>();

const emit = defineEmits<{
  (e: "load-more"): void;
  (e: "retry", clientMsgId: string): void;
  (e: "recall", messageId: number): void;
  (e: "cancel-upload", clientMsgId: string): void;
  (e: "reply", messageId: number): void;
  (e: "favorite", messageId: number): void;
}>();

const scroller = ref<HTMLElement | null>(null);
const scrollTop = ref(0);
const viewportHeight = ref(0);
const nearBottom = ref(true);

const virtual = computed(() => props.messages.length > runtime.ui.virtualScrollThreshold);
const rowHeight = computed(() => runtime.ui.messageRowHeight);
const startIndex = computed(() => {
  if (!virtual.value) return 0;
  const first = Math.floor(scrollTop.value / rowHeight.value) - runtime.ui.virtualOverscan;
  return Math.max(0, first);
});
const endIndex = computed(() => {
  if (!virtual.value) return props.messages.length;
  const visible = Math.ceil((viewportHeight.value || rowHeight.value) / rowHeight.value);
  return Math.min(props.messages.length, startIndex.value + visible + runtime.ui.virtualOverscan * 2);
});
const visibleMessages = computed(() =>
  virtual.value ? props.messages.slice(startIndex.value, endIndex.value) : props.messages
);
const topSpacer = computed(() => startIndex.value * rowHeight.value);
const bottomSpacer = computed(() => Math.max(0, props.messages.length - endIndex.value) * rowHeight.value);
const quotedById = computed(() => {
  const map = new Map<number, LocalMessage>();
  for (const msg of props.messages) {
    if (msg.id > 0) map.set(msg.id, msg);
  }
  return map;
});

function onScroll(): void {
  const el = scroller.value;
  if (!el) return;
  scrollTop.value = el.scrollTop;
  const gap = el.scrollHeight - el.scrollTop - el.clientHeight;
  nearBottom.value = gap <= runtime.ui.scrollBottomThreshold;
}

function scrollToBottom(): void {
  const el = scroller.value;
  if (!el) return;
  el.scrollTop = el.scrollHeight;
  scrollTop.value = el.scrollTop;
  nearBottom.value = true;
}

async function measure(): Promise<void> {
  const el = scroller.value;
  if (el) viewportHeight.value = el.clientHeight;
}

onMounted(async () => {
  await nextTick();
  await measure();
  scrollToBottom();
});

watch(
  () => props.messages.length,
  async () => {
    await nextTick();
    if (nearBottom.value) scrollToBottom();
    await measure();
  }
);
</script>

<template>
  <div ref="scroller" class="message-list" data-testid="message-list" @scroll="onScroll">
    <div v-if="hasMore" class="load-older">
      <ElButton size="small" :loading="loadingMore" data-testid="load-more" @click="emit('load-more')">
        加载更早消息
      </ElButton>
    </div>
    <div v-if="topSpacer > 0" class="virtual-spacer" :style="{ height: `${topSpacer}px` }" />
    <div
      v-for="msg in visibleMessages"
      :key="msg.clientMsgId || msg.id"
      :style="{ minHeight: virtual ? `${rowHeight}px` : undefined }"
    >
      <MessageItem
        :message="msg"
        :self-id="selfId"
        :peer-read-seq="peerReadSeq"
        :quoted-message="quotedById.get(msg.replyToId ?? 0)"
        :self-user="selfUser"
        :peer-user="peerUser"
        :sender="senderMap?.[msg.senderId]"
        :show-sender-name="showSenderName"
        @retry="emit('retry', $event)"
        @recall="emit('recall', $event)"
        @cancel-upload="emit('cancel-upload', $event)"
        @reply="emit('reply', $event)"
        @favorite="emit('favorite', $event)"
      />
    </div>
    <div v-if="bottomSpacer > 0" class="virtual-spacer" :style="{ height: `${bottomSpacer}px` }" />
    <div v-if="messages.length === 0" class="chat-placeholder">暂无消息</div>
  </div>
</template>
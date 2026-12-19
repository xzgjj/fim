<script setup lang="ts">
import { ElButton } from "element-plus";
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";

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
  editingMessageId?: number | null;
  editSaving?: boolean;
  editError?: string;
}>();

const emit = defineEmits<{
  (e: "load-more"): void;
  (e: "retry", clientMsgId: string): void;
  (e: "recall", messageId: number): void;
  (e: "cancel-upload", clientMsgId: string): void;
  (e: "reply", messageId: number): void;
  (e: "favorite", messageId: number): void;
  (e: "forward", messageId: number): void;
  (e: "download", messageId: number): void;
  (e: "start-edit", messageId: number): void;
  (e: "submit-edit", payload: { messageId: number; text: string }): void;
  (e: "cancel-edit"): void;
}>();

const scroller = ref<HTMLElement | null>(null);
const content = ref<HTMLElement | null>(null);
const scrollTop = ref(0);
const viewportHeight = ref(0);
// stickBottom：用户停留在底部（或自己刚发出消息）时，新消息与高度变化都自动贴底。
const stickBottom = ref(true);
let resizeObserver: ResizeObserver | null = null;
let rafId = 0;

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
  stickBottom.value = gap <= runtime.ui.scrollBottomThreshold;
}

function scrollToBottom(): void {
  const el = scroller.value;
  if (!el) return;
  el.scrollTop = el.scrollHeight;
  scrollTop.value = el.scrollTop;
  stickBottom.value = true;
}

async function measure(): Promise<void> {
  const el = scroller.value;
  if (el) viewportHeight.value = el.clientHeight;
}

// 内容高度变化（图片/语音等异步撑高、字体回退、字号变化）时保持贴底。
function onContentResize(): void {
  if (!stickBottom.value) return;
  if (typeof requestAnimationFrame === "undefined") {
    scrollToBottom();
    return;
  }
  cancelAnimationFrame(rafId);
  rafId = requestAnimationFrame(() => scrollToBottom());
}

onMounted(async () => {
  await nextTick();
  await measure();
  scrollToBottom();
  if (typeof ResizeObserver !== "undefined" && content.value) {
    resizeObserver = new ResizeObserver(onContentResize);
    resizeObserver.observe(content.value);
  }
});

onBeforeUnmount(() => {
  resizeObserver?.disconnect();
  resizeObserver = null;
  if (typeof cancelAnimationFrame !== "undefined") cancelAnimationFrame(rafId);
});

const lastMessageKey = computed(() => {
  const last = props.messages[props.messages.length - 1];
  return last ? `${last.clientMsgId || last.id}:${last.id}:${last.sending ? 1 : 0}:${last.failed ? 1 : 0}` : "";
});
// 末条消息的身份（不含发送中/失败状态），用于区分「追加了新消息」与「加载更早消息」。
const lastMessageIdentity = computed(() => {
  const last = props.messages[props.messages.length - 1];
  return last ? `${last.clientMsgId || last.id}:${last.id}` : "";
});

watch(
  () => [props.messages.length, lastMessageKey.value, lastMessageIdentity.value] as const,
  async ([, , identity], previous) => {
    const last = props.messages[props.messages.length - 1];
    const appendedSelf = previous !== undefined && identity !== "" && identity !== previous[2] && last !== undefined && last.senderId === props.selfId;
    await nextTick();
    if (appendedSelf || stickBottom.value) scrollToBottom();
    await measure();
  }
);
</script>

<template>
  <div ref="scroller" class="message-list" data-testid="message-list" @scroll="onScroll">
    <div ref="content" class="message-list-content">
      <div v-if="hasMore" class="load-older">
        <ElButton size="small" :loading="loadingMore" data-testid="load-more" @click="emit('load-more')">
          {{ $t("加载更早消息") }}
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
          :editing="editingMessageId === msg.id"
          :edit-saving="editSaving"
          :edit-error="editingMessageId === msg.id ? editError : ''"
          @retry="emit('retry', $event)"
          @recall="emit('recall', $event)"
          @start-edit="emit('start-edit', $event)"
          @submit-edit="emit('submit-edit', $event)"
          @cancel-edit="emit('cancel-edit')"
          @cancel-upload="emit('cancel-upload', $event)"
          @reply="emit('reply', $event)"
          @favorite="emit('favorite', $event)"
          @forward="emit('forward', $event)"
          @download="emit('download', $event)"
        />
      </div>
      <div v-if="bottomSpacer > 0" class="virtual-spacer" :style="{ height: `${bottomSpacer}px` }" />
      <div v-if="messages.length === 0" class="chat-placeholder">{{ $t("暂无消息") }}</div>
    </div>
  </div>
</template>
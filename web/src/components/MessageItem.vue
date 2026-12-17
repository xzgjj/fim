<script setup lang="ts">
import { ElButton } from "element-plus";
import { computed } from "vue";

import { runtime } from "@/config/runtime";
import type { LocalMessage } from "@/types";
import { MSG_STATUS_RECALLED, MSG_TYPE_SYSTEM, MSG_TYPE_TEXT } from "@/types";
import { formatMessageTime } from "@/utils/time";

const props = defineProps<{
  message: LocalMessage;
  selfId: number;
  peerReadSeq: number;
}>();

const emit = defineEmits<{
  (e: "retry", clientMsgId: string): void;
  (e: "recall", messageId: number): void;
}>();

const isSelf = computed(() => props.message.senderId === props.selfId);

const text = computed(() => {
  const content = props.message.content as { text?: unknown } | undefined;
  if (content && typeof content.text === "string") return content.text;
  return typeof props.message.content === "string" ? props.message.content : "";
});

const isRecalled = computed(() => props.message.status === MSG_STATUS_RECALLED);
const isSystem = computed(() => props.message.msgType === MSG_TYPE_SYSTEM);
const isText = computed(() => props.message.msgType === MSG_TYPE_TEXT);
const read = computed(() => isSelf.value && props.peerReadSeq >= props.message.seq && props.message.seq > 0);
const timeLabel = computed(() => formatMessageTime(props.message.createdAt));
const canRecall = computed(
  () => isSelf.value && !isRecalled.value && !props.message.sending && !props.message.failed && props.message.id > 0
);
</script>

<template>
  <div v-if="isRecalled" class="message-row" data-testid="message-recalled">
    <div class="recalled-tip">消息已撤回</div>
  </div>
  <div v-else-if="isSystem" class="message-row" data-testid="message-system">
    <div class="system-tip">{{ text }}</div>
  </div>
  <div v-else :class="['message-row', { self: isSelf }]" data-testid="message-row">
    <div class="message-meta">
      <span v-if="timeLabel">{{ timeLabel }}</span>
      <span v-if="message.sending" data-testid="message-sending">发送中…</span>
      <span v-else-if="read" data-testid="message-read">已读</span>
    </div>
    <div v-if="isText" class="message-bubble" data-testid="message-text">{{ text }}</div>
    <div v-else class="message-bubble" data-testid="message-other">[暂不支持的消息类型]</div>
    <div v-if="message.failed" class="message-meta">
      <button class="message-failed" data-testid="retry-message" @click="emit('retry', message.clientMsgId ?? '')">
        发送失败，可重试
      </button>
    </div>
    <div v-if="canRecall" class="message-meta">
      <ElButton link size="small" data-testid="recall-message" @click="emit('recall', message.id)">撤回</ElButton>
    </div>
  </div>
</template>
<script setup lang="ts">
import { t } from "@/i18n/locales";
import { ElButton, ElTag, ElMessage } from "element-plus";

import { useContactStore } from "@/stores/contact";
import {
  FRIEND_REQUEST_PENDING,
  type FriendRequestDTO
} from "@/types/social";
import { errorMessage } from "@/utils/error";

const props = defineProps<{
  requests: FriendRequestDTO[];
  mode?: "received" | "sent";
}>();

const emit = defineEmits<{ (e: "changed"): void }>();
const contact = useContactStore();

const STATUS_TEXT: Record<number, string> = {
  0: "待处理",
  1: "已同意",
  2: "已拒绝",
  3: "已撤回",
  4: "已过期"
};

function displayName(req: FriendRequestDTO): string {
  if (props.mode === "sent") return req.toNickname || req.toAccount || t("用户 {id}", { id: req.toUserId });
  return req.fromNickname || req.fromAccount || t("用户 {id}", { id: req.fromUserId });
}

function statusText(status: number): string {
  return t(STATUS_TEXT[status] ?? "未知状态");
}

async function handle(req: FriendRequestDTO, action: "accept" | "reject"): Promise<void> {
  try {
    await contact.handleRequest(req.requestId, action);
    ElMessage.success(t(action === "accept" ? "已同意好友申请" : "已拒绝好友申请"));
    emit("changed");
  } catch (err) {
    ElMessage.error(errorMessage(-1, err instanceof Error ? err.message : ""));
  }
}

async function cancel(req: FriendRequestDTO): Promise<void> {
  try {
    await contact.cancelRequest(req.requestId);
    ElMessage.success(t("已撤回申请"));
    emit("changed");
  } catch (err) {
    ElMessage.error(errorMessage(-1, err instanceof Error ? err.message : ""));
  }
}
</script>

<template>
  <div class="request-list" data-testid="friend-request-list">
    <div v-for="req in requests" :key="req.requestId" class="request-item" data-testid="friend-request-item">
      <div class="request-main">
        <strong>{{ displayName(req) }}</strong>
        <span class="request-message">{{ req.message || $t("请求添加为好友") }}</span>
      </div>
      <div class="request-actions">
        <template v-if="mode !== 'sent' && req.status === FRIEND_REQUEST_PENDING">
          <ElButton size="small" type="primary" data-testid="accept-request" @click="handle(req, 'accept')">{{ $t("同意") }}</ElButton>
          <ElButton size="small" data-testid="reject-request" @click="handle(req, 'reject')">{{ $t("拒绝") }}</ElButton>
        </template>
        <ElTag v-else size="small">{{ statusText(req.status) }}</ElTag>
        <ElButton
          v-if="mode === 'sent' && req.status === FRIEND_REQUEST_PENDING"
          size="small"
          text
          data-testid="cancel-request"
          @click="cancel(req)"
        >
          {{ $t("撤回") }}
        </ElButton>
      </div>
    </div>
    <div v-if="requests.length === 0" class="empty-hint">{{ $t("暂无好友申请") }}</div>
  </div>
</template>
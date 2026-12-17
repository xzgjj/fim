<script setup lang="ts">
import { ElButton, ElMessage } from "element-plus";
import { computed, onMounted, ref, watch } from "vue";
import { useRouter } from "vue-router";

import AppNav from "@/components/AppNav.vue";
import Composer from "@/components/Composer.vue";
import ConversationList from "@/components/ConversationList.vue";
import GroupManageDrawer from "@/components/group/GroupManageDrawer.vue";
import MessageList from "@/components/MessageList.vue";
import StatusBanner from "@/components/StatusBanner.vue";
import { getRealtimeClient } from "@/realtime/instance";
import { useAuthStore } from "@/stores/auth";
import { useConnectionStore } from "@/stores/connection";
import { useContactStore } from "@/stores/contact";
import { useConversationStore } from "@/stores/conversation";
import { useGroupStore } from "@/stores/group";
import { useMessageStore } from "@/stores/message";
import { errorMessage } from "@/utils/error";

const auth = useAuthStore();
const connection = useConnectionStore();
const contact = useContactStore();
const conversation = useConversationStore();
const groupStore = useGroupStore();
const messageStore = useMessageStore();
const router = useRouter();
const pageError = ref("");
const manageVisible = ref(false);

const activeId = computed(() => conversation.activeId);
const activeConversation = computed(() => conversation.activeConversation);
const isPinned = computed(() => Boolean(activeConversation.value?.pinned));
const messages = computed(() => (activeId.value === null ? [] : messageStore.sortedMessages(activeId.value)));
const activeBucket = computed(() => (activeId.value === null ? undefined : messageStore.buckets[activeId.value]));
const hasMore = computed(() => activeBucket.value?.hasMore ?? false);
const loadingMore = computed(() => activeBucket.value?.loadingMore ?? false);
const peerReadSeq = computed(() => activeBucket.value?.peerReadSeq ?? 0);
const headerTitle = computed(() => (activeConversation.value ? conversation.titleOf(activeConversation.value) : ""));
const peerPresence = computed(() => {
  const peerId = activeConversation.value?.peer?.userId;
  return peerId ? conversation.presenceByUser[peerId]?.online : undefined;
});
const activeGroupId = computed<number | null>(() => {
  const conv = activeConversation.value;
  if (!conv || conv.type !== 2) return null;
  return conv.groupId ?? conv.group?.id ?? null;
});

watch(
  () => groupStore.lastDisbandedGroupId,
  (groupId) => {
    if (groupId === null || activeGroupId.value === null || groupId !== activeGroupId.value) return;
    ElMessage.warning("群已解散");
    manageVisible.value = false;
    conversation.activeId = null;
    void router.push({ name: "groups" });
  }
);

watch(
  () => messages.value.length,
  () => {
    const latest = messages.value[messages.value.length - 1];
    if (!latest || activeId.value === null) return;
    if (latest.senderId !== auth.userId && !latest.sending && !latest.failed && latest.seq > 0) {
      void messageStore.markRead(activeId.value);
    }
  }
);

function warnDebug(scope: string, err: unknown): void {
  console.warn(`${scope} failed`, err);
}

onMounted(async () => {
  if (!auth.isAuthenticated) {
    await router.replace({ name: "login" });
    return;
  }
  try {
    await conversation.fetchList(true);
  } catch (err) {
    pageError.value = errorMessage(-1, err instanceof Error ? err.message : "");
    warnDebug("conversation list", err);
  }
  try {
    await messageStore.resyncAll();
  } catch (err) {
    warnDebug("resync", err);
  }
  const queryConv = Number(router.currentRoute.value.query.conversationId);
  if (Number.isFinite(queryConv) && queryConv > 0) {
    conversation.select(queryConv);
    try {
      await messageStore.loadHistory(queryConv);
      await messageStore.markRead(queryConv);
    } catch (err) {
      warnDebug("query conversation", err);
    }
  }
  try {
    await getRealtimeClient().start();
  } catch (err) {
    warnDebug("realtime start", err);
  }
});

async function selectConversation(conversationId: number): Promise<void> {
  pageError.value = "";
  conversation.select(conversationId);
  try {
    await messageStore.loadHistory(conversationId);
    await messageStore.markRead(conversationId);
  } catch (err) {
    pageError.value = errorMessage(-1, err instanceof Error ? err.message : "");
  }
}

async function sendText(text: string): Promise<void> {
  if (activeId.value === null) return;
  pageError.value = "";
  try {
    await messageStore.sendText(activeId.value, text);
  } catch (err) {
    pageError.value = errorMessage(-1, err instanceof Error ? err.message : "");
  }
}

async function retry(clientMsgId: string): Promise<void> {
  if (activeId.value === null || !clientMsgId) return;
  await messageStore.retryMessage(activeId.value, clientMsgId);
}

async function recall(messageId: number): Promise<void> {
  if (activeId.value === null) return;
  try {
    await messageStore.recall(activeId.value, messageId);
  } catch (err) {
    pageError.value = errorMessage(-1, err instanceof Error ? err.message : "");
  }
}

async function loadMore(): Promise<void> {
  if (activeId.value === null) return;
  pageError.value = "";
  try {
    await messageStore.loadMore(activeId.value);
  } catch (err) {
    pageError.value = errorMessage(-1, err instanceof Error ? err.message : "");
  }
}

async function togglePin(): Promise<void> {
  if (!activeConversation.value) return;
  pageError.value = "";
  try {
    await conversation.pin(activeConversation.value.id, !activeConversation.value.pinned);
  } catch (err) {
    pageError.value = errorMessage(-1, err instanceof Error ? err.message : "");
  }
}

async function logout(): Promise<void> {
  getRealtimeClient().disconnect();
  await auth.logout();
  messageStore.reset();
  conversation.$reset();
  contact.resetData();
  groupStore.resetData();
  connection.reset();
  await router.push({ name: "login" });
}
</script>

<template>
  <div class="chat-page" data-testid="chat-view">
    <StatusBanner />
    <div class="chat-layout">
      <ConversationList
        :conversations="conversation.list"
        :active-id="conversation.activeId"
        @select="selectConversation"
      />
      <main class="chat-main">
        <header class="chat-header">
          <AppNav />
          <div class="chat-header-title">
            <strong data-testid="chat-header-title">{{ headerTitle || "请选择会话" }}</strong>
            <span v-if="peerPresence !== undefined" :class="['status-dot', peerPresence ? 'open' : 'closed']" />
          </div>
          <div class="chat-header-actions">
            <ElButton
              v-if="activeConversation"
              size="small"
              data-testid="pin-button"
              @click="togglePin"
            >
              {{ isPinned ? "取消置顶" : "置顶" }}
            </ElButton>
            <ElButton
              v-if="activeGroupId !== null"
              size="small"
              data-testid="open-group-manage"
              @click="manageVisible = true"
            >
              群管理
            </ElButton>
            <ElButton size="small" data-testid="logout-button" @click="logout">退出登录</ElButton>
          </div>
        </header>
        <div v-if="pageError" class="login-error" data-testid="page-error">{{ pageError }}</div>
        <template v-if="activeId !== null">
          <MessageList
            :messages="messages"
            :self-id="auth.userId"
            :peer-read-seq="peerReadSeq"
            :has-more="hasMore"
            :loading-more="loadingMore"
            @load-more="loadMore"
            @retry="retry"
            @recall="recall"
          />
          <Composer :disabled="!connection.connected" @send="sendText" />
        </template>
        <div v-else class="chat-placeholder">选择一个会话开始聊天</div>
      </main>
    </div>
    <GroupManageDrawer v-model="manageVisible" :group-id="activeGroupId" />
  </div>
</template>
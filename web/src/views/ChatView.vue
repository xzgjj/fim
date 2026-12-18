<script setup lang="ts">
import { ElButton, ElMessage } from "element-plus";
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, watch } from "vue";
import { useRouter } from "vue-router";

import { createDefaultCallManager, type CallManager } from "@/call/CallManager";
import CallOverlay from "@/call/CallOverlay.vue";
import IncomingCallDialog from "@/call/IncomingCallDialog.vue";
import AppNav from "@/components/AppNav.vue";
import Composer, { type ComposerMediaKind } from "@/components/Composer.vue";
import ConversationList from "@/components/ConversationList.vue";
import GroupManageDrawer from "@/components/group/GroupManageDrawer.vue";
import MessageList from "@/components/MessageList.vue";
import StatusBanner from "@/components/StatusBanner.vue";
import { runtime } from "@/config/runtime";
import { captureVideoPoster, probeImage, probeVideo } from "@/media/probe";
import { isUploadCancelled } from "@/media/uploader";
import { getRealtimeClient, hasRealtimeClient } from "@/realtime/instance";
import { useAuthStore } from "@/stores/auth";
import { useConnectionStore } from "@/stores/connection";
import { useContactStore } from "@/stores/contact";
import { useConversationStore } from "@/stores/conversation";
import { useGroupStore } from "@/stores/group";
import { useMessageStore } from "@/stores/message";
import {
  CONV_TYPE_SINGLE,
  FILE_CATEGORY_FILE,
  FILE_CATEGORY_IMAGE,
  FILE_CATEGORY_VIDEO,
  FILE_CATEGORY_VOICE,
  MSG_TYPE_FILE,
  MSG_TYPE_IMAGE,
  MSG_TYPE_VIDEO,
  MSG_TYPE_VOICE,
  type CallMedia,
  type CallState,
  type LocalMessage
} from "@/types";
import { errorMessage } from "@/utils/error";
import { messagePreview } from "@/utils/format";

const auth = useAuthStore();
const connection = useConnectionStore();
const contact = useContactStore();
const conversation = useConversationStore();
const groupStore = useGroupStore();
const messageStore = useMessageStore();
const router = useRouter();
const pageError = ref("");
const manageVisible = ref(false);
let callManager: CallManager | undefined;
const callState = shallowRef<CallState>({ name: "idle" });
const localStream = shallowRef<MediaStream | null>(null);
const remoteStream = shallowRef<MediaStream | null>(null);
const muted = ref(false);
const cameraEnabled = ref(true);
const replyTarget = ref<LocalMessage | null>(null);
const replyToLabel = computed(() =>
  replyTarget.value ? messagePreview(replyTarget.value.msgType, replyTarget.value.content) : ""
);
const isSingleChat = computed(
  () => activeConversation.value?.type === CONV_TYPE_SINGLE && Boolean(activeConversation.value?.peer?.userId)
);
const callPeerName = computed(() => {
  const state = callState.value;
  if (state.name === "idle") return "";
  const conv = conversation.list.find((c) => c.peer?.userId === state.peerUserId);
  return conv ? conversation.titleOf(conv) : `用户 ${state.peerUserId}`;
});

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

function ensureCallManager(): CallManager | undefined {
  if (callManager) return callManager;
  if (!hasRealtimeClient()) return undefined;
  try {
    callManager = createDefaultCallManager({
      onStateChange: (state) => {
        callState.value = state;
        muted.value = callManager?.micMuted ?? false;
        cameraEnabled.value = callManager?.cameraOn ?? true;
      },
      onNotice: (message) => {
        if (message) ElMessage.info(message);
      },
      onStreamsChange: (local, remote) => {
        localStream.value = local;
        remoteStream.value = remote;
      }
    });
  } catch (err) {
    warnDebug("call manager", err);
    callManager = undefined;
  }
  return callManager;
}

async function startCall(media: CallMedia): Promise<void> {
  const peerId = activeConversation.value?.peer?.userId;
  if (!peerId) return;
  const manager = ensureCallManager();
  if (!manager) return;
  try {
    await manager.startCall(peerId, media);
  } catch (err) {
    pageError.value = errorMessage(-1, err instanceof Error ? err.message : "");
  }
}

function acceptCall(): void {
  void callManager?.accept();
}

function rejectCall(): void {
  callManager?.reject();
}

function hangupCall(): void {
  callManager?.hangup();
}

function dismissCall(): void {
  callManager?.dismiss();
  callState.value = { name: "idle" };
}

function toggleMute(): void {
  if (!callManager) return;
  muted.value = callManager.toggleMic();
}

function toggleCamera(): void {
  if (!callManager) return;
  cameraEnabled.value = callManager.toggleCamera();
}

function disposeCallManager(): void {
  callManager?.dispose();
  callManager = undefined;
  callState.value = { name: "idle" };
  localStream.value = null;
  remoteStream.value = null;
}

async function onComposerMedia(payload: { kind: ComposerMediaKind; file: File }): Promise<void> {
  const convId = activeId.value;
  if (convId === null) return;
  pageError.value = "";
  try {
    if (payload.kind === "image") {
      const meta = await probeImage(payload.file);
      await messageStore.sendMedia(convId, {
        msgType: MSG_TYPE_IMAGE,
        file: payload.file,
        filename: payload.file.name || "image",
        category: FILE_CATEGORY_IMAGE,
        width: meta.width,
        height: meta.height
      });
    } else if (payload.kind === "video") {
      const meta = await probeVideo(payload.file);
      const poster = await captureVideoPoster(payload.file);
      await messageStore.sendMedia(convId, {
        msgType: MSG_TYPE_VIDEO,
        file: payload.file,
        filename: payload.file.name || "video.mp4",
        category: FILE_CATEGORY_VIDEO,
        duration: meta.duration,
        width: meta.width,
        height: meta.height,
        poster,
        posterFilename: `${(payload.file.name || "video").replace(/\.[^.]+$/, "")}-poster.jpg`
      });
    } else {
      await messageStore.sendMedia(convId, {
        msgType: MSG_TYPE_FILE,
        file: payload.file,
        filename: payload.file.name || "file",
        category: FILE_CATEGORY_FILE
      });
    }
  } catch (err) {
    if (isUploadCancelled(err)) return;
    const message = err instanceof Error && err.message ? err.message : "上传失败，请重试";
    pageError.value = message;
    ElMessage.error(message);
  }
}

async function onComposerVoice(payload: { blob: Blob; filename: string; duration: number }): Promise<void> {
  const convId = activeId.value;
  if (convId === null) return;
  pageError.value = "";
  const duration = Math.min(runtime.voice.maxDuration, Math.max(1, Math.round(payload.duration)));
  try {
    await messageStore.sendMedia(convId, {
      msgType: MSG_TYPE_VOICE,
      file: payload.blob,
      filename: payload.filename,
      category: FILE_CATEGORY_VOICE,
      duration
    });
  } catch (err) {
    if (isUploadCancelled(err)) return;
    const message = err instanceof Error && err.message ? err.message : "上传失败，请重试";
    pageError.value = message;
    ElMessage.error(message);
  }
}

function cancelUpload(clientMsgId: string): void {
  if (activeId.value === null || !clientMsgId) return;
  messageStore.cancelUpload(activeId.value, clientMsgId);
}

onBeforeUnmount(() => {
  disposeCallManager();
});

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
  ensureCallManager();
  try {
    await getRealtimeClient().start();
  } catch (err) {
    warnDebug("realtime start", err);
  }
});

async function selectConversation(conversationId: number): Promise<void> {
  pageError.value = "";
  replyTarget.value = null;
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
    await messageStore.sendText(activeId.value, text, replyTarget.value?.id ?? 0);
    replyTarget.value = null;
  } catch (err) {
    pageError.value = errorMessage(-1, err instanceof Error ? err.message : "");
  }
}

function setReplyTarget(messageId: number): void {
  if (activeId.value === null) return;
  const found = messageStore.sortedMessages(activeId.value).find((msg) => msg.id === messageId);
  replyTarget.value = found ?? null;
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
  disposeCallManager();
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
              v-if="isSingleChat"
              size="small"
              data-testid="call-audio-button"
              :disabled="!connection.connected || callState.name !== 'idle'"
              @click="startCall('audio')"
            >
              语音通话
            </ElButton>
            <ElButton
              v-if="isSingleChat"
              size="small"
              data-testid="call-video-button"
              :disabled="!connection.connected || callState.name !== 'idle'"
              @click="startCall('video')"
            >
              视频通话
            </ElButton>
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
            @cancel-upload="cancelUpload"
            @reply="setReplyTarget"
          />
          <Composer
            :disabled="!connection.connected"
            :reply-to="replyTarget ? { label: replyToLabel } : null"
            @send="sendText"
            @media="onComposerMedia"
            @voice="onComposerVoice"
            @cancel-reply="replyTarget = null"
          />
        </template>
        <div v-else class="chat-placeholder">选择一个会话开始聊天</div>
      </main>
    </div>
    <GroupManageDrawer v-model="manageVisible" :group-id="activeGroupId" />
    <IncomingCallDialog
      :visible="callState.name === 'ringing'"
      :caller-name="callPeerName"
      :media="callState.name === 'ringing' ? callState.media : 'audio'"
      @accept="acceptCall"
      @reject="rejectCall"
    />
    <CallOverlay
      v-if="callState.name !== 'idle' && callState.name !== 'ringing'"
      :state="callState"
      :peer-name="callPeerName"
      :local-stream="localStream"
      :remote-stream="remoteStream"
      :muted="muted"
      :camera-enabled="cameraEnabled"
      @hangup="hangupCall"
      @toggle-mute="toggleMute"
      @toggle-camera="toggleCamera"
      @dismiss="dismissCall"
    />
  </div>
</template>
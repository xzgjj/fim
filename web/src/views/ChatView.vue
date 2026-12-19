<script setup lang="ts">
import { t } from "@/i18n/locales";
import { ElMessage } from "element-plus";
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, watch } from "vue";
import { useRouter } from "vue-router";

import { addFavorite } from "@/api/archive";
import { createDefaultCallManager, type CallManager } from "@/call/CallManager";
import CallOverlay from "@/call/CallOverlay.vue";
import IncomingCallDialog from "@/call/IncomingCallDialog.vue";
import AppNav from "@/components/AppNav.vue";
import BaseIcon from "@/components/BaseIcon.vue";
import Composer, { type ComposerMediaKind } from "@/components/Composer.vue";
import ChatDetailDrawer from "@/components/chat/ChatDetailDrawer.vue";
import GroupDetailDrawer from "@/components/chat/GroupDetailDrawer.vue";
import ConversationList from "@/components/ConversationList.vue";
import ForwardDialog from "@/components/ForwardDialog.vue";
import GroupManageDrawer from "@/components/group/GroupManageDrawer.vue";
import MessageList from "@/components/MessageList.vue";
import StatusBanner from "@/components/StatusBanner.vue";
import { runtime } from "@/config/runtime";
import { autoDownloadFile, downloadFile } from "@/media/download";
import { captureVideoPoster, probeImage, probeVideo } from "@/media/probe";
import { isUploadCancelled } from "@/media/uploader";
import { getRealtimeClient, hasRealtimeClient } from "@/realtime/instance";
import { useAuthStore } from "@/stores/auth";
import { useConnectionStore } from "@/stores/connection";
import { useContactStore } from "@/stores/contact";
import { useConversationStore } from "@/stores/conversation";
import { useGroupStore } from "@/stores/group";
import { useMessageStore, type SendMediaInput } from "@/stores/message";
import { usePreferencesStore } from "@/stores/preferences";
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
const prefs = usePreferencesStore();
const router = useRouter();
const pageError = ref("");
const editingMessageId = ref<number | null>(null);
const editSaving = ref(false);
const editError = ref("");
const manageVisible = ref(false);
const detailVisible = ref(false);
let callManager: CallManager | undefined;
const callState = shallowRef<CallState>({ name: "idle" });
const localStream = shallowRef<MediaStream | null>(null);
const remoteStream = shallowRef<MediaStream | null>(null);
const muted = ref(false);
const cameraEnabled = ref(true);
const replyTarget = ref<LocalMessage | null>(null);
const forwardTarget = ref<LocalMessage | null>(null);
const forwardVisible = ref(false);
const forwarding = ref(false);
const forwardTargets = computed(() =>
  conversation.list.map((conv) => ({ id: conv.id, title: conversation.titleOf(conv) }))
);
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
  return conv ? conversation.titleOf(conv) : t("用户 {id}", { id: state.peerUserId });
});

const activeId = computed(() => conversation.activeId);
const activeConversation = computed(() => conversation.activeConversation);
const isPinned = computed(() => Boolean(activeConversation.value?.pinned));
const clearedSeq = computed(() => (activeId.value === null ? 0 : prefs.clearedSeqOf(activeId.value)));
const messages = computed(() => {
  if (activeId.value === null) return [];
  const all = messageStore.sortedMessages(activeId.value);
  const floor = clearedSeq.value;
  if (!floor) return all;
  // 清空聊天记录是账号级本地行为：只隐藏水位之前的服务端消息，未发送成功的本地消息仍要显示。
  return all.filter((msg) => msg.seq <= 0 || msg.seq > floor);
});
const activeBucket = computed(() => (activeId.value === null ? undefined : messageStore.buckets[activeId.value]));
const hasMore = computed(() => activeBucket.value?.hasMore ?? false);
const loadingMore = computed(() => activeBucket.value?.loadingMore ?? false);
const peerReadSeq = computed(() => activeBucket.value?.peerReadSeq ?? 0);
const headerTitle = computed(() => {
  const conv = activeConversation.value;
  if (!conv) return "";
  const title = conversation.titleOf(conv);
  if (title.startsWith(t("会话 "))) {
    const groupName = groupStore.allGroups.find((g) => g.conversationId === conv.id)?.name;
    if (groupName) return groupName;
  }
  return title;
});
const isGroupChat = computed(() => activeConversation.value?.type === 2);
const activeGroupId = computed<number | null>(() => {
  const conv = activeConversation.value;
  if (!conv || conv.type !== 2) return null;
  const gid = Number(conv.groupId ?? (conv.group as { groupId?: number } | undefined)?.groupId ?? 0);
  return Number.isFinite(gid) && gid > 0 ? gid : null;
});
const selfUser = computed(() => ({
  userId: auth.userId,
  nickname: auth.user?.nickname || auth.user?.account || t("我"),
  account: auth.user?.account,
  avatarFileId: auth.user?.avatarFileId
}));
const peerUser = computed(() => activeConversation.value?.peer);
const groupSenderMap = computed(() => {
  const map: Record<number, { userId: number; nickname?: string; account?: string; avatarFileId?: number }> = {};
  for (const member of groupStore.members) {
    map[member.userId] = {
      userId: member.userId,
      nickname: member.nicknameInGroup || member.nickname,
      account: member.account,
      avatarFileId: member.avatarFileId
    };
  }
  return map;
});

watch(
  activeGroupId,
  (groupId) => {
    if (groupId === null) return;
    void groupStore.fetchMembers(groupId).catch(() => undefined);
  },
  { immediate: true }
);

function goCreateGroup(): void {
  void router.push({ name: "groups", query: { create: "1" } });
}

watch(
  () => groupStore.lastDisbandedGroupId,
  (groupId) => {
    if (groupId === null || activeGroupId.value === null || groupId !== activeGroupId.value) return;
    ElMessage.warning(t("群已解散"));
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

const autoDownloadedIds = new Set<number>();

function messageContentOf(message: LocalMessage): Record<string, unknown> {
  const raw = message.content;
  if (raw && typeof raw === "object") return raw as Record<string, unknown>;
  if (typeof raw === "string") {
    try {
      const parsed: unknown = JSON.parse(raw);
      if (parsed && typeof parsed === "object") return parsed as Record<string, unknown>;
    } catch {
      return {};
    }
  }
  return {};
}

watch(
  [messages, () => prefs.prefs.files.autoDownload],
  ([list, enabled]) => {
    if (!enabled) return;
    for (const msg of list) {
      if (msg.msgType !== MSG_TYPE_FILE || msg.senderId === auth.userId || msg.id <= 0) continue;
      if (msg.uploading || msg.failed || autoDownloadedIds.has(msg.id)) continue;
      const content = messageContentOf(msg);
      const fileId = typeof content.fileId === "number" ? content.fileId : 0;
      const size = typeof content.size === "number" ? content.size : 0;
      if (fileId <= 0 || size > runtime.file.autoDownloadMaxSize) continue;
      autoDownloadedIds.add(msg.id);
      void autoDownloadFile(fileId, size);
    }
  },
  { immediate: true }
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

async function onComposerMedia(
  payload: { kind: ComposerMediaKind; file: File },
  targetConversationId: number | null = activeId.value
): Promise<void> {
  const convId = targetConversationId;
  if (convId === null) return;
  pageError.value = "";
  try {
    let input: SendMediaInput;
    if (payload.kind === "image") {
      const meta = await probeImage(payload.file);
      input = {
        msgType: MSG_TYPE_IMAGE,
        file: payload.file,
        filename: payload.file.name || "image",
        category: FILE_CATEGORY_IMAGE,
        width: meta.width,
        height: meta.height
      };
    } else if (payload.kind === "video") {
      const meta = await probeVideo(payload.file);
      const poster = await captureVideoPoster(payload.file);
      input = {
        msgType: MSG_TYPE_VIDEO,
        file: payload.file,
        filename: payload.file.name || "video.mp4",
        category: FILE_CATEGORY_VIDEO,
        duration: meta.duration,
        width: meta.width,
        height: meta.height,
        poster,
        posterFilename: `${(payload.file.name || "video").replace(/\.[^.]+$/, "")}-poster.jpg`
      };
    } else {
      input = {
        msgType: MSG_TYPE_FILE,
        file: payload.file,
        filename: payload.file.name || "file",
        category: FILE_CATEGORY_FILE
      };
    }
    const clientMsgId = messageStore.enqueueMedia(convId, input);
    await messageStore.processMedia(convId, clientMsgId);
  } catch (err) {
    if (isUploadCancelled(err)) return;
    const message = err instanceof Error && err.message ? err.message : t("上传失败，请重试");
    pageError.value = message;
    ElMessage.error(message);
  }
}

let mediaSendQueue: Promise<void> = Promise.resolve();

function queueComposerMedia(payload: { kind: ComposerMediaKind; file: File }): void {
  // Bind the batch to the conversation active at selection time so switching
  // chats while earlier files upload cannot redirect the rest.
  const convId = activeId.value;
  if (convId === null) return;
  if (payload.kind === "file") {
    // Show every selected file's upload bubble immediately, then upload in order.
    let clientMsgId: string;
    try {
      clientMsgId = messageStore.enqueueMedia(convId, {
        msgType: MSG_TYPE_FILE,
        file: payload.file,
        filename: payload.file.name || "file",
        category: FILE_CATEGORY_FILE
      });
    } catch (err) {
      const message = err instanceof Error && err.message ? err.message : t("上传失败，请重试");
      pageError.value = message;
      ElMessage.error(message);
      return;
    }
    mediaSendQueue = mediaSendQueue.then(() => messageStore.processMedia(convId, clientMsgId)).catch(() => undefined);
    return;
  }
  mediaSendQueue = mediaSendQueue.then(() => onComposerMedia(payload, convId)).catch(() => undefined);
}

async function downloadMessage(messageId: number): Promise<void> {
  const message = messages.value.find((item) => item.id === messageId);
  if (!message) return;
  const content = messageContentOf(message);
  const fileId = typeof content.fileId === "number" ? content.fileId : 0;
  if (fileId <= 0) return;
  const filename = typeof content.name === "string" && content.name.trim() ? content.name : undefined;
  try {
    await downloadFile(fileId, { filename });
  } catch (err) {
    ElMessage.error(err instanceof Error && err.message ? err.message : t("文件下载失败，请稍后重试"));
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
    const message = err instanceof Error && err.message ? err.message : t("上传失败，请重试");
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
    await Promise.all([groupStore.fetchMine("created"), groupStore.fetchMine("joined")]);
  } catch (err) {
    warnDebug("group list", err);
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
  editingMessageId.value = null;
  editError.value = "";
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

function startEdit(messageId: number): void {
  editingMessageId.value = messageId;
  editError.value = "";
  pageError.value = "";
}

function cancelEdit(): void {
  editingMessageId.value = null;
  editError.value = "";
}

async function submitEdit(payload: { messageId: number; text: string }): Promise<void> {
  if (activeId.value === null || editSaving.value) return;
  editSaving.value = true;
  editError.value = "";
  pageError.value = "";
  try {
    await messageStore.editText(activeId.value, payload.messageId, payload.text);
    editingMessageId.value = null;
  } catch (err) {
    editError.value = errorMessage(-1, err instanceof Error ? err.message : "");
  } finally {
    editSaving.value = false;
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

async function favoriteMessage(messageId: number): Promise<void> {
  if (!messageId) return;
  try {
    await addFavorite(messageId);
    ElMessage.success(t("已收藏"));
  } catch (err) {
    ElMessage.error(errorMessage(-1, err instanceof Error ? err.message : ""));
  }
}

function openForward(messageId: number): void {
  if (!messageId) return;
  forwardTarget.value = messages.value.find((msg) => msg.id === messageId) ?? null;
  if (forwardTarget.value) forwardVisible.value = true;
}

async function confirmForward(targetConversationId: number): Promise<void> {
  const source = forwardTarget.value;
  if (!source || forwarding.value) return;
  forwarding.value = true;
  try {
    await messageStore.forwardMessage(source.id, targetConversationId);
    ElMessage.success(t("已转发"));
    forwardVisible.value = false;
    forwardTarget.value = null;
  } catch (err) {
    ElMessage.error(errorMessage(-1, err instanceof Error ? err.message : ""));
  } finally {
    forwarding.value = false;
  }
}

function onDetailCleared(conversationId: number): void {
  if (conversationId !== activeId.value) return;
  replyTarget.value = null;
}

function onDetailLeft(): void {
  detailVisible.value = false;
  manageVisible.value = false;
  conversation.activeId = null;
  void router.push({ name: "chat" });
}

</script>

<template>
  <div class="chat-page" data-testid="chat-view">
    <div class="shell-layout">
      <AppNav />
      <ConversationList
        :conversations="conversation.list"
        :active-id="conversation.activeId"
        :groups="groupStore.allGroups"
        @select="selectConversation"
        @create-group="goCreateGroup"
      >
        <template #footer>
          <StatusBanner />
        </template>
      </ConversationList>
      <main class="chat-main">
        <header class="chat-header">
          <div class="chat-header-title">
            <strong data-testid="chat-header-title">{{ headerTitle || $t("请选择会话") }}</strong>
          </div>
          <div class="chat-header-actions">
            <button
              v-if="isSingleChat"
              type="button"
              class="icon-button"
              :title="$t('语音通话')"
              :aria-label="$t('语音通话')"
              data-testid="call-audio-button"
              :disabled="!connection.connected || callState.name !== 'idle'"
              @click="startCall('audio')"
            >
              <BaseIcon name="phone" :size="19" />
            </button>
            <button
              v-if="isSingleChat"
              type="button"
              class="icon-button"
              :title="$t('视频通话')"
              :aria-label="$t('视频通话')"
              data-testid="call-video-button"
              :disabled="!connection.connected || callState.name !== 'idle'"
              @click="startCall('video')"
            >
              <BaseIcon name="video-call" :size="19" />
            </button>
            <button
              v-if="activeConversation"
              type="button"
              class="icon-button"
              :class="{ active: isPinned }"
              :title="isPinned ? $t('取消置顶') : $t('置顶会话')"
              :aria-label="isPinned ? $t('取消置顶') : $t('置顶会话')"
              data-testid="pin-button"
              @click="togglePin"
            >
              <BaseIcon name="pin" :size="18" />
            </button>
            <button
              v-if="activeGroupId !== null"
              type="button"
              class="icon-button"
              :title="$t('群成员管理')"
              :aria-label="$t('群成员管理')"
              data-testid="open-group-manage"
              @click="manageVisible = true"
            >
              <BaseIcon name="contacts" :size="18" />
            </button>
            <button
              v-if="activeConversation && activeId !== null"
              type="button"
              class="icon-button"
              :class="{ active: detailVisible }"
              :title="$t('聊天信息')"
              :aria-label="$t('聊天信息')"
              data-testid="open-chat-detail"
              @click="detailVisible = !detailVisible"
            >
              <BaseIcon name="more" :size="20" />
            </button>
          </div>
        </header>
        <div v-if="pageError" class="login-error" data-testid="page-error">{{ pageError }}</div>
        <div class="chat-body">
          <div class="chat-column">
            <template v-if="activeId !== null">
              <MessageList
                :key="activeId"
                :messages="messages"
                :self-id="auth.userId"
                :self-user="selfUser"
                :peer-user="peerUser"
                :sender-map="isGroupChat ? groupSenderMap : undefined"
                :show-sender-name="isGroupChat && prefs.prefs.showSenderName"
                :peer-read-seq="peerReadSeq"
                :has-more="hasMore"
                :loading-more="loadingMore"
                :editing-message-id="editingMessageId"
                :edit-saving="editSaving"
                :edit-error="editError"
                @load-more="loadMore"
                @retry="retry"
                @recall="recall"
                @start-edit="startEdit"
                @submit-edit="submitEdit"
                @cancel-edit="cancelEdit"
                @cancel-upload="cancelUpload"
                @reply="setReplyTarget"
                @favorite="favoriteMessage"
                @forward="openForward"
                @download="downloadMessage"
              />
              <Composer
                :disabled="!connection.connected"
                :reply-to="replyTarget ? { label: replyToLabel } : null"
                :video-call-enabled="isSingleChat && connection.connected && callState.name === 'idle'"
                @send="sendText"
                @media="queueComposerMedia"
                @voice="onComposerVoice"
                @video-call="startCall('video')"
                @cancel-reply="replyTarget = null"
              />
            </template>
            <div v-else class="chat-placeholder">
              <div class="empty-illustration"><BaseIcon name="chat" :size="46" /></div>
              <strong>{{ $t("选择一个会话开始聊天") }}</strong>
              <span>{{ $t("从左侧选择好友或群聊，或前往通讯录发起新对话") }}</span>
            </div>
          </div>
          <GroupDetailDrawer
            v-if="isGroupChat"
            v-model="detailVisible"
            :conversation-id="activeId"
            :group-id="activeGroupId"
            @left="onDetailLeft"
            @cleared="onDetailCleared"
          />
          <ChatDetailDrawer
            v-else
            v-model="detailVisible"
            :conversation-id="activeId"
            @cleared="onDetailCleared"
            @call="startCall"
          />
        </div>
      </main>
    </div>
    <GroupManageDrawer v-model="manageVisible" :group-id="activeGroupId" />
    <ForwardDialog
      v-model="forwardVisible"
      :targets="forwardTargets"
      :submitting="forwarding"
      @confirm="confirmForward"
    />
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
      :peer-user="activeConversation?.peer ?? null"
      :local-stream="callState.name === 'connected' ? localStream : null"
      :remote-stream="callState.name === 'connected' ? remoteStream : null"
      :muted="muted"
      :camera-enabled="cameraEnabled"
      @hangup="hangupCall"
      @toggle-mute="toggleMute"
      @toggle-camera="toggleCamera"
      @dismiss="dismissCall"
    />
  </div>
</template>
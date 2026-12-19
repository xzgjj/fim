<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from "vue";

import BaseIcon from "@/components/BaseIcon.vue";
import { runtime } from "@/config/runtime";
import MessageCallRecord from "@/components/chat/MessageCallRecord.vue";
import MessageFile from "@/components/chat/MessageFile.vue";
import MessageImage from "@/components/chat/MessageImage.vue";
import MessageVideo from "@/components/chat/MessageVideo.vue";
import MessageVoice from "@/components/chat/MessageVoice.vue";
import UserAvatar from "@/components/UserAvatar.vue";
import type { CallRecordContent, LocalMessage } from "@/types";
import {
  MSG_STATUS_RECALLED,
  MSG_TYPE_CALL_RECORD,
  MSG_TYPE_FILE,
  MSG_TYPE_IMAGE,
  MSG_TYPE_RECALL,
  MSG_TYPE_SYSTEM,
  MSG_TYPE_TEXT,
  MSG_TYPE_VIDEO,
  MSG_TYPE_VOICE
} from "@/types";
import { t } from "@/i18n/locales";
import { formatMessageTime } from "@/utils/time";
import { messagePreview } from "@/utils/format";
import { linkifyText } from "@/utils/linkify";
import type { ChatUserBrief } from "@/types/social";

const props = defineProps<{
  message: LocalMessage;
  selfId: number;
  peerReadSeq: number;
  quotedMessage?: LocalMessage;
  selfUser?: ChatUserBrief;
  peerUser?: ChatUserBrief;
  sender?: ChatUserBrief;
  showSenderName?: boolean;
  editing?: boolean;
  editSaving?: boolean;
  editError?: string;
}>();

const emit = defineEmits<{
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

const isSelf = computed(() => props.message.senderId === props.selfId);

const avatarUser = computed<ChatUserBrief>(() => {
  if (isSelf.value) return props.selfUser ?? { userId: props.selfId, nickname: t("我") };
  if (props.sender) return props.sender;
  if (props.peerUser) return props.peerUser;
  return { userId: props.message.senderId, nickname: t("用户 {id}", { id: props.message.senderId }) };
});
const avatarName = computed(
  () => avatarUser.value.nickname || avatarUser.value.account || t("用户 {id}", { id: avatarUser.value.userId })
);

function contentRecord(raw: unknown): Record<string, unknown> {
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

const content = computed(() => contentRecord(props.message.content));

const text = computed(() => {
  if (typeof content.value.text === "string") return content.value.text;
  return typeof props.message.content === "string" ? props.message.content : "";
});

function numberField(key: string): number {
  const value = content.value[key];
  return typeof value === "number" && Number.isFinite(value) ? value : 0;
}

function stringField(key: string): string {
  const value = content.value[key];
  return typeof value === "string" ? value : "";
}

const fileId = computed(() => numberField("fileId"));
const posterFileId = computed(() => numberField("posterFileId") || undefined);
const callRecord = computed<CallRecordContent>(() => ({
  callId: stringField("callId"),
  media: content.value.media === "video" ? "video" : "audio",
  duration: numberField("duration"),
  status: numberField("status")
}));

const isRecalled = computed(() => props.message.status === MSG_STATUS_RECALLED);
const isSystem = computed(() => props.message.msgType === MSG_TYPE_SYSTEM);
const isRecallTip = computed(() => props.message.msgType === MSG_TYPE_RECALL);
const recallTipText = computed(() => {
  const operatorId = numberField("operatorId");
  if (operatorId === props.selfId) return t("你撤回了一条消息");
  return t("{name}撤回了一条消息", { name: avatarName.value });
});
const isText = computed(() => props.message.msgType === MSG_TYPE_TEXT);
const read = computed(() => isSelf.value && props.peerReadSeq >= props.message.seq && props.message.seq > 0);
const timeLabel = computed(() => formatMessageTime(props.message.createdAt));
const canRecall = computed(
  () =>
    isSelf.value &&
    !isRecalled.value &&
    !props.message.sending &&
    !props.message.uploading &&
    !props.message.failed &&
    props.message.id > 0
);
const canEdit = computed(
  () =>
    isSelf.value &&
    isText.value &&
    !isRecalled.value &&
    !props.message.sending &&
    !props.message.uploading &&
    !props.message.failed &&
    props.message.id > 0
);
const editDraft = ref("");
const localEditError = ref("");
watch(
  () => props.editing,
  (active) => {
    if (active) {
      editDraft.value = text.value;
      localEditError.value = "";
    }
  },
  { immediate: true }
);
const uploadProgress = computed(() => Math.min(100, Math.max(0, props.message.uploadProgress ?? 0)));
const quotedPreview = computed(() =>
  props.quotedMessage ? messagePreview(props.quotedMessage.msgType, props.quotedMessage.content) : ""
);
const canReply = computed(
  () => !isRecalled.value && !props.message.uploading && !props.message.sending && !props.message.failed && props.message.id > 0
);
const canFavorite = computed(
  () => !isRecalled.value && !props.message.uploading && !props.message.sending && !props.message.failed && props.message.id > 0
);
const canForward = computed(
  () =>
    canReply.value &&
    props.message.msgType >= MSG_TYPE_TEXT &&
    props.message.msgType <= MSG_TYPE_VIDEO
);
const canDownload = computed(
  () =>
    canReply.value &&
    [MSG_TYPE_IMAGE, MSG_TYPE_FILE, MSG_TYPE_VOICE, MSG_TYPE_VIDEO].includes(props.message.msgType) &&
    fileId.value > 0
);
const textSegments = computed(() => linkifyText(text.value));
const hasActions = computed(
  () => canReply.value || canFavorite.value || canForward.value || canEdit.value || canRecall.value || canDownload.value
);

const menuOpen = ref(false);
const menuX = ref(0);
const menuY = ref(0);
const menuRef = ref<HTMLElement | null>(null);

function closeMenu(): void {
  menuOpen.value = false;
}

function onContextMenu(event: MouseEvent): void {
  event.preventDefault();
  if (!hasActions.value) return;
  const width = 148;
  const height = 260;
  menuX.value = Math.max(8, Math.min(event.clientX, window.innerWidth - width - 8));
  menuY.value = Math.max(8, Math.min(event.clientY, window.innerHeight - height - 8));
  menuOpen.value = true;
}

function onDocumentPointerDown(event: PointerEvent): void {
  const target = event.target;
  if (target instanceof Node && menuRef.value?.contains(target)) return;
  closeMenu();
}

function onDocumentKeydown(event: KeyboardEvent): void {
  if (event.key === "Escape") closeMenu();
}

function removeMenuListeners(): void {
  document.removeEventListener("pointerdown", onDocumentPointerDown, true);
  document.removeEventListener("keydown", onDocumentKeydown);
  window.removeEventListener("resize", closeMenu);
  window.removeEventListener("scroll", closeMenu, true);
}

watch(menuOpen, (open) => {
  removeMenuListeners();
  if (!open) return;
  document.addEventListener("pointerdown", onDocumentPointerDown, true);
  document.addEventListener("keydown", onDocumentKeydown);
  window.addEventListener("resize", closeMenu);
  window.addEventListener("scroll", closeMenu, true);
});

onBeforeUnmount(() => {
  removeMenuListeners();
  menuOpen.value = false;
});

function emitReply(): void {
  closeMenu();
  emit("reply", props.message.id);
}

function emitForward(): void {
  closeMenu();
  emit("forward", props.message.id);
}

function emitFavorite(): void {
  closeMenu();
  emit("favorite", props.message.id);
}

function emitRecall(): void {
  closeMenu();
  emit("recall", props.message.id);
}

function emitDownload(): void {
  closeMenu();
  emit("download", props.message.id);
}

function startEdit(): void {
  closeMenu();
  localEditError.value = "";
  emit("start-edit", props.message.id);
}

function submitEdit(): void {
  localEditError.value = "";
  const value = editDraft.value;
  if (!value.trim()) {
    localEditError.value = t("消息不能为空");
    return;
  }
  if (value.length > runtime.msg.textMaxLen) {
    localEditError.value = t("消息不能超过 {max} 个字符", { max: runtime.msg.textMaxLen });
    return;
  }
  if (props.editSaving) return;
  emit("submit-edit", { messageId: props.message.id, text: value });
}

function cancelEdit(): void {
  localEditError.value = "";
  emit("cancel-edit");
}
</script>

<template>
  <div v-if="isRecalled" class="message-row" data-testid="message-recalled">
    <div class="recalled-tip">{{ $t("消息已撤回") }}</div>
  </div>
  <div v-else-if="isSystem" class="message-row" data-testid="message-system">
    <div class="system-tip">{{ text }}</div>
  </div>
  <div v-else-if="isRecallTip" class="message-row" data-testid="message-recall-tip">
    <div class="system-tip">{{ recallTipText }}</div>
  </div>
  <div v-else :class="['message-row', { self: isSelf }]" data-testid="message-row" @contextmenu="onContextMenu">
    <UserAvatar
      class="message-avatar"
      :user-id="avatarUser.userId"
      :avatar-file-id="avatarUser.avatarFileId"
      :name="avatarName"
      :size="36"
    />
    <div class="message-content">
      <div v-if="!isSelf && showSenderName" class="message-sender-name">{{ avatarName }}</div>
      <div v-if="quotedPreview" class="message-quote" data-testid="message-quote">
        <BaseIcon name="reply" :size="12" />
        {{ $t("引用") }}：{{ quotedPreview }}
      </div>
      <div class="message-bubble-line">
        <div v-if="message.uploading" class="message-bubble upload-bubble" data-testid="upload-bubble">
          <span class="upload-name">{{ message.uploadName || $t("上传中") }}</span>
          <span class="upload-percent" data-testid="upload-progress">{{ uploadProgress }}%</span>
          <progress :value="uploadProgress" max="100" />
          <button
            type="button"
            class="upload-cancel"
            data-testid="upload-cancel"
            @click="emit('cancel-upload', message.clientMsgId ?? '')"
          >
            {{ $t("取消上传") }}
          </button>
        </div>
        <div v-else-if="message.uploadError" class="message-bubble upload-bubble upload-failed" data-testid="upload-failed">
          <span class="upload-name">{{ message.uploadName || message.uploadError }}</span>
          <span class="upload-error">{{ message.uploadError }}</span>
        </div>
        <div v-else-if="isText && editing" class="message-edit-box" data-testid="message-edit-box">
          <textarea
            v-model="editDraft"
            class="message-edit-input"
            data-testid="message-edit-input"
            :maxlength="runtime.msg.textMaxLen"
            rows="2"
            @keydown.enter.exact.prevent="submitEdit"
            @keydown.esc.prevent="cancelEdit"
          />
          <div v-if="editError || localEditError" class="message-edit-error" data-testid="message-edit-error">
            {{ editError || localEditError }}
          </div>
          <div class="message-edit-actions">
            <button type="button" class="message-edit-button" data-testid="message-edit-cancel" @click="cancelEdit">{{ $t("取消") }}</button>
            <button
              type="button"
              class="message-edit-button primary"
              data-testid="message-edit-save"
              :disabled="editSaving"
              @click="submitEdit"
            >
              {{ $t("保存") }}
            </button>
          </div>
        </div>
        <div v-else-if="isText" class="message-bubble" data-testid="message-text"><template v-for="(segment, index) in textSegments" :key="index"><a
              v-if="segment.type === 'link'"
              class="message-link"
              :href="segment.href"
              target="_blank"
              rel="noopener noreferrer"
            >{{ segment.text }}</a><template v-else>{{ segment.text }}</template></template></div>
        <div v-else-if="message.msgType === MSG_TYPE_IMAGE" class="message-bubble media-bubble" data-testid="message-image-bubble">
          <MessageImage :file-id="fileId" :name="stringField('name') || undefined" :width="numberField('width') || undefined" :height="numberField('height') || undefined" />
        </div>
        <div v-else-if="message.msgType === MSG_TYPE_FILE" class="message-bubble media-bubble" data-testid="message-file-bubble">
          <MessageFile :file-id="fileId" :name="stringField('name')" :size="numberField('size') || undefined" />
        </div>
        <div v-else-if="message.msgType === MSG_TYPE_VOICE" class="message-bubble media-bubble" data-testid="message-voice-bubble">
          <MessageVoice :file-id="fileId" :duration="numberField('duration')" />
        </div>
        <div v-else-if="message.msgType === MSG_TYPE_VIDEO" class="message-bubble media-bubble" data-testid="message-video-bubble">
          <MessageVideo
            :file-id="fileId"
            :poster-file-id="posterFileId"
            :duration="numberField('duration')"
            :width="numberField('width') || undefined"
            :height="numberField('height') || undefined"
          />
        </div>
        <div v-else-if="message.msgType === MSG_TYPE_CALL_RECORD" class="message-bubble" data-testid="message-call-bubble">
          <MessageCallRecord :content="callRecord" />
        </div>
        <div v-else class="message-bubble unsupported-bubble" data-testid="message-other">
          <BaseIcon name="file" :size="15" />
          {{ $t("该消息类型暂不支持查看，请升级客户端") }}
        </div>
      </div>
      <div class="message-meta">
        <span v-if="timeLabel" class="message-time">{{ timeLabel }}</span>
        <span v-if="message.editedAt && !isRecalled" class="message-edited" data-testid="message-edited">{{ $t("已编辑") }}</span>
        <span v-if="message.uploading" data-testid="message-uploading">{{ $t("上传中…") }}</span>
        <span v-else-if="message.sending" data-testid="message-sending">{{ $t("发送中…") }}</span>
        <span v-else-if="read" data-testid="message-read">{{ $t("已读") }}</span>
        <button
          v-if="message.failed"
          class="message-failed"
          data-testid="retry-message"
          @click="emit('retry', message.clientMsgId ?? '')"
        >
          {{ message.uploadError ? $t("上传失败，可重试") : $t("发送失败，可重试") }}
        </button>
      </div>
    </div>
    <Teleport to="body">
      <div
        v-if="menuOpen"
        ref="menuRef"
        class="message-context-menu"
        role="menu"
        data-testid="message-context-menu"
        :style="{ left: `${menuX}px`, top: `${menuY}px` }"
        @contextmenu.prevent
      >
        <button v-if="canReply" type="button" role="menuitem" class="message-context-menu-item" data-testid="reply-message" @click="emitReply">
          {{ $t("回复") }}
        </button>
        <button v-if="canForward" type="button" role="menuitem" class="message-context-menu-item" data-testid="forward-message" @click="emitForward">
          {{ $t("转发") }}
        </button>
        <button v-if="canFavorite" type="button" role="menuitem" class="message-context-menu-item" data-testid="favorite-message" @click="emitFavorite">
          {{ $t("收藏") }}
        </button>
        <button v-if="canDownload" type="button" role="menuitem" class="message-context-menu-item" data-testid="download-message" @click="emitDownload">
          {{ $t("下载") }}
        </button>
        <button v-if="canEdit" type="button" role="menuitem" class="message-context-menu-item" data-testid="edit-message" @click="startEdit">
          {{ $t("编辑") }}
        </button>
        <button
          v-if="canRecall"
          type="button"
          role="menuitem"
          class="message-context-menu-item danger"
          data-testid="recall-message"
          @click="emitRecall"
        >
          {{ $t("撤回") }}
        </button>
      </div>
    </Teleport>
  </div>
</template>
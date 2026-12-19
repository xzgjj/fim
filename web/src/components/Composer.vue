<script setup lang="ts">
import { computed, ref } from "vue";

import BaseIcon from "@/components/BaseIcon.vue";
import VoiceRecordDialog from "@/components/chat/VoiceRecordDialog.vue";
import { runtime } from "@/config/runtime";
import { t } from "@/i18n/locales";
import { isVideoFile, validateLocalFile } from "@/media/uploader";

export type ComposerMediaKind = "image" | "file" | "video";

const props = withDefaults(
  defineProps<{
    disabled: boolean;
    replyTo?: { label: string } | null;
    videoCallEnabled?: boolean;
  }>(),
  { replyTo: null, videoCallEnabled: true }
);

const emit = defineEmits<{
  (e: "send", text: string): void;
  (e: "media", payload: { kind: ComposerMediaKind; file: File }): void;
  (e: "voice", payload: { blob: Blob; filename: string; duration: number }): void;
  (e: "video-call"): void;
  (e: "cancel-reply"): void;
}>();

const EMOJIS = ["😀", "😄", "😊", "😉", "😍", "🤔", "👍", "👏", "🎉", "❤️", "😂", "🙏"];
const IMAGE_ACCEPT =
  ".jpg,.jpeg,.png,.gif,.webp,.bmp,.avif,.heic,.heif,.tif,.tiff,image/jpeg,image/png,image/gif,image/webp,image/bmp,image/avif,image/heic,image/heif,image/tiff";
const FILE_ACCEPT =
  ".doc,.docx,.xls,.xlsx,.ppt,.pptx,.pdf,.txt,.md,.csv,.rtf,.html,.zip,.rar,.7z,.exe,.mp3,.wav,.ogg,.oga,.opus,.m4a,.aac,.mp4,.m4v,.mov,.webm,.mkv,.avi,.wmv,.flv,.3gp,.mpg,.mpeg,.ts";

const text = ref("");
const localError = ref("");
const imageInput = ref<HTMLInputElement | null>(null);
const fileInput = ref<HTMLInputElement | null>(null);
const voiceOpen = ref(false);
const emojiOpen = ref(false);

const maxLen = computed(() => runtime.msg.textMaxLen);

function submit(): void {
  localError.value = "";
  const value = text.value;
  if (value.trim().length === 0) {
    localError.value = t("消息不能为空");
    return;
  }
  if (value.length > maxLen.value) {
    localError.value = t("消息不能超过 {max} 个字符", { max: maxLen.value });
    return;
  }
  if (props.disabled) return;
  emit("send", value);
  text.value = "";
  emojiOpen.value = false;
}

function onKeydown(event: KeyboardEvent): void {
  if (event.key === "Enter" && !event.shiftKey) {
    event.preventDefault();
    submit();
  }
}

function pick(kind: "image" | "file"): void {
  if (props.disabled) return;
  localError.value = "";
  emojiOpen.value = false;
  const input = kind === "image" ? imageInput.value : fileInput.value;
  input?.click();
}

function onFileChange(kind: "image" | "file", event: Event): void {
  const input = event.target as HTMLInputElement | null;
  const files = Array.from(input?.files ?? []);
  if (input) input.value = "";
  if (files.length === 0) return;
  if (files.length > runtime.file.maxCount) {
    localError.value = t("一次最多发送 {max} 个文件，请打包压缩后发送", { max: runtime.file.maxCount });
    return;
  }
  const resolved = files.map((file) => {
    // WeChat exposes one "文件" entry; video clips picked there keep the video bubble.
    const mediaKind: ComposerMediaKind =
      kind === "image" ? "image" : isVideoFile(file) ? "video" : "file";
    return { kind: mediaKind, file };
  });
  for (const item of resolved) {
    const error = validateLocalFile(item.file, item.kind);
    if (error) {
      localError.value = error;
      return;
    }
  }
  localError.value = "";
  for (const item of resolved) emit("media", item);
}

function startVideoCall(): void {
  if (props.disabled || props.videoCallEnabled === false) return;
  localError.value = "";
  emojiOpen.value = false;
  voiceOpen.value = false;
  emit("video-call");
}

function openVoice(): void {
  if (props.disabled) return;
  localError.value = "";
  emojiOpen.value = false;
  voiceOpen.value = true;
}

function toggleEmoji(): void {
  if (props.disabled) return;
  emojiOpen.value = !emojiOpen.value;
}

function addEmoji(emoji: string): void {
  if (text.value.length + emoji.length > maxLen.value) return;
  text.value += emoji;
}

function onVoiceSend(payload: { blob: Blob; filename: string; duration: number }): void {
  emit("voice", payload);
  voiceOpen.value = false;
}

function onVoiceVisible(value: boolean): void {
  voiceOpen.value = value;
}
</script>

<template>
  <div class="composer" :class="{ disabled }" data-testid="composer">
    <div v-if="replyTo" class="composer-reply" data-testid="composer-reply">
      <BaseIcon name="reply" :size="14" />
      <span class="composer-reply-label">{{ $t("回复") }}：{{ replyTo.label }}</span>
      <button type="button" class="composer-reply-close" :aria-label="$t('取消引用')" data-testid="cancel-reply" @click="emit('cancel-reply')">
        <BaseIcon name="close" :size="13" />
      </button>
    </div>
    <div class="composer-toolbar" role="toolbar" :aria-label="$t('消息工具栏')">
      <button
        type="button"
        class="composer-tool"
        :class="{ active: emojiOpen }"
        :disabled="disabled"
        :data-tip="$t('表情')"
        :title="$t('表情')"
        :aria-label="$t('表情')"
        @click="toggleEmoji"
      >
        <BaseIcon name="emoji" :size="21" />
      </button>
      <button
        type="button"
        class="composer-tool"
        data-testid="composer-file"
        :disabled="disabled"
        :data-tip="$t('文件')"
        :title="$t('文件')"
        :aria-label="$t('文件')"
        @click="pick('file')"
      >
        <BaseIcon name="file" :size="21" />
      </button>
      <button
        type="button"
        class="composer-tool"
        data-testid="composer-image"
        :disabled="disabled"
        :data-tip="$t('图片')"
        :title="$t('图片')"
        :aria-label="$t('图片')"
        @click="pick('image')"
      >
        <BaseIcon name="image" :size="21" />
      </button>
      <button
        type="button"
        class="composer-tool"
        :class="{ active: voiceOpen }"
        data-testid="composer-voice"
        :disabled="disabled"
        :data-tip="$t('语音')"
        :title="$t('语音')"
        :aria-label="$t('语音')"
        @click="openVoice"
      >
        <BaseIcon name="mic" :size="21" />
      </button>
      <button
        type="button"
        class="composer-tool"
        data-testid="composer-video"
        :disabled="disabled || videoCallEnabled === false"
        :data-tip="$t('视频通话')"
        :title="$t('视频通话')"
        :aria-label="$t('视频通话')"
        @click="startVideoCall"
      >
        <BaseIcon name="video-call" :size="21" />
      </button>
    </div>
    <div v-if="emojiOpen" class="emoji-panel" data-testid="emoji-panel">
      <button
        v-for="emoji in EMOJIS"
        :key="emoji"
        type="button"
        class="emoji-item"
        @click="addEmoji(emoji)"
      >
        {{ emoji }}
      </button>
    </div>
    <textarea
      v-model="text"
      data-testid="composer-input"
      :rows="3"
      :maxlength="maxLen"
      :disabled="disabled"
      :placeholder="$t('输入消息，Enter 发送，Shift+Enter 换行')"
      @keydown="onKeydown"
    />
    <div class="composer-footer">
      <span :class="{ 'composer-error': localError.length > 0 }" data-testid="composer-hint">
        {{ localError || `${text.length}/${maxLen}` }}
      </span>
      <button
        type="button"
        class="composer-send-button"
        data-testid="composer-send"
        :disabled="disabled"
        @click="submit"
      >
        <BaseIcon name="send" :size="15" />
        {{ $t("发送") }}
      </button>
    </div>
    <input
      ref="imageInput"
      class="hidden-input"
      type="file"
      multiple
      :accept="IMAGE_ACCEPT"
      data-testid="composer-image-input"
      @change="onFileChange('image', $event)"
    />
    <input
      ref="fileInput"
      class="hidden-input"
      type="file"
      multiple
      :accept="FILE_ACCEPT"
      data-testid="composer-file-input"
      @change="onFileChange('file', $event)"
    />
    <VoiceRecordDialog v-model="voiceOpen" @send="onVoiceSend" @update:model-value="onVoiceVisible" />
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from "vue";

import VoiceRecordDialog from "@/components/chat/VoiceRecordDialog.vue";
import { runtime } from "@/config/runtime";
import { validateLocalFile } from "@/media/uploader";

export type ComposerMediaKind = "image" | "file" | "video";

const props = defineProps<{
  disabled: boolean;
  replyTo?: { label: string } | null;
}>();

const emit = defineEmits<{
  (e: "send", text: string): void;
  (e: "media", payload: { kind: ComposerMediaKind; file: File }): void;
  (e: "voice", payload: { blob: Blob; filename: string; duration: number }): void;
  (e: "cancel-reply"): void;
}>();

const text = ref("");
const localError = ref("");
const imageInput = ref<HTMLInputElement | null>(null);
const fileInput = ref<HTMLInputElement | null>(null);
const videoInput = ref<HTMLInputElement | null>(null);
const voiceOpen = ref(false);

const maxLen = computed(() => runtime.msg.textMaxLen);

function submit(): void {
  localError.value = "";
  const value = text.value;
  if (value.trim().length === 0) {
    localError.value = "消息不能为空";
    return;
  }
  if (value.length > maxLen.value) {
    localError.value = `消息不能超过 ${maxLen.value} 个字符`;
    return;
  }
  if (props.disabled) return;
  emit("send", value);
  text.value = "";
}

function onKeydown(event: KeyboardEvent): void {
  if (event.key === "Enter" && !event.shiftKey) {
    event.preventDefault();
    submit();
  }
}

function pick(kind: ComposerMediaKind): void {
  if (props.disabled) return;
  localError.value = "";
  const input = kind === "image" ? imageInput.value : kind === "video" ? videoInput.value : fileInput.value;
  input?.click();
}

function onFileChange(kind: ComposerMediaKind, event: Event): void {
  const input = event.target as HTMLInputElement | null;
  const file = input?.files?.[0];
  if (input) input.value = "";
  if (!file) return;
  const error = validateLocalFile(file);
  if (error) {
    localError.value = error;
    return;
  }
  localError.value = "";
  emit("media", { kind, file });
}

function openVoice(): void {
  if (props.disabled) return;
  localError.value = "";
  voiceOpen.value = true;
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
  <div class="composer" data-testid="composer">
    <textarea
      v-model="text"
      data-testid="composer-input"
      :rows="2"
      :maxlength="maxLen"
      :disabled="disabled"
      placeholder="输入消息，Enter 发送，Shift+Enter 换行"
      @keydown="onKeydown"
    />
    <div v-if="replyTo" class="composer-reply" data-testid="composer-reply">
      <span class="composer-reply-label">回复：{{ replyTo.label }}</span>
      <button type="button" data-testid="cancel-reply" @click="emit('cancel-reply')">取消引用</button>
    </div>
    <div class="composer-toolbar">
      <button type="button" data-testid="composer-image" :disabled="disabled" title="图片" @click="pick('image')">
        图片
      </button>
      <button type="button" data-testid="composer-file" :disabled="disabled" title="文件" @click="pick('file')">
        文件
      </button>
      <button type="button" data-testid="composer-voice" :disabled="disabled" title="语音" @click="openVoice">
        语音
      </button>
      <button type="button" data-testid="composer-video" :disabled="disabled" title="视频" @click="pick('video')">
        视频
      </button>
      <input
        ref="imageInput"
        class="hidden-input"
        type="file"
        accept="image/*"
        data-testid="composer-image-input"
        @change="onFileChange('image', $event)"
      />
      <input
        ref="fileInput"
        class="hidden-input"
        type="file"
        data-testid="composer-file-input"
        @change="onFileChange('file', $event)"
      />
      <input
        ref="videoInput"
        class="hidden-input"
        type="file"
        accept="video/*"
        data-testid="composer-video-input"
        @change="onFileChange('video', $event)"
      />
    </div>
    <div class="composer-footer">
      <span :class="{ 'composer-error': localError.length > 0 }" data-testid="composer-hint">
        {{ localError || `${text.length}/${maxLen}` }}
      </span>
      <button type="button" data-testid="composer-send" :disabled="disabled" @click="submit">发送</button>
    </div>
    <VoiceRecordDialog v-model="voiceOpen" @send="onVoiceSend" @update:model-value="onVoiceVisible" />
  </div>
</template>
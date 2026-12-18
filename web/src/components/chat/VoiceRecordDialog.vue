<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from "vue";

import { runtime } from "@/config/runtime";
import {
  VoiceCancelledError,
  mapMediaError,
  startVoiceRecording,
  type VoiceRecordingHandle,
  type VoiceRecordingResult
} from "@/media/voiceRecorder";

const props = defineProps<{
  modelValue: boolean;
}>();

const emit = defineEmits<{
  (e: "update:modelValue", value: boolean): void;
  (e: "send", payload: { blob: Blob; filename: string; duration: number }): void;
}>();

type Phase = "idle" | "requesting" | "recording" | "recorded" | "error";

const phase = ref<Phase>("idle");
const elapsed = ref(0);
const errorText = ref("");
const previewUrl = ref("");
const recorded = ref<VoiceRecordingResult | null>(null);
const maxSeconds = computed(() => runtime.voice.maxDuration);
let handle: VoiceRecordingHandle | null = null;
let timer: ReturnType<typeof setInterval> | undefined;
let startedAt = 0;
let session = 0;

function stopTimer(): void {
  if (timer !== undefined) clearInterval(timer);
  timer = undefined;
}

function revokePreview(): void {
  if (previewUrl.value.startsWith("blob:")) {
    URL.revokeObjectURL(previewUrl.value);
  }
  previewUrl.value = "";
}

function releaseRecording(): void {
  stopTimer();
  if (handle) {
    handle.cancel();
    handle = null;
  }
}

async function begin(): Promise<void> {
  const current = ++session;
  releaseRecording();
  revokePreview();
  recorded.value = null;
  errorText.value = "";
  elapsed.value = 0;
  phase.value = "requesting";
  let next: VoiceRecordingHandle;
  try {
    next = await startVoiceRecording(maxSeconds.value);
  } catch (err) {
    if (current !== session) return;
    phase.value = "error";
    errorText.value = mapMediaError(err);
    return;
  }
  if (current !== session || !props.modelValue) {
    next.cancel();
    return;
  }
  handle = next;
  startedAt = Date.now();
  phase.value = "recording";
  timer = setInterval(() => {
    elapsed.value = Math.min(maxSeconds.value, Math.floor((Date.now() - startedAt) / 1000));
  }, 250);
  next.result.then(
    (result) => {
      if (current !== session) return;
      stopTimer();
      handle = null;
      recorded.value = result;
      previewUrl.value = URL.createObjectURL(result.blob);
      phase.value = "recorded";
    },
    (err: unknown) => {
      if (current !== session || err instanceof VoiceCancelledError) return;
      stopTimer();
      handle = null;
      phase.value = "error";
      errorText.value = mapMediaError(err);
    }
  );
}

function stopEarly(): void {
  if (phase.value !== "recording" || !handle) return;
  elapsed.value = Math.min(maxSeconds.value, Math.max(1, Math.round((Date.now() - startedAt) / 1000)));
  handle.stop();
}

function closeDialog(): void {
  session += 1;
  releaseRecording();
  revokePreview();
  recorded.value = null;
  phase.value = "idle";
  stopTimer();
  emit("update:modelValue", false);
}

function sendRecording(): void {
  const result = recorded.value;
  if (!result) return;
  emit("send", { blob: result.blob, filename: result.filename, duration: result.duration });
  closeDialog();
}

watch(
  () => props.modelValue,
  (open) => {
    if (open) {
      void begin();
    } else {
      session += 1;
      releaseRecording();
      revokePreview();
      recorded.value = null;
      phase.value = "idle";
      stopTimer();
    }
  }
);

onBeforeUnmount(() => {
  session += 1;
  releaseRecording();
  revokePreview();
  stopTimer();
});
</script>

<template>
  <div v-if="modelValue" class="voice-dialog-mask" data-testid="voice-dialog" role="dialog" aria-modal="true">
    <div class="voice-dialog">
      <h3>录制语音</h3>
      <div v-if="phase === 'requesting'" class="voice-requesting" data-testid="voice-requesting">
        正在请求麦克风权限…
      </div>
      <div v-else-if="phase === 'recording'" class="voice-recording">
        <div class="voice-timer" data-testid="voice-timer">{{ elapsed }}s / {{ maxSeconds }}s</div>
        <div class="voice-actions">
          <button type="button" data-testid="voice-stop" @click="stopEarly">停止</button>
          <button type="button" data-testid="voice-cancel" @click="closeDialog">取消</button>
        </div>
      </div>
      <div v-else-if="phase === 'recorded' && recorded" class="voice-recorded">
        <audio :src="previewUrl" controls data-testid="voice-preview" />
        <div class="voice-duration" data-testid="voice-duration-label">时长 {{ recorded.duration }} 秒</div>
        <div class="voice-actions">
          <button type="button" data-testid="voice-record-again" @click="begin">重录</button>
          <button type="button" data-testid="voice-send" @click="sendRecording">发送</button>
          <button type="button" data-testid="voice-cancel" @click="closeDialog">取消</button>
        </div>
      </div>
      <div v-else-if="phase === 'error'" class="voice-error-box">
        <div class="login-error" data-testid="voice-error">{{ errorText }}</div>
        <div class="voice-actions">
          <button type="button" data-testid="voice-retry" @click="begin">重试</button>
          <button type="button" data-testid="voice-cancel" @click="closeDialog">取消</button>
        </div>
      </div>
      <div v-else class="voice-idle">
        <button type="button" data-testid="voice-cancel" @click="closeDialog">关闭</button>
      </div>
    </div>
  </div>
</template>
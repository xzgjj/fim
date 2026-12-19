<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from "vue";

import BaseIcon from "@/components/BaseIcon.vue";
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
const waveBars = [0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13];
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
    <div class="voice-hud">
      <div v-if="phase === 'requesting'" class="voice-hud-body" data-testid="voice-requesting">
        <div class="voice-hud-rings"><span /><span /><span /></div>
        <div class="voice-hud-title">{{ $t("正在请求麦克风权限…") }}</div>
        <div class="voice-hud-hint">{{ $t("请在浏览器地址栏允许使用麦克风") }}</div>
      </div>

      <div v-else-if="phase === 'recording'" class="voice-hud-body">
        <div class="voice-hud-recdot"><i />{{ $t("录音中") }}</div>
        <div class="voice-wave big" aria-hidden="true">
          <span v-for="bar in waveBars" :key="bar" :style="{ animationDelay: `${bar * 0.06}s` }" />
        </div>
        <div class="voice-timer" data-testid="voice-timer">{{ elapsed }}s / {{ maxSeconds }}s</div>
        <div class="voice-hud-hint">{{ $t("松开或点击“停止”结束，最长 {seconds} 秒", { seconds: maxSeconds }) }}</div>
        <div class="voice-hud-actions">
          <button type="button" class="voice-round-button" data-testid="voice-cancel" @click="closeDialog">
            <span class="voice-round-icon danger"><BaseIcon name="close" :size="16" /></span>
            <span>{{ $t("取消") }}</span>
          </button>
          <button type="button" class="voice-round-button" data-testid="voice-stop" @click="stopEarly">
            <span class="voice-round-icon primary"><BaseIcon name="stop" :size="16" /></span>
            <span>{{ $t("停止") }}</span>
          </button>
        </div>
      </div>

      <div v-else-if="phase === 'recorded' && recorded" class="voice-hud-body voice-recorded">
        <div class="voice-hud-title">{{ $t("语音已录好（{seconds} 秒）", { seconds: recorded.duration }) }}</div>
        <audio :src="previewUrl" controls class="voice-preview-audio" data-testid="voice-preview" />
        <div class="voice-duration" data-testid="voice-duration-label">{{ $t("时长 {seconds} 秒", { seconds: recorded.duration }) }}</div>
        <div class="voice-hud-actions">
          <button type="button" class="voice-round-button" data-testid="voice-record-again" @click="begin">
            <span class="voice-round-icon neutral"><BaseIcon name="refresh" :size="16" /></span>
            <span>{{ $t("重录") }}</span>
          </button>
          <button type="button" class="voice-round-button" data-testid="voice-send" @click="sendRecording">
            <span class="voice-round-icon primary"><BaseIcon name="send" :size="16" /></span>
            <span>{{ $t("发送") }}</span>
          </button>
          <button type="button" class="voice-round-button" data-testid="voice-cancel" @click="closeDialog">
            <span class="voice-round-icon danger"><BaseIcon name="close" :size="16" /></span>
            <span>{{ $t("取消") }}</span>
          </button>
        </div>
      </div>

      <div v-else-if="phase === 'error'" class="voice-hud-body">
        <div class="voice-hud-title">{{ $t("无法录音") }}</div>
        <div class="login-error" data-testid="voice-error">{{ errorText }}</div>
        <div class="voice-hud-actions">
          <button type="button" class="voice-round-button" data-testid="voice-retry" @click="begin">
            <span class="voice-round-icon primary"><BaseIcon name="refresh" :size="16" /></span>
            <span>{{ $t("重试") }}</span>
          </button>
          <button type="button" class="voice-round-button" data-testid="voice-cancel" @click="closeDialog">
            <span class="voice-round-icon danger"><BaseIcon name="close" :size="16" /></span>
            <span>{{ $t("取消") }}</span>
          </button>
        </div>
      </div>

      <div v-else class="voice-hud-body">
        <div class="voice-hud-title">{{ $t("语音消息") }}</div>
        <button type="button" class="voice-round-button" data-testid="voice-cancel" @click="closeDialog">
          <span class="voice-round-icon neutral"><BaseIcon name="close" :size="16" /></span>
          <span>{{ $t("关闭") }}</span>
        </button>
      </div>
    </div>
  </div>
</template>
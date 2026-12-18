<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from "vue";

import { callReasonText } from "@/call/CallManager";
import type { CallState } from "@/types";
import { formatDuration } from "@/utils/format";

const props = defineProps<{
  state: CallState;
  peerName: string;
  localStream: MediaStream | null;
  remoteStream: MediaStream | null;
  muted: boolean;
  cameraEnabled: boolean;
}>();

const emit = defineEmits<{
  (e: "hangup"): void;
  (e: "toggle-mute"): void;
  (e: "toggle-camera"): void;
  (e: "dismiss"): void;
}>();

const remoteVideo = ref<HTMLVideoElement | null>(null);
const remoteAudio = ref<HTMLAudioElement | null>(null);
const localVideo = ref<HTMLVideoElement | null>(null);
const elapsed = ref(0);
let timer: ReturnType<typeof setInterval> | undefined;

const active = computed(() => props.state.name !== "idle");
const media = computed(() => (props.state.name === "idle" ? "audio" : props.state.media));
const peerUserId = computed(() => (props.state.name === "idle" ? 0 : props.state.peerUserId));

const statusText = computed(() => {
  const st = props.state;
  if (st.name === "calling") return "正在呼叫…";
  if (st.name === "ringing") return "等待接听…";
  if (st.name === "connected") return "通话中";
  if (st.name === "ended") return callReasonText(st.reason) || "通话已结束";
  return "";
});

function stopTimer(): void {
  if (timer !== undefined) clearInterval(timer);
  timer = undefined;
}

function bindStreams(): void {
  if (remoteVideo.value) remoteVideo.value.srcObject = props.remoteStream ?? null;
  if (remoteAudio.value) remoteAudio.value.srcObject = props.remoteStream ?? null;
  if (localVideo.value) localVideo.value.srcObject = props.localStream ?? null;
}

watch(
  () => [props.remoteStream, props.localStream, props.state.name],
  () => {
    bindStreams();
  },
  { flush: "post" }
);

watch(
  () => props.state.name,
  (name) => {
    stopTimer();
    if (name === "connected") {
      elapsed.value = 0;
      timer = setInterval(() => {
        elapsed.value += 1;
      }, 1000);
    }
  },
  { immediate: true }
);

onBeforeUnmount(() => {
  stopTimer();
  if (remoteVideo.value) remoteVideo.value.srcObject = null;
  if (remoteAudio.value) remoteAudio.value.srcObject = null;
  if (localVideo.value) localVideo.value.srcObject = null;
});
</script>

<template>
  <div v-if="active" class="call-mask" data-testid="call-overlay" :data-call-state="state.name">
    <div class="call-panel" :data-media="media" :data-peer-id="peerUserId">
      <div class="call-peer">{{ peerName }}</div>
      <div class="call-status" data-testid="call-status">
        {{ statusText }}
        <span v-if="state.name === 'connected'" data-testid="call-elapsed"> {{ formatDuration(elapsed) }}</span>
      </div>

      <div v-if="state.name !== 'ended'" class="call-stage">
        <video
          v-if="media === 'video'"
          ref="remoteVideo"
          class="remote-video"
          data-testid="remote-video"
          autoplay
          playsinline
        />
        <audio v-else ref="remoteAudio" data-testid="remote-audio" autoplay />
        <video
          v-if="media === 'video'"
          ref="localVideo"
          class="local-video"
          data-testid="local-video"
          autoplay
          muted
          playsinline
        />
      </div>

      <div v-if="state.name === 'ended'" class="call-ended-actions">
        <button type="button" data-testid="call-dismiss" @click="emit('dismiss')">关闭</button>
      </div>
      <div v-else class="call-actions">
        <button
          type="button"
          :class="{ active: muted }"
          data-testid="call-toggle-mute"
          @click="emit('toggle-mute')"
        >
          {{ muted ? "取消静音" : "静音" }}
        </button>
        <button
          v-if="media === 'video'"
          type="button"
          :class="{ active: !cameraEnabled }"
          data-testid="call-toggle-camera"
          @click="emit('toggle-camera')"
        >
          {{ cameraEnabled ? "关闭摄像头" : "开启摄像头" }}
        </button>
        <button type="button" class="call-hangup" data-testid="call-hangup" @click="emit('hangup')">挂断</button>
      </div>
    </div>
  </div>
</template>
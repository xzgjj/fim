<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from "vue";

import { callReasonText } from "@/call/CallManager";
import BaseIcon from "@/components/BaseIcon.vue";
import UserAvatar from "@/components/UserAvatar.vue";
import { t } from "@/i18n/locales";
import type { CallState } from "@/types";
import type { ChatUserBrief } from "@/types/social";
import { formatDuration } from "@/utils/format";

const props = defineProps<{
  state: CallState;
  peerName: string;
  peerUser?: ChatUserBrief | null;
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
/** Video frames are rendered only after the call is answered. */
const connected = computed(() => props.state.name === "connected");
const ended = computed(() => props.state.name === "ended");

const statusText = computed(() => {
  const st = props.state;
  if (st.name === "calling") return t("正在等待对方接受邀请…");
  if (st.name === "ringing") return t("等待接听…");
  if (st.name === "connected") return t("通话中");
  if (st.name === "ended") return callReasonText(st.reason) || t("通话已结束");
  return "";
});

const mediaLabel = computed(() => (media.value === "video" ? t("视频通话") : t("语音通话")));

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
  () => [props.remoteStream, props.localStream, props.state.name, props.cameraEnabled],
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
      <div class="call-topbar">
        <span class="call-media-label">
          <BaseIcon :name="media === 'video' ? 'video-call' : 'phone'" :size="14" />
          {{ mediaLabel }}
        </span>
        <span v-if="connected" class="call-elapsed" data-testid="call-elapsed">{{ formatDuration(elapsed) }}</span>
      </div>

      <div class="call-status" data-testid="call-status">{{ statusText }}</div>

      <div v-if="!connected && !ended" class="call-waiting" data-testid="call-waiting">
        <div class="call-avatar-ring">
          <UserAvatar
            :user-id="peerUser?.userId ?? peerUserId"
            :avatar-file-id="peerUser?.avatarFileId"
            :name="peerName"
            :size="96"
          />
        </div>
        <div class="call-peer">{{ peerName }}</div>
        <div class="call-hint">
          {{ media === "video" ? $t("对方接听后才会显示画面，接通前不显示任何本地或对方画面") : $t("对方接听后开始计时") }}
        </div>
      </div>

      <div v-else-if="connected" class="call-stage" :class="{ 'audio-stage': media === 'audio' }">
        <template v-if="media === 'video'">
          <video
            ref="remoteVideo"
            class="remote-video"
            data-testid="remote-video"
            autoplay
            playsinline
          />
          <video
            v-if="cameraEnabled"
            ref="localVideo"
            class="local-video"
            data-testid="local-video"
            autoplay
            muted
            playsinline
          />
        </template>
        <template v-else>
          <div class="call-audio-card">
            <div class="call-avatar-ring small">
              <UserAvatar
                :user-id="peerUser?.userId ?? peerUserId"
                :avatar-file-id="peerUser?.avatarFileId"
                :name="peerName"
                :size="72"
              />
            </div>
            <div class="call-peer">{{ peerName }}</div>
          </div>
        </template>
        <audio ref="remoteAudio" data-testid="call-remote-audio" autoplay />
      </div>

      <div v-if="ended" class="call-ended-actions">
        <button type="button" class="call-round-button neutral" data-testid="call-dismiss" @click="emit('dismiss')">
          <BaseIcon name="close" :size="18" />
          <span>{{ $t("关闭") }}</span>
        </button>
      </div>
      <div v-else class="call-actions">
        <button
          v-if="connected"
          type="button"
          class="call-round-button"
          :class="{ active: muted }"
          data-testid="call-toggle-mute"
          @click="emit('toggle-mute')"
        >
          <BaseIcon name="mic" :size="18" />
          <span>{{ muted ? $t("取消静音") : $t("静音") }}</span>
        </button>
        <button
          v-if="connected && media === 'video'"
          type="button"
          class="call-round-button"
          :class="{ active: !cameraEnabled }"
          data-testid="call-toggle-camera"
          @click="emit('toggle-camera')"
        >
          <BaseIcon name="camera" :size="18" />
          <span>{{ cameraEnabled ? $t("关闭摄像头") : $t("开启摄像头") }}</span>
        </button>
        <button type="button" class="call-round-button danger" data-testid="call-hangup" @click="emit('hangup')">
          <BaseIcon name="phone" :size="18" />
          <span>{{ state.name === "calling" ? $t("取消") : $t("挂断") }}</span>
        </button>
      </div>
    </div>
  </div>
</template>
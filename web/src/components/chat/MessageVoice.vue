<script setup lang="ts">
import { ref } from "vue";

import { useMediaUrl } from "@/media/useMediaUrl";
import { formatDuration } from "@/utils/format";

const props = defineProps<{
  fileId: number;
  duration: number;
}>();

const { url, failed, handleMediaError } = useMediaUrl(() => props.fileId);
const audio = ref<HTMLAudioElement | null>(null);
const playing = ref(false);
const played = ref(false);

async function toggle(): Promise<void> {
  const el = audio.value;
  if (!el || !url.value || failed.value) return;
  if (playing.value) {
    el.pause();
    return;
  }
  try {
    await el.play();
    played.value = true;
  } catch {
    playing.value = false;
    await handleMediaError();
  }
}

function onPlay(): void {
  playing.value = true;
  played.value = true;
}

function onPause(): void {
  playing.value = false;
}

function onEnded(): void {
  playing.value = false;
  const el = audio.value;
  if (el) el.currentTime = 0;
}
</script>

<template>
  <div :class="['media-voice', { playing }]" data-testid="message-voice">
    <button type="button" class="voice-play" :disabled="failed || !url" data-testid="voice-play" @click="toggle">
      {{ playing ? "暂停" : "播放" }}
    </button>
    <span class="voice-duration" data-testid="voice-duration">{{ formatDuration(duration) }}</span>
    <span v-if="!played" class="voice-unread-dot" data-testid="voice-unread" aria-label="未播放" />
    <audio
      v-if="url && !failed"
      ref="audio"
      :src="url"
      preload="metadata"
      data-testid="voice-audio"
      @play="onPlay"
      @pause="onPause"
      @ended="onEnded"
      @error="handleMediaError"
    />
    <span v-if="failed" class="media-failed" data-testid="voice-failed">语音加载失败</span>
  </div>
</template>
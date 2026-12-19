<script setup lang="ts">
import { computed, ref } from "vue";

import BaseIcon from "@/components/BaseIcon.vue";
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

/** WeChat scales the voice bubble with the clip length but stays readable. */
const bubbleWidth = computed(() => `${Math.min(220, Math.max(104, 96 + props.duration * 5))}px`);
const bars = [0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11];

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
  <div :class="['media-voice', { playing }]" :style="{ width: bubbleWidth }" data-testid="message-voice">
    <button
      type="button"
      class="voice-bubble"
      :disabled="failed || !url"
      :aria-label="playing ? $t('暂停语音') : $t('播放语音')"
      data-testid="voice-play"
      @click="toggle"
    >
      <BaseIcon :name="playing ? 'pause' : 'volume'" :size="16" class="voice-icon" />
      <span class="voice-wave" aria-hidden="true">
        <i v-for="bar in bars" :key="bar" :style="{ animationDelay: `${bar * 0.07}s`, height: `${6 + ((bar * 5) % 12)}px` }" />
      </span>
      <span class="voice-duration" data-testid="voice-duration">{{ formatDuration(duration) }}</span>
    </button>
    <span v-if="!played" class="voice-unread-dot" data-testid="voice-unread" :aria-label="$t('未播放')" />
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
    <span v-if="failed" class="media-failed" data-testid="voice-failed">{{ $t("语音加载失败") }}</span>
  </div>
</template>
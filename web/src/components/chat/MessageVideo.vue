<script setup lang="ts">
import { ref } from "vue";

import { useMediaUrl } from "@/media/useMediaUrl";
import { formatDuration } from "@/utils/format";

const props = defineProps<{
  fileId: number;
  posterFileId?: number;
  duration?: number;
  width?: number;
  height?: number;
}>();

const {
  url: videoUrl,
  failed: videoFailed,
  handleMediaError: handleVideoError
} = useMediaUrl(() => props.fileId);
const {
  url: posterUrl,
  failed: posterFailed,
  handleMediaError: handlePosterError
} = useMediaUrl(() => props.posterFileId);
const started = ref(false);

function start(): void {
  if (videoFailed.value || !videoUrl.value) return;
  started.value = true;
}
</script>

<template>
  <div class="media-video" data-testid="message-video">
    <div v-if="videoFailed" class="media-failed" data-testid="video-failed">{{ $t("视频加载失败") }}</div>
    <video
      v-else-if="started && videoUrl"
      class="video-player"
      data-testid="video-player"
      :src="videoUrl"
      controls
      autoplay
      playsinline
      @error="handleVideoError"
    />
    <button v-else type="button" class="video-cover" data-testid="video-cover" @click="start">
      <img
        v-if="posterUrl && !posterFailed"
        :src="posterUrl"
        :alt="$t('视频封面')"
        data-testid="video-poster"
        @error="handlePosterError"
      />
      <span class="video-play-badge">▶</span>
      <span v-if="duration" class="video-duration" data-testid="video-duration">{{ formatDuration(duration) }}</span>
    </button>
  </div>
</template>
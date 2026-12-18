<script setup lang="ts">
import { computed, ref } from "vue";

import { useMediaUrl } from "@/media/useMediaUrl";

const props = defineProps<{
  fileId: number;
  width?: number;
  height?: number;
}>();

const { url, failed, handleMediaError } = useMediaUrl(() => props.fileId);
const lightboxOpen = ref(false);
const style = computed(() => {
  if (props.width && props.height) return { aspectRatio: `${props.width} / ${props.height}` };
  return {};
});

function openLightbox(): void {
  if (url.value) lightboxOpen.value = true;
}
</script>

<template>
  <div class="media-image" data-testid="message-image">
    <div v-if="failed" class="media-failed" data-testid="image-failed">图片加载失败</div>
    <button v-else-if="url" type="button" class="image-thumb" :style="style" @click="openLightbox">
      <img :src="url" alt="图片消息" data-testid="image-thumb" @error="handleMediaError" />
    </button>
    <div v-else class="media-loading" data-testid="image-loading">图片加载中…</div>
    <div
      v-if="lightboxOpen"
      class="image-lightbox"
      data-testid="image-lightbox"
      role="dialog"
      aria-modal="true"
      @click.self="lightboxOpen = false"
    >
      <img :src="url" alt="图片预览" data-testid="image-lightbox-img" @error="handleMediaError" />
      <button type="button" class="lightbox-close" data-testid="image-lightbox-close" @click="lightboxOpen = false">
        关闭
      </button>
    </div>
  </div>
</template>
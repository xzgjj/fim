<script setup lang="ts">
import { computed, ref } from "vue";

import { DownloadError, downloadFile } from "@/media/download";
import { t } from "@/i18n/locales";
import { useMediaUrl } from "@/media/useMediaUrl";

const props = defineProps<{
  fileId: number;
  name?: string;
  width?: number;
  height?: number;
}>();

const { url, failed, handleMediaError } = useMediaUrl(() => props.fileId);
const lightboxOpen = ref(false);
const downloading = ref(false);
const downloadError = ref("");
const style = computed(() => {
  if (props.width && props.height) return { aspectRatio: `${props.width} / ${props.height}` };
  return {};
});

function openLightbox(): void {
  if (url.value) lightboxOpen.value = true;
}

async function download(): Promise<void> {
  if (downloading.value) return;
  downloadError.value = "";
  downloading.value = true;
  try {
    await downloadFile(props.fileId, { filename: props.name || `image-${props.fileId}` });
  } catch (err) {
    downloadError.value = err instanceof DownloadError ? err.message : t("图片下载失败，请重试");
  } finally {
    downloading.value = false;
  }
}
</script>

<template>
  <div class="media-image" data-testid="message-image">
    <div v-if="failed" class="media-failed" data-testid="image-failed">{{ $t("图片加载失败") }}</div>
    <button v-else-if="url" type="button" class="image-thumb" :style="style" @click="openLightbox">
      <img :src="url" :alt="$t('图片消息')" data-testid="image-thumb" @error="handleMediaError" />
    </button>
    <div v-else class="media-loading" data-testid="image-loading">{{ $t("图片加载中…") }}</div>
    <div
      v-if="lightboxOpen"
      class="image-lightbox"
      data-testid="image-lightbox"
      role="dialog"
      aria-modal="true"
      @click.self="lightboxOpen = false"
    >
      <img :src="url" :alt="$t('图片预览')" data-testid="image-lightbox-img" @error="handleMediaError" />
      <div class="lightbox-actions">
        <button
          type="button"
          class="lightbox-action"
          data-testid="image-download"
          :disabled="downloading"
          @click="download"
        >
          {{ downloading ? $t("下载中…") : $t("下载原图") }}
        </button>
        <button
          type="button"
          class="lightbox-action"
          data-testid="image-lightbox-close"
          @click="lightboxOpen = false"
        >
          {{ $t("关闭") }}
        </button>
      </div>
      <div v-if="downloadError" class="lightbox-error" data-testid="image-download-error">{{ downloadError }}</div>
    </div>
  </div>
</template>

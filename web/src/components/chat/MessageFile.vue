<script setup lang="ts">
import { ref } from "vue";

import { mediaUrlResolver } from "@/media/mediaUrl";
import { MediaUrlError } from "@/media/mediaUrl";
import { formatBytes } from "@/utils/format";

const props = defineProps<{
  fileId: number;
  name?: string;
  size?: number;
}>();

const downloading = ref(false);
const error = ref("");

function triggerDownload(url: string): void {
  const link = document.createElement("a");
  link.href = url;
  link.rel = "noopener";
  if (props.name) link.download = props.name;
  document.body.appendChild(link);
  clickLink(link);
  document.body.removeChild(link);
}

function clickLink(link: HTMLAnchorElement): void {
  try {
    link.click();
  } catch {
    // Navigation errors surface through the browser; nothing else to do here.
  }
}

async function download(): Promise<void> {
  if (downloading.value) return;
  error.value = "";
  downloading.value = true;
  try {
    // resolve() refreshes expired URLs before the download starts.
    const url = await mediaUrlResolver.resolve(props.fileId);
    triggerDownload(url);
  } catch (err) {
    error.value = err instanceof MediaUrlError ? err.message : "文件下载失败，请重试";
  } finally {
    downloading.value = false;
  }
}
</script>

<template>
  <div class="media-file" data-testid="message-file">
    <span class="file-icon" aria-hidden="true">📄</span>
    <div class="file-info">
      <span class="file-name" data-testid="file-name">{{ name || "文件" }}</span>
      <span v-if="size !== undefined" class="file-size" data-testid="file-size">{{ formatBytes(size) }}</span>
    </div>
    <button type="button" class="file-download" :disabled="downloading" data-testid="file-download" @click="download">
      {{ downloading ? "准备中…" : "下载" }}
    </button>
    <div v-if="error" class="media-failed" data-testid="file-error">{{ error }}</div>
  </div>
</template>
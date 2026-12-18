<script setup lang="ts">
import { computed, ref } from "vue";

import BaseIcon from "@/components/BaseIcon.vue";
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

const extension = computed(() => {
  const name = props.name ?? "";
  const index = name.lastIndexOf(".");
  return index >= 0 ? name.slice(index + 1).toLowerCase() : "";
});

const typeLabel = computed(() => {
  const map: Record<string, string> = {
    pdf: "PDF",
    doc: "DOC",
    docx: "DOC",
    xls: "XLS",
    xlsx: "XLS",
    ppt: "PPT",
    pptx: "PPT",
    zip: "ZIP",
    rar: "RAR",
    "7z": "7Z",
    txt: "TXT",
    md: "MD",
    mp4: "MP4",
    mov: "MOV",
    mp3: "MP3",
    wav: "WAV"
  };
  return map[extension.value] ?? (extension.value ? extension.value.slice(0, 4).toUpperCase() : "FILE");
});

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
    error.value = err instanceof MediaUrlError ? err.message : "文件加载失败，请重试";
  } finally {
    downloading.value = false;
  }
}
</script>

<template>
  <div
    class="media-file"
    :class="{ downloading }"
    data-testid="message-file"
    role="button"
    tabindex="0"
    :aria-label="`下载 ${name || '文件'}`"
    @click="download"
    @keydown.enter.prevent="download"
    @keydown.space.prevent="download"
  >
    <span class="file-type-icon" :data-ext="typeLabel" aria-hidden="true">{{ typeLabel }}</span>
    <div class="file-info">
      <span class="file-name" data-testid="file-name" :title="name || '文件'">{{ name || "文件" }}</span>
      <span class="file-size" data-testid="file-size">{{ size !== undefined ? formatBytes(size) : "未知大小" }}</span>
    </div>
    <button type="button" class="file-download" :disabled="downloading" data-testid="file-download" @click.stop="download">
      <BaseIcon :name="downloading ? 'loader' : 'download'" :size="18" :class="{ 'icon-spin': downloading }" />
      <span>{{ downloading ? "准备中" : "下载" }}</span>
    </button>
    <div v-if="error" class="media-failed" data-testid="file-error">{{ error }}</div>
  </div>
</template>
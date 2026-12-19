<script setup lang="ts">
import dayjs from "dayjs";
import { computed, onMounted, ref } from "vue";
import { useRoute, useRouter } from "vue-router";

import { listChatFiles } from "@/api/archive";
import AppNav from "@/components/AppNav.vue";
import BaseIcon from "@/components/BaseIcon.vue";
import MessageFile from "@/components/chat/MessageFile.vue";
import MessageImage from "@/components/chat/MessageImage.vue";
import MessageVideo from "@/components/chat/MessageVideo.vue";
import MessageVoice from "@/components/chat/MessageVoice.vue";
import { runtime } from "@/config/runtime";
import { useConversationStore } from "@/stores/conversation";
import {
  MSG_TYPE_FILE,
  MSG_TYPE_IMAGE,
  MSG_TYPE_VIDEO,
  MSG_TYPE_VOICE,
  type ChatFileDTO
} from "@/types";
import { t } from "@/i18n/locales";
import { errorMessage } from "@/utils/error";

type FileTab = "all" | "image" | "video" | "file" | "voice";

interface FileGroup {
  label: string;
  items: ChatFileDTO[];
}

const route = useRoute();
const router = useRouter();
const conversation = useConversationStore();

const items = ref<ChatFileDTO[]>([]);
const loading = ref(false);
const loadingMore = ref(false);
const hasMore = ref(false);
const keyword = ref("");
const tab = ref<FileTab>("all");
const conversationFilter = ref<number>(Number(route.query.conversationId) || 0);
const pageError = ref("");
const expandedId = ref(0);

const tabs: Array<{ key: FileTab; label: string; icon: string; type?: number }> = [
  { key: "all", label: "全部", icon: "folder" },
  { key: "image", label: "图片", icon: "image", type: MSG_TYPE_IMAGE },
  { key: "video", label: "视频", icon: "video", type: MSG_TYPE_VIDEO },
  { key: "file", label: "文件", icon: "file", type: MSG_TYPE_FILE },
  { key: "voice", label: "语音", icon: "mic", type: MSG_TYPE_VOICE }
];

const filtered = computed(() => {
  const active = tabs.find((item) => item.key === tab.value);
  if (!active?.type) return items.value;
  return items.value.filter((item) => item.msgType === active.type);
});

const grouped = computed<FileGroup[]>(() => {
  const groups: FileGroup[] = [];
  for (const item of filtered.value) {
    const label = t("YYYY年MM月", {}).replace("YYYY", String(dayjs(item.createdAt).year())).replace("MM", String(dayjs(item.createdAt).month() + 1).padStart(2, "0"));
    const last = groups[groups.length - 1];
    if (last && last.label === label) last.items.push(item);
    else groups.push({ label, items: [item] });
  }
  return groups;
});

const conversationOptions = computed(() =>
  conversation.list.map((item) => ({ id: item.id, title: conversation.titleOf(item) }))
);

async function load(reset = true): Promise<void> {
  if (reset) {
    loading.value = true;
    pageError.value = "";
  } else {
    loadingMore.value = true;
  }
  try {
    const cursor = reset ? 0 : items.value[items.value.length - 1]?.messageId ?? 0;
    const page = await listChatFiles({
      conversationId: conversationFilter.value || undefined,
      keyword: keyword.value.trim() || undefined,
      beforeId: cursor || undefined,
      limit: Math.min(runtime.page.maxSize, 30)
    });
    items.value = reset ? page.items : [...items.value, ...page.items];
    hasMore.value = page.hasMore;
  } catch (err) {
    pageError.value = errorMessage(-1, err instanceof Error ? err.message : "");
  } finally {
    loading.value = false;
    loadingMore.value = false;
  }
}

function onSearch(): void {
  expandedId.value = 0;
  void load(true);
}

function onConversationChange(): void {
  void router.replace({
    name: "files",
    query: conversationFilter.value ? { conversationId: String(conversationFilter.value) } : {}
  });
  expandedId.value = 0;
  void load(true);
}

function openConversation(conversationId: number): void {
  void router.push({ name: "chat", query: { conversationId: String(conversationId) } });
}

function numberField(item: ChatFileDTO, key: string): number {
  const value = item.content?.[key];
  return typeof value === "number" ? value : 0;
}

function stringField(item: ChatFileDTO, key: string): string {
  const value = item.content?.[key];
  return typeof value === "string" ? value : "";
}

function conversationOf(item: ChatFileDTO) {
  return conversation.list.find((entry) => entry.id === item.conversationId);
}

function titleOf(item: ChatFileDTO): string {
  const conv = conversationOf(item);
  return conv ? conversation.titleOf(conv) : t("会话 {id}", { id: item.conversationId });
}

function senderLabel(item: ChatFileDTO): string {
  const conv = conversationOf(item);
  const peer = conv?.peer;
  if (peer && peer.userId === item.senderId) return peer.nickname || peer.account || "";
  return "";
}

function subtitleOf(item: ChatFileDTO): string {
  const sender = senderLabel(item);
  const title = titleOf(item);
  return sender ? `${sender} | ${title}` : title;
}

function nameOf(item: ChatFileDTO): string {
  const name = stringField(item, "name");
  if (name) return name;
  if (item.msgType === MSG_TYPE_IMAGE) return t("图片消息");
  if (item.msgType === MSG_TYPE_VIDEO) return t("视频消息");
  if (item.msgType === MSG_TYPE_VOICE) return t("语音消息");
  return t("文件");
}

function extensionOf(item: ChatFileDTO): string {
  const name = stringField(item, "name");
  const dot = name.lastIndexOf(".");
  return dot > 0 ? name.slice(dot + 1).toLowerCase() : "";
}

function kindOf(item: ChatFileDTO): string {
  if (item.msgType === MSG_TYPE_IMAGE) return "image";
  if (item.msgType === MSG_TYPE_VIDEO) return "video";
  if (item.msgType === MSG_TYPE_VOICE) return "voice";
  const ext = extensionOf(item);
  if (ext === "pdf") return "pdf";
  if (["doc", "docx", "txt", "md", "rtf"].includes(ext)) return "doc";
  if (["xls", "xlsx", "csv"].includes(ext)) return "sheet";
  if (["zip", "rar", "7z", "tar", "gz"].includes(ext)) return "zip";
  return "other";
}

function badgeLabel(item: ChatFileDTO): string {
  const kind = kindOf(item);
  if (kind === "image") return "IMG";
  if (kind === "video") return "VID";
  if (kind === "voice") return t("语音");
  if (kind === "pdf") return "PDF";
  if (kind === "doc") return "DOC";
  if (kind === "sheet") return "XLS";
  if (kind === "zip") return "ZIP";
  const ext = extensionOf(item);
  return ext ? ext.slice(0, 4).toUpperCase() : t("文件");
}

function formatSize(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return "";
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / 1024 / 1024).toFixed(1)} MB`;
}

function dateOf(item: ChatFileDTO): string {
  return item.createdAt ? dayjs(item.createdAt).format("YYYY-MM-DD") : "";
}

function isMedia(item: ChatFileDTO): boolean {
  return (
    item.msgType === MSG_TYPE_IMAGE ||
    item.msgType === MSG_TYPE_VIDEO ||
    item.msgType === MSG_TYPE_FILE ||
    item.msgType === MSG_TYPE_VOICE
  );
}

function togglePreview(item: ChatFileDTO): void {
  expandedId.value = expandedId.value === item.messageId ? 0 : item.messageId;
}

onMounted(async () => {
  if (conversation.list.length === 0) {
    try {
      await conversation.fetchList(true);
    } catch {
      // 会话列表失败不影响文件列表本身
    }
  }
  await load(true);
});
</script>

<template>
  <div class="shell-layout shell-2col">
    <AppNav />
    <main class="arch-page" data-testid="files-view">
      <header class="arch-header">
        <strong class="arch-title">{{ $t("聊天文件") }}</strong>
        <label class="arch-search">
          <BaseIcon name="search" :size="14" />
          <input v-model="keyword" type="search" :placeholder="$t('搜索文件名')" data-testid="files-search" @keyup.enter="onSearch" />
        </label>
        <button type="button" class="ghost-button compact" data-testid="files-search-submit" @click="onSearch">{{ $t("搜索") }}</button>
      </header>

      <div class="arch-body">
        <nav class="arch-side" data-testid="files-tabs">
          <button
            v-for="item in tabs"
            :key="item.key"
            type="button"
            :class="{ active: tab === item.key }"
            :data-testid="`files-tab-${item.key}`"
            @click="tab = item.key"
          >
            <BaseIcon :name="item.icon" :size="15" />
            {{ $t(item.label) }}
          </button>
          <div class="arch-side-label">{{ $t("筛选") }}</div>
          <select v-model.number="conversationFilter" class="arch-side-select" data-testid="files-conversation" @change="onConversationChange">
            <option :value="0">{{ $t("全部会话") }}</option>
            <option v-for="opt in conversationOptions" :key="opt.id" :value="opt.id">{{ opt.title }}</option>
          </select>
        </nav>

        <section class="arch-list" data-testid="files-list">
          <div v-if="pageError" class="login-error" data-testid="files-error">{{ pageError }}</div>
          <div v-if="loading" class="arch-empty">{{ $t("加载中…") }}</div>
          <div v-else-if="!pageError && filtered.length === 0" class="arch-empty" data-testid="files-empty">
            <BaseIcon name="folder" :size="34" />
            <span>{{ $t("暂无聊天文件") }}</span>
          </div>

          <template v-for="group in grouped" :key="group.label">
            <h4 class="arch-month">{{ group.label }}</h4>
            <template v-for="item in group.items" :key="item.messageId">
              <button
                type="button"
                class="arch-row"
                :data-testid="`file-item-${item.messageId}`"
                :title="nameOf(item)"
                @click="togglePreview(item)"
              >
                <span class="arch-badge" :data-kind="kindOf(item)">{{ badgeLabel(item) }}</span>
                <span class="arch-row-main">
                  <span class="arch-row-title">{{ nameOf(item) }}</span>
                  <span class="arch-row-sub">{{ subtitleOf(item) }}</span>
                </span>
                <span class="arch-row-side">
                  <span>{{ dateOf(item) }}</span>
                  <span>{{ formatSize(numberField(item, "size")) }}</span>
                </span>
              </button>
              <div v-if="expandedId === item.messageId && isMedia(item)" class="arch-preview" :data-testid="`file-preview-${item.messageId}`">
                <MessageImage
                  v-if="item.msgType === MSG_TYPE_IMAGE"
                  :file-id="numberField(item, 'fileId')"
                  :width="numberField(item, 'width') || undefined"
                  :height="numberField(item, 'height') || undefined"
                />
                <MessageVideo
                  v-else-if="item.msgType === MSG_TYPE_VIDEO"
                  :file-id="numberField(item, 'fileId')"
                  :poster-file-id="numberField(item, 'posterFileId') || undefined"
                  :duration="numberField(item, 'duration') || undefined"
                  :width="numberField(item, 'width') || undefined"
                  :height="numberField(item, 'height') || undefined"
                />
                <MessageFile
                  v-else-if="item.msgType === MSG_TYPE_FILE"
                  :file-id="numberField(item, 'fileId')"
                  :name="stringField(item, 'name')"
                  :size="numberField(item, 'size') || undefined"
                />
                <MessageVoice v-else :file-id="numberField(item, 'fileId')" :duration="numberField(item, 'duration') || 0" />
                <button type="button" class="ghost-button compact" data-testid="file-jump-conversation" @click="openConversation(item.conversationId)">
                  {{ $t("查看会话") }}
                </button>
              </div>
            </template>
          </template>

          <div v-if="hasMore" class="arch-more">
            <button type="button" class="ghost-button" :disabled="loadingMore" data-testid="files-load-more" @click="load(false)">
              {{ loadingMore ? $t("加载中…") : $t("加载更多") }}
            </button>
          </div>
        </section>
      </div>
    </main>
  </div>
</template>
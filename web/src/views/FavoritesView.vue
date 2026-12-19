<script setup lang="ts">
import { t } from "@/i18n/locales";
import { ElMessage, ElMessageBox } from "element-plus";
import { onMounted, ref } from "vue";
import { useRouter } from "vue-router";

import { listFavorites, removeFavorite } from "@/api/archive";
import AppNav from "@/components/AppNav.vue";
import BaseIcon from "@/components/BaseIcon.vue";
import MessageFile from "@/components/chat/MessageFile.vue";
import MessageImage from "@/components/chat/MessageImage.vue";
import MessageVideo from "@/components/chat/MessageVideo.vue";
import MessageVoice from "@/components/chat/MessageVoice.vue";
import UserAvatar from "@/components/UserAvatar.vue";
import { runtime } from "@/config/runtime";
import { useAuthStore } from "@/stores/auth";
import { useContactStore } from "@/stores/contact";
import { useConversationStore } from "@/stores/conversation";
import { useGroupStore } from "@/stores/group";
import {
  MSG_TYPE_FILE,
  MSG_TYPE_IMAGE,
  MSG_TYPE_VIDEO,
  MSG_TYPE_VOICE,
  type FavoriteDTO
} from "@/types";
import { errorMessage } from "@/utils/error";
import { messagePreview } from "@/utils/format";
import { formatMessageTime } from "@/utils/time";

const router = useRouter();
const auth = useAuthStore();
const conversation = useConversationStore();
const contact = useContactStore();
const groupStore = useGroupStore();

const items = ref<FavoriteDTO[]>([]);
const loading = ref(false);
const loadingMore = ref(false);
const hasMore = ref(false);
const pageError = ref("");

function reportError(err: unknown): void {
  pageError.value = errorMessage(-1, err instanceof Error ? err.message : "");
}

async function load(reset = true): Promise<void> {
  if (reset) {
    loading.value = true;
    pageError.value = "";
  } else {
    loadingMore.value = true;
  }
  try {
    const cursor = reset ? 0 : items.value[items.value.length - 1]?.favoriteId ?? 0;
    const page = await listFavorites(cursor, Math.min(runtime.page.maxSize, 30));
    items.value = reset ? page.items : [...items.value, ...page.items];
    hasMore.value = page.hasMore;
  } catch (err) {
    reportError(err);
  } finally {
    loading.value = false;
    loadingMore.value = false;
  }
}

async function remove(item: FavoriteDTO): Promise<void> {
  try {
    await ElMessageBox.confirm(t("确定取消收藏？"), t("取消收藏"), { type: "warning" });
  } catch {
    return;
  }
  try {
    await removeFavorite(item.favoriteId);
    items.value = items.value.filter((entry) => entry.favoriteId !== item.favoriteId);
    pageError.value = "";
    ElMessage.success(t("已取消收藏"));
  } catch (err) {
    reportError(err);
  }
}

function openConversation(conversationId: number): void {
  void router.push({ name: "chat", query: { conversationId: String(conversationId) } });
}

function numberField(item: FavoriteDTO, key: string): number {
  const value = item.content?.[key];
  return typeof value === "number" ? value : 0;
}

function stringField(item: FavoriteDTO, key: string): string {
  const value = item.content?.[key];
  return typeof value === "string" ? value : "";
}

function senderName(item: FavoriteDTO): string {
  if (item.senderId === auth.userId) return t("我");
  const conv = conversation.list.find((entry) => entry.id === item.conversationId);
  if (conv?.peer && conv.peer.userId === item.senderId) {
    return conv.peer.nickname || conv.peer.account || t("用户 {id}", { id: item.senderId });
  }
  const friend = contact.friends.find((entry) => entry.userId === item.senderId);
  if (friend) return friend.alias || friend.nickname || friend.account;
  const member = groupStore.members.find((entry) => entry.userId === item.senderId);
  if (member) return member.nicknameInGroup || member.nickname || member.account;
  return t("用户 {id}", { id: item.senderId });
}

function conversationName(item: FavoriteDTO): string {
  const conv = conversation.list.find((entry) => entry.id === item.conversationId);
  return conv ? conversation.titleOf(conv) : t("会话 {id}", { id: item.conversationId });
}

function kindOf(item: FavoriteDTO): string {
  if (item.msgType === MSG_TYPE_IMAGE) return "image";
  if (item.msgType === MSG_TYPE_VIDEO) return "video";
  if (item.msgType === MSG_TYPE_VOICE) return "voice";
  if (item.msgType === MSG_TYPE_FILE) return "file";
  return "text";
}

onMounted(async () => {
  if (conversation.list.length === 0) {
    try {
      await conversation.fetchList(true);
    } catch {
      // 会话列表失败不阻塞收藏列表
    }
  }
  if (contact.friends.length === 0) {
    try {
      await contact.fetchFriends();
    } catch {
      // 好友列表只用于补全发送者昵称，失败时回退为「用户 ID」
    }
  }
  await load(true);
});
</script>

<template>
  <div class="shell-layout shell-2col">
    <AppNav />
    <main class="arch-page" data-testid="favorites-view">
      <header class="arch-header">
        <strong class="arch-title">{{ $t("收藏") }}</strong>
        <button type="button" class="ghost-button compact arch-header-action" data-testid="favorites-refresh" @click="load(true)">
          <BaseIcon name="refresh" :size="14" />{{ $t("刷新") }}
        </button>
      </header>

      <div class="arch-body">
        <section class="arch-list favorite-list" data-testid="favorites-list">
          <div v-if="pageError" class="login-error" data-testid="favorites-error">{{ pageError }}</div>
          <div v-if="loading" class="arch-empty">{{ $t("加载中…") }}</div>
          <div v-else-if="items.length === 0" class="arch-empty" data-testid="favorites-empty">
            <BaseIcon name="star" :size="34" />
            <span>{{ $t("暂无收藏，在消息上点「收藏」即可") }}</span>
          </div>

          <article v-for="item in items" :key="item.favoriteId" class="favorite-card" :data-testid="`favorite-item-${item.favoriteId}`">
            <header class="favorite-head">
              <UserAvatar :user-id="item.senderId" :name="senderName(item)" :size="36" />
              <div class="favorite-meta">
                <strong>{{ senderName(item) }}</strong>
                <span>{{ conversationName(item) }} · {{ formatMessageTime(item.createdAt) }}</span>
              </div>
              <div class="favorite-actions">
                <button type="button" class="ghost-button compact" data-testid="favorite-jump" @click="openConversation(item.conversationId)">
                  {{ $t("查看会话") }}
                </button>
                <button type="button" class="ghost-button compact danger" data-testid="favorite-remove" @click="remove(item)">
                  {{ $t("取消收藏") }}
                </button>
              </div>
            </header>
            <div class="favorite-body" :data-kind="kindOf(item)">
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
              <MessageVoice v-else-if="item.msgType === MSG_TYPE_VOICE" :file-id="numberField(item, 'fileId')" :duration="numberField(item, 'duration') || 0" />
              <p v-else class="favorite-text">{{ messagePreview(item.msgType, item.content) }}</p>
            </div>
          </article>

          <div v-if="hasMore" class="arch-more">
            <button type="button" class="ghost-button" :disabled="loadingMore" data-testid="favorites-load-more" @click="load(false)">
              {{ loadingMore ? $t("加载中…") : $t("加载更多") }}
            </button>
          </div>
        </section>
      </div>
    </main>
  </div>
</template>
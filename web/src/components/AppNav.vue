<script setup lang="ts">
import { computed, ref } from "vue";
import { RouterLink, useRoute } from "vue-router";

import BaseIcon from "@/components/BaseIcon.vue";
import ProfileDialog from "@/components/ProfileDialog.vue";
import SettingsDialog from "@/components/settings/SettingsDialog.vue";
import UserAvatar from "@/components/UserAvatar.vue";
import { useProfileDialog } from "@/composables/profileDialog";
import { useAuthStore } from "@/stores/auth";
import { useContactStore } from "@/stores/contact";
import { useConversationStore } from "@/stores/conversation";
import { usePreferencesStore } from "@/stores/preferences";

const auth = useAuthStore();
const contact = useContactStore();
const conversation = useConversationStore();
const preferences = usePreferencesStore();
const route = useRoute();
const profile = useProfileDialog();
const settingsVisible = ref(false);

/** 免打扰会话不计入左侧角标，与微信一致。 */
const unreadTotal = computed(() =>
  conversation.list.reduce((sum, conv) => {
    if (preferences.isMuted(conv.id)) return sum;
    return sum + Math.max(0, conv.unreadCount ?? 0);
  }, 0)
);
const pendingFriends = computed(() => contact.requestBadge);

function isActive(name: string): boolean {
  return route.name === name;
}
</script>

<template>
  <aside class="app-rail" data-testid="app-nav">
    <button
      type="button"
      class="rail-avatar"
      title="个人资料"
      data-testid="open-profile"
      @click="profile.open()"
    >
      <UserAvatar
        :user-id="auth.user?.userId"
        :avatar-file-id="auth.user?.avatarFileId"
        :name="auth.user?.nickname || auth.user?.account || '我'"
        :size="38"
      />
    </button>
    <nav class="rail-nav">
      <RouterLink
        to="/"
        class="rail-item"
        :class="{ active: isActive('chat') }"
        title="聊天"
        aria-label="聊天"
        data-testid="nav-chat"
      >
        <BaseIcon name="chat" :size="24" />
        <span v-if="unreadTotal > 0" class="rail-badge" data-testid="chat-badge">{{ unreadTotal > 99 ? "99+" : unreadTotal }}</span>
      </RouterLink>
      <RouterLink
        to="/contacts"
        class="rail-item"
        :class="{ active: isActive('contacts') }"
        title="通讯录"
        aria-label="通讯录"
        data-testid="nav-contacts"
      >
        <BaseIcon name="contacts" :size="24" />
        <span v-if="pendingFriends > 0" class="rail-badge" data-testid="contact-badge">{{ pendingFriends }}</span>
      </RouterLink>
      <RouterLink
        to="/groups"
        class="rail-item"
        :class="{ active: isActive('groups') }"
        title="群聊"
        aria-label="群聊"
        data-testid="nav-groups"
      >
        <BaseIcon name="groups" :size="24" />
      </RouterLink>
      <RouterLink
        to="/files"
        class="rail-item"
        :class="{ active: isActive('files') }"
        title="聊天文件"
        aria-label="聊天文件"
        data-testid="nav-files"
      >
        <BaseIcon name="folder" :size="23" />
      </RouterLink>
      <RouterLink
        to="/favorites"
        class="rail-item"
        :class="{ active: isActive('favorites') }"
        title="收藏"
        aria-label="收藏"
        data-testid="nav-favorites"
      >
        <BaseIcon name="star" :size="23" />
      </RouterLink>
    </nav>
    <div class="rail-bottom">
      <button
        type="button"
        class="rail-item"
        title="设置"
        aria-label="设置"
        data-testid="open-settings"
        @click="settingsVisible = true"
      >
        <BaseIcon name="settings" :size="22" />
      </button>
    </div>
    <ProfileDialog />
    <SettingsDialog v-model="settingsVisible" />
  </aside>
</template>
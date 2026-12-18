<script setup lang="ts">
import { computed } from "vue";
import { RouterLink, useRoute } from "vue-router";

import BaseIcon from "@/components/BaseIcon.vue";
import ProfileDialog from "@/components/ProfileDialog.vue";
import UserAvatar from "@/components/UserAvatar.vue";
import { useProfileDialog } from "@/composables/profileDialog";
import { useAuthStore } from "@/stores/auth";
import { useContactStore } from "@/stores/contact";
import { useConversationStore } from "@/stores/conversation";

const auth = useAuthStore();
const contact = useContactStore();
const conversation = useConversationStore();
const route = useRoute();
const profile = useProfileDialog();

const unreadTotal = computed(() =>
  conversation.list.reduce((sum, conv) => sum + Math.max(0, conv.unreadCount ?? 0), 0)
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
    </nav>
    <div class="rail-bottom">
      <button type="button" class="rail-item" title="个人资料" aria-label="个人资料" @click="profile.open()">
        <BaseIcon name="settings" :size="22" />
      </button>
    </div>
    <ProfileDialog />
  </aside>
</template>
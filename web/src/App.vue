<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { RouterView, useRoute } from "vue-router";

import { http } from "@/api/http";
import { t } from "@/i18n/locales";
import { useAuthStore } from "@/stores/auth";

interface Announcement {
  id: number;
  title: string;
  content: string;
  publishedAt: number;
}

const route = useRoute();
const auth = useAuthStore();
const items = ref<Announcement[]>([]);
const dismissed = ref(false);
const loadedFor = ref(0);

const showAnnouncement = computed(
  () => auth.isAuthenticated && !route.path.startsWith("/admin") && !dismissed.value && items.value.length > 0
);

async function loadActive(): Promise<void> {
  const userId = auth.userId;
  if (userId <= 0) return;
  loadedFor.value = userId;
  try {
    const resp = await http.get<{ items: Announcement[] }>("announcements/active");
    if (auth.userId === userId) items.value = resp.items ?? [];
  } catch {
    if (auth.userId === userId) items.value = [];
  }
}

watch(
  () => [auth.isAuthenticated, auth.userId] as const,
  ([authenticated, userId]) => {
    if (authenticated && userId > 0 && loadedFor.value !== userId) {
      dismissed.value = false;
      void loadActive();
    }
    if (!authenticated) {
      items.value = [];
      loadedFor.value = 0;
      dismissed.value = false;
    }
  },
  { immediate: true }
);
</script>

<template>
  <div
    v-if="showAnnouncement"
    class="active-announcement"
    role="region"
    :aria-label="t('系统公告')"
    data-testid="active-announcement"
  >
    <div class="active-announcement-list">
      <p v-for="item in items" :key="item.id" class="active-announcement-item">
        <strong>{{ item.title }}</strong>
        <span>{{ item.content }}</span>
      </p>
    </div>
    <button type="button" data-testid="dismiss-announcements" @click="dismissed = true">{{ t("关闭") }}</button>
  </div>
  <RouterView />
</template>

<style scoped>
.active-announcement {
  display: flex;
  align-items: flex-start;
  gap: 12px;
  padding: 10px 16px;
  background: #fef3c7;
  border-bottom: 1px solid #fcd34d;
  color: #78350f;
  font-size: 13px;
}
.active-announcement-list { flex: 1; display: flex; flex-direction: column; gap: 4px; }
.active-announcement-item { margin: 0; display: flex; gap: 8px; flex-wrap: wrap; }
.active-announcement button { flex-shrink: 0; }
</style>
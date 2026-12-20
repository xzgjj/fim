<script setup lang="ts">
import { onMounted, ref } from "vue";

import { http } from "@/api/http";
import AppNav from "@/components/AppNav.vue";
import { t } from "@/i18n/locales";
import { errorMessage } from "@/utils/error";

interface Announcement {
  id: number;
  title: string;
  content: string;
  publishedAt: number;
}

const items = ref<Announcement[]>([]);
const error = ref("");

function formatTime(ms: number): string {
  return ms > 0 ? new Date(ms).toLocaleString() : "";
}

onMounted(async () => {
  try {
    const resp = await http.get<{ items: Announcement[] }>("announcements/active");
    items.value = resp.items ?? [];
  } catch (err) {
    error.value = errorMessage(-1, err instanceof Error ? err.message : "");
  }
});
</script>

<template>
  <div class="announcements-page">
    <AppNav />
    <main class="announcements-main">
      <h1>{{ t("系统公告") }}</h1>
      <p v-if="error" class="admin-error">{{ error }}</p>
      <p v-else-if="items.length === 0">{{ t("暂无公告") }}</p>
      <article v-for="item in items" :key="item.id">
        <h2>{{ item.title }}</h2>
        <time>{{ formatTime(item.publishedAt) }}</time>
        <p>{{ item.content }}</p>
      </article>
    </main>
  </div>
</template>

<style scoped>
.announcements-page { display: flex; min-height: 100vh; }
.announcements-main { flex: 1; padding: 24px; max-width: 720px; }
article { background: #fff; border-radius: 8px; padding: 16px; margin-bottom: 12px; }
article time { color: #6b7280; font-size: 12px; }
</style>
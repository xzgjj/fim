<script setup lang="ts">
import { onMounted, ref } from "vue";

import { queryLogs, type AdminLogItem } from "@/api/admin";
import { runtime } from "@/config/runtime";
import { t } from "@/i18n/locales";
import { errorMessage } from "@/utils/error";

const category = ref("");
const service = ref("");
const level = ref("");
const keyword = ref("");
const page = ref(1);
const items = ref<AdminLogItem[]>([]);
const total = ref(0);
const error = ref("");

async function load(): Promise<void> {
  error.value = "";
  try {
    const resp = await queryLogs({
      category: category.value,
      service: service.value.trim(),
      level: level.value,
      keyword: keyword.value.trim(),
      page: page.value,
      pageSize: runtime.admin.pageSize
    });
    items.value = resp.items ?? [];
    total.value = resp.total;
  } catch (err) {
    error.value = errorMessage(-1, err instanceof Error ? err.message : "");
  }
}

function formatTime(ms: number): string {
  return ms > 0 ? new Date(ms).toLocaleString() : "-";
}

onMounted(() => void load());
</script>

<template>
  <section>
    <h1>{{ t("日志查询") }}</h1>
    <div class="admin-toolbar">
      <input v-model="category" :placeholder="t('分类')" />
      <input v-model="service" :placeholder="t('服务')" />
      <select v-model="level">
        <option value="">{{ t("全部级别") }}</option>
        <option value="error">error</option>
        <option value="warn">warn</option>
        <option value="info">info</option>
        <option value="debug">debug</option>
      </select>
      <input v-model="keyword" :placeholder="t('关键词')" />
      <button type="button" @click="page = 1; load()">{{ t("查询") }}</button>
    </div>
    <p v-if="error" class="admin-error">{{ error }}</p>
    <table class="admin-table">
      <thead><tr><th>{{ t("时间") }}</th><th>{{ t("级别") }}</th><th>{{ t("分类") }}</th><th>{{ t("服务") }}</th><th>{{ t("事件") }}</th><th>{{ t("用户") }}</th><th>{{ t("详情") }}</th></tr></thead>
      <tbody>
        <tr v-for="row in items" :key="row.eventId">
          <td>{{ formatTime(row.occurredAt) }}</td><td>{{ row.level }}</td><td>{{ row.category }}</td>
          <td>{{ row.service }}</td><td>{{ row.eventType }}</td><td>{{ row.userId || "-" }}</td>
          <td class="admin-detail">{{ JSON.stringify(row.detail) }}</td>
        </tr>
      </tbody>
    </table>
    <div class="admin-pager">
      <button type="button" :disabled="page <= 1" @click="page--; load()">{{ t("上一页") }}</button>
      <span>{{ page }} / {{ Math.max(1, Math.ceil(total / runtime.admin.pageSize)) }}</span>
      <button type="button" :disabled="page * runtime.admin.pageSize >= total" @click="page++; load()">{{ t("下一页") }}</button>
    </div>
  </section>
</template>

<style scoped>
.admin-detail { max-width: 320px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
</style>
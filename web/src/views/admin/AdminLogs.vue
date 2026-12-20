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
const userId = ref("");
const traceId = ref("");
const from = ref("");
const to = ref("");
const page = ref(1);
const items = ref<AdminLogItem[]>([]);
const total = ref(0);
const error = ref("");
const expanded = ref<Record<string, boolean>>({});

function toMillis(value: string): string {
  if (!value) return "";
  const parsed = Date.parse(value);
  return Number.isFinite(parsed) ? String(parsed) : "";
}

async function load(): Promise<void> {
  error.value = "";
  try {
    const uid = userId.value.trim();
    const resp = await queryLogs({
      category: category.value.trim(),
      service: service.value.trim(),
      level: level.value,
      keyword: keyword.value.trim(),
      userId: uid && Number.isFinite(Number(uid)) ? Number(uid) : "",
      traceId: traceId.value.trim(),
      from: toMillis(from.value),
      to: toMillis(to.value),
      page: page.value,
      pageSize: runtime.admin.pageSize
    });
    items.value = resp.items ?? [];
    total.value = resp.total;
    expanded.value = {};
  } catch (err) {
    error.value = errorMessage(-1, err instanceof Error ? err.message : "");
  }
}

function toggleDetail(eventId: string): void {
  expanded.value = { ...expanded.value, [eventId]: !expanded.value[eventId] };
}

function prettyDetail(detail: Record<string, unknown>): string {
  return JSON.stringify(detail ?? {}, null, 2);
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
      <input v-model="userId" :placeholder="t('用户 ID')" />
      <input v-model="traceId" :placeholder="t('Trace ID')" />
      <label>{{ t("开始时间") }}<input v-model="from" type="datetime-local" /></label>
      <label>{{ t("结束时间") }}<input v-model="to" type="datetime-local" /></label>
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
          <td class="admin-detail">
            <button
              type="button"
              class="detail-toggle"
              :aria-expanded="expanded[row.eventId] === true"
              @click="toggleDetail(row.eventId)"
            >
              {{ expanded[row.eventId] ? t("收起") : t("展开") }}
            </button>
            <pre v-if="expanded[row.eventId]" class="detail-json">{{ prettyDetail(row.detail) }}</pre>
          </td>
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
.admin-detail { max-width: 360px; }
.detail-toggle { font-size: 12px; }
.detail-json {
  margin: 6px 0 0;
  max-height: 220px;
  overflow: auto;
  padding: 8px;
  background: #f9fafb;
  border-radius: 4px;
  font-size: 12px;
  white-space: pre-wrap;
  word-break: break-all;
}
</style>
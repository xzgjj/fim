<script setup lang="ts">
import { onMounted, ref } from "vue";

import { statsDaily, statsOverview, type AdminStatDaily, type AdminStatsOverview } from "@/api/admin";
import AdminTrendChart from "@/components/AdminTrendChart.vue";
import { runtime } from "@/config/runtime";
import { t } from "@/i18n/locales";
import { errorMessage } from "@/utils/error";

const overview = ref<AdminStatsOverview | null>(null);
const daily = ref<AdminStatDaily[]>([]);
const error = ref("");

function day(offset: number): string {
  const d = new Date(Date.now() + offset * 86400000);
  return d.toISOString().slice(0, 10);
}

async function load(): Promise<void> {
  error.value = "";
  try {
    overview.value = await statsOverview();
    const resp = await statsDaily(day(-(runtime.admin.dashboardRangeDays - 1)), day(0));
    daily.value = resp.items;
  } catch (err) {
    error.value = errorMessage(-1, err instanceof Error ? err.message : "");
  }
}

onMounted(() => void load());
</script>

<template>
  <section>
    <h1>{{ t("概览") }}</h1>
    <p v-if="error" class="admin-error">{{ error }}</p>
    <div v-if="overview" class="admin-cards">
      <div class="card"><span>{{ t("用户总数") }}</span><strong>{{ overview.totalUsers }}</strong></div>
      <div class="card"><span>{{ t("群组总数") }}</span><strong>{{ overview.totalGroups }}</strong></div>
      <div class="card"><span>{{ t("今日新增") }}</span><strong>{{ overview.todayNewUsers }}</strong></div>
      <div class="card"><span>{{ t("今日活跃") }}</span><strong>{{ overview.todayActiveUsers }}</strong></div>
      <div class="card"><span>{{ t("今日消息") }}</span><strong>{{ overview.todayMessages }}</strong></div>
      <div class="card"><span>{{ t("今日文件") }}</span><strong>{{ overview.todayFiles }}</strong></div>
      <div class="card"><span>{{ t("今日撤回") }}</span><strong>{{ overview.todayRecalls }}</strong></div>
      <div class="card"><span>{{ t("当前在线连接") }}</span><strong>{{ overview.onlineConnections }}</strong></div>
    </div>
    <h2>{{ t("按日统计") }}</h2>
    <h3>{{ t("日统计趋势") }}</h3>
    <AdminTrendChart :items="daily" />
    <table class="admin-table">
      <thead><tr><th>{{ t("日期") }}</th><th>{{ t("新增") }}</th><th>{{ t("活跃") }}</th><th>{{ t("消息") }}</th><th>{{ t("文件") }}</th><th>{{ t("撤回") }}</th><th>{{ t("群组") }}</th></tr></thead>
      <tbody>
        <tr v-for="row in daily" :key="row.date">
          <td>{{ row.date }}</td><td>{{ row.newUsers }}</td><td>{{ row.activeUsers }}</td><td>{{ row.messages }}</td>
          <td>{{ row.files }}</td><td>{{ row.recalls }}</td><td>{{ row.groups }}</td>
        </tr>
      </tbody>
    </table>
  </section>
</template>

<style scoped>
.admin-cards { display: grid; grid-template-columns: repeat(auto-fill, minmax(150px, 1fr)); gap: 12px; margin-bottom: 24px; }
.card { background: #fff; border-radius: 8px; padding: 12px; display: flex; flex-direction: column; gap: 6px; }
.card strong { font-size: 22px; }
.admin-error { color: #dc2626; }
</style>
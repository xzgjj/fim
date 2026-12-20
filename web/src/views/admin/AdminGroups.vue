<script setup lang="ts">
import { onMounted, ref } from "vue";

import { listGroups, setGroupStatus, type AdminGroup } from "@/api/admin";
import { runtime } from "@/config/runtime";
import { t } from "@/i18n/locales";
import { useAdminStore } from "@/stores/admin";
import { adminPromptReason } from "@/utils/adminConfirm";
import { errorMessage } from "@/utils/error";

const admin = useAdminStore();
const keyword = ref("");
const status = ref<"" | "0" | "2">("");
const page = ref(1);
const items = ref<AdminGroup[]>([]);
const total = ref(0);
const error = ref("");

async function load(): Promise<void> {
  error.value = "";
  try {
    const resp = await listGroups({
      keyword: keyword.value.trim(),
      status: status.value === "" ? undefined : Number(status.value),
      page: page.value,
      pageSize: runtime.admin.pageSize
    });
    items.value = resp.items ?? [];
    total.value = resp.total;
  } catch (err) {
    error.value = errorMessage(-1, err instanceof Error ? err.message : "");
  }
}

async function toggle(group: AdminGroup): Promise<void> {
  if (!admin.isSuper) return;
  const next = group.status === 2 ? 0 : 2;
  const title = next === 2 ? t("封禁") : t("解封");
  const message = next === 2
    ? t("确定封禁群组 {name}？封禁后群内将无法发送消息。", { name: group.name })
    : t("确定解封群组 {name}？", { name: group.name });
  const reason = await adminPromptReason(message, title);
  if (!reason) return;
  error.value = "";
  try {
    await setGroupStatus(group.groupId, next, reason);
    await load();
  } catch (err) {
    error.value = errorMessage(-1, err instanceof Error ? err.message : "");
  }
}

onMounted(() => void load());
</script>

<template>
  <section>
    <h1>{{ t("群组管理") }}</h1>
    <div class="admin-toolbar">
      <input v-model="keyword" :placeholder="t('群名称或群号')" />
      <select v-model="status">
        <option value="">{{ t("全部") }}</option>
        <option value="0">{{ t("正常") }}</option>
        <option value="2">{{ t("已封禁") }}</option>
      </select>
      <button type="button" @click="page = 1; load()">{{ t("搜索") }}</button>
    </div>
    <p v-if="error" class="admin-error">{{ error }}</p>
    <table class="admin-table">
      <thead><tr><th>ID</th><th>{{ t("群号") }}</th><th>{{ t("群名称") }}</th><th>{{ t("成员数") }}</th><th>{{ t("状态") }}</th><th>{{ t("操作") }}</th></tr></thead>
      <tbody>
        <tr v-for="group in items" :key="group.groupId">
          <td>{{ group.groupId }}</td><td>{{ group.groupNo }}</td><td>{{ group.name }}</td><td>{{ group.memberCount }}</td>
          <td>{{ group.status === 2 ? t("已封禁") : t("正常") }}</td>
          <td>
            <button v-if="admin.isSuper" type="button" @click="toggle(group)">{{ group.status === 2 ? t("解封") : t("封禁") }}</button>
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
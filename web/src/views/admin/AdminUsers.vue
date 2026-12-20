<script setup lang="ts">
import { onMounted, ref } from "vue";

import { listUsers, setUserStatus, type AdminUser } from "@/api/admin";
import { runtime } from "@/config/runtime";
import { t } from "@/i18n/locales";
import { useAdminStore } from "@/stores/admin";
import { adminPromptReason } from "@/utils/adminConfirm";
import { errorMessage } from "@/utils/error";

const admin = useAdminStore();
const keyword = ref("");
const status = ref<"" | "0" | "1">("");
const page = ref(1);
const items = ref<AdminUser[]>([]);
const total = ref(0);
const error = ref("");

async function load(): Promise<void> {
  error.value = "";
  try {
    const resp = await listUsers({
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

async function toggle(user: AdminUser): Promise<void> {
  if (!admin.isSuper) return;
  const next = user.status === 1 ? 0 : 1;
  const title = next === 1 ? t("封禁") : t("解封");
  const message = next === 1
    ? t("确定封禁账号 {account}？封禁后该用户所有会话将失效。", { account: user.account })
    : t("确定解封账号 {account}？");
  const reason = await adminPromptReason(message, title);
  if (!reason) return;
  error.value = "";
  try {
    await setUserStatus(user.userId, next, reason);
    await load();
  } catch (err) {
    error.value = errorMessage(-1, err instanceof Error ? err.message : "");
  }
}

onMounted(() => void load());
</script>

<template>
  <section>
    <h1>{{ t("用户管理") }}</h1>
    <div class="admin-toolbar">
      <input v-model="keyword" :placeholder="t('账号或昵称')" />
      <select v-model="status">
        <option value="">{{ t("全部") }}</option>
        <option value="0">{{ t("正常") }}</option>
        <option value="1">{{ t("已封禁") }}</option>
      </select>
      <button type="button" @click="page = 1; load()">{{ t("搜索") }}</button>
    </div>
    <p v-if="error" class="admin-error">{{ error }}</p>
    <table class="admin-table">
      <thead><tr><th>ID</th><th>{{ t("账号") }}</th><th>{{ t("昵称") }}</th><th>{{ t("状态") }}</th><th>{{ t("操作") }}</th></tr></thead>
      <tbody>
        <tr v-for="user in items" :key="user.userId">
          <td>{{ user.userId }}</td><td>{{ user.account }}</td><td>{{ user.nickname }}</td>
          <td>{{ user.status === 1 ? t("已封禁") : t("正常") }}</td>
          <td>
            <button v-if="admin.isSuper" type="button" @click="toggle(user)">{{ user.status === 1 ? t("解封") : t("封禁") }}</button>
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
<script setup lang="ts">
import { onMounted, ref } from "vue";

import { deleteConfig, listConfigs, setConfig, type AdminConfigItem } from "@/api/admin";
import { t } from "@/i18n/locales";
import { useAdminStore } from "@/stores/admin";
import { adminConfirm } from "@/utils/adminConfirm";
import { errorMessage } from "@/utils/error";

const admin = useAdminStore();
const items = ref<AdminConfigItem[]>([]);
const editKey = ref("");
const editValue = ref("");
const editDescription = ref("");
const error = ref("");

async function load(): Promise<void> {
  error.value = "";
  try {
    items.value = (await listConfigs()).items ?? [];
  } catch (err) {
    error.value = errorMessage(-1, err instanceof Error ? err.message : "");
  }
}

function pick(item: AdminConfigItem): void {
  editKey.value = item.key;
  editValue.value = JSON.stringify(item.value);
  editDescription.value = item.description;
}

async function save(): Promise<void> {
  if (!admin.isSuper) return;
  const key = editKey.value.trim();
  if (!key) {
    error.value = t("配置键不能为空");
    return;
  }
  let parsed: unknown;
  try {
    parsed = JSON.parse(editValue.value);
  } catch {
    error.value = t("配置值需为合法 JSON");
    return;
  }
  if (!(await adminConfirm(t("确定保存配置 {key}？", { key }), t("保存配置")))) return;
  error.value = "";
  try {
    await setConfig(key, parsed, editDescription.value.trim());
    await load();
  } catch (err) {
    error.value = errorMessage(-1, err instanceof Error ? err.message : "");
  }
}

async function remove(key: string): Promise<void> {
  if (!admin.isSuper) return;
  if (!(await adminConfirm(t("确定删除配置 {key}？", { key }), t("删除配置")))) return;
  error.value = "";
  try {
    await deleteConfig(key);
    await load();
  } catch (err) {
    error.value = errorMessage(-1, err instanceof Error ? err.message : "");
  }
}

onMounted(() => void load());
</script>

<template>
  <section>
    <h1>{{ t("系统配置") }}</h1>
    <p v-if="error" class="admin-error">{{ error }}</p>
    <table class="admin-table">
      <thead><tr><th>Key</th><th>{{ t("值") }}</th><th>{{ t("说明") }}</th><th>{{ t("操作") }}</th></tr></thead>
      <tbody>
        <tr v-for="item in items" :key="item.key">
          <td>{{ item.key }}</td><td>{{ JSON.stringify(item.value) }}</td><td>{{ item.description }}</td>
          <td>
            <template v-if="admin.isSuper">
              <button type="button" @click="pick(item)">{{ t("编辑") }}</button>
              <button type="button" @click="remove(item.key)">{{ t("删除") }}</button>
            </template>
          </td>
        </tr>
      </tbody>
    </table>
    <form v-if="admin.isSuper" class="admin-form" @submit.prevent="save">
      <h2>{{ t("新增或修改配置") }}</h2>
      <input v-model="editKey" :placeholder="t('配置键（如 conv.recall_window）')" />
      <input v-model="editValue" :placeholder="t('JSON 值')" />
      <input v-model="editDescription" :placeholder="t('说明')" />
      <button type="submit">{{ t("保存") }}</button>
    </form>
  </section>
</template>
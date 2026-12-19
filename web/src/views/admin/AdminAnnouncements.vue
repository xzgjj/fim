<script setup lang="ts">
import { onMounted, ref } from "vue";

import {
  createAnnouncement,
  deleteAnnouncement,
  listAnnouncements,
  offlineAnnouncement,
  publishAnnouncement,
  updateAnnouncement,
  type AdminAnnouncement
} from "@/api/admin";
import { runtime } from "@/config/runtime";
import { t } from "@/i18n/locales";
import { useAdminStore } from "@/stores/admin";
import { errorMessage } from "@/utils/error";

const admin = useAdminStore();
const items = ref<AdminAnnouncement[]>([]);
const total = ref(0);
const page = ref(1);
const editId = ref(0);
const title = ref("");
const content = ref("");
const error = ref("");

function statusLabel(status: number): string {
  if (status === 1) return t("已发布");
  if (status === 2) return t("已下线");
  return t("草稿");
}

async function load(): Promise<void> {
  error.value = "";
  try {
    const resp = await listAnnouncements(page.value, runtime.admin.pageSize);
    items.value = resp.items ?? [];
    total.value = resp.total;
  } catch (err) {
    error.value = errorMessage(-1, err instanceof Error ? err.message : "");
  }
}

function edit(item: AdminAnnouncement): void {
  editId.value = item.id;
  title.value = item.title;
  content.value = item.content;
}

function reset(): void {
  editId.value = 0;
  title.value = "";
  content.value = "";
}

async function save(): Promise<void> {
  error.value = "";
  try {
    if (editId.value > 0) await updateAnnouncement(editId.value, title.value, content.value);
    else await createAnnouncement(title.value, content.value);
    reset();
    await load();
  } catch (err) {
    error.value = errorMessage(-1, err instanceof Error ? err.message : "");
  }
}

async function action(fn: (id: number) => Promise<unknown>, id: number): Promise<void> {
  error.value = "";
  try {
    await fn(id);
    await load();
  } catch (err) {
    error.value = errorMessage(-1, err instanceof Error ? err.message : "");
  }
}

onMounted(() => void load());
</script>

<template>
  <section>
    <h1>{{ t("公告管理") }}</h1>
    <p v-if="error" class="admin-error">{{ error }}</p>
    <table class="admin-table">
      <thead><tr><th>ID</th><th>{{ t("标题") }}</th><th>{{ t("状态") }}</th><th>{{ t("操作") }}</th></tr></thead>
      <tbody>
        <tr v-for="item in items" :key="item.id">
          <td>{{ item.id }}</td><td>{{ item.title }}</td><td>{{ statusLabel(item.status) }}</td>
          <td>
            <template v-if="admin.isSuper">
              <button type="button" @click="edit(item)">{{ t("编辑") }}</button>
              <button v-if="item.status !== 1" type="button" @click="action(publishAnnouncement, item.id)">{{ t("发布") }}</button>
              <button v-if="item.status === 1" type="button" @click="action(offlineAnnouncement, item.id)">{{ t("下线") }}</button>
              <button type="button" @click="action(deleteAnnouncement, item.id)">{{ t("删除") }}</button>
            </template>
          </td>
        </tr>
      </tbody>
    </table>
    <div class="admin-pager">
      <button type="button" :disabled="page <= 1" @click="page--; load()">{{ t("上一页") }}</button>
      <span>{{ page }} / {{ Math.max(1, Math.ceil(total / runtime.admin.pageSize)) }}</span>
      <button type="button" :disabled="page * runtime.admin.pageSize >= total" @click="page++; load()">{{ t("下一页") }}</button>
    </div>
    <form v-if="admin.isSuper" class="admin-form" @submit.prevent="save">
      <h2>{{ editId > 0 ? t("编辑公告") : t("新建公告") }}</h2>
      <input v-model="title" :placeholder="t('公告标题')" />
      <textarea v-model="content" rows="4" :placeholder="t('公告内容')" />
      <button type="submit">{{ t("保存") }}</button>
      <button v-if="editId > 0" type="button" @click="reset">{{ t("取消") }}</button>
    </form>
  </section>
</template>
<script setup lang="ts">
import { ref } from "vue";
import { useRouter } from "vue-router";

import { t } from "@/i18n/locales";
import { useAdminStore } from "@/stores/admin";
import { errorMessage } from "@/utils/error";

const router = useRouter();
const admin = useAdminStore();
const username = ref("");
const password = ref("");
const error = ref("");
const submitting = ref(false);

async function submit(): Promise<void> {
  if (!username.value.trim() || !password.value) {
    error.value = t("请输入账号和密码");
    return;
  }
  submitting.value = true;
  error.value = "";
  try {
    await admin.login(username.value.trim(), password.value);
    await router.replace({ name: admin.admin?.mustChangePassword ? "admin-password" : "admin-dashboard" });
  } catch (err) {
    error.value = errorMessage(-1, err instanceof Error ? err.message : "");
  } finally {
    submitting.value = false;
  }
}
</script>

<template>
  <div class="admin-login">
    <form @submit.prevent="submit">
      <h1>{{ t("管理后台登录") }}</h1>
      <label>{{ t("账号") }}<input v-model="username" autocomplete="username" /></label>
      <label>{{ t("密码") }}<input v-model="password" type="password" autocomplete="current-password" /></label>
      <p v-if="error" class="admin-error">{{ error }}</p>
      <button type="submit" :disabled="submitting">{{ submitting ? t("登录中…") : t("登录") }}</button>
    </form>
  </div>
</template>

<style scoped>
.admin-login { min-height: 100vh; display: flex; align-items: center; justify-content: center; background: #f5f6f8; }
form { width: 320px; padding: 24px; background: #fff; border-radius: 10px; display: flex; flex-direction: column; gap: 12px; }
label { display: flex; flex-direction: column; gap: 4px; font-size: 14px; }
input { padding: 8px; border: 1px solid #d1d5db; border-radius: 6px; }
button { padding: 10px; border: 0; border-radius: 6px; background: #2563eb; color: #fff; cursor: pointer; }
.admin-error { color: #dc2626; font-size: 13px; }
</style>
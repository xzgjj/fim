<script setup lang="ts">
import { ElMessage } from "element-plus";
import { ref } from "vue";
import { useRouter } from "vue-router";

import { t } from "@/i18n/locales";
import { useAdminStore } from "@/stores/admin";
import { errorMessage } from "@/utils/error";

const router = useRouter();
const admin = useAdminStore();
const oldPassword = ref("");
const newPassword = ref("");
const confirmPassword = ref("");
const error = ref("");
const submitting = ref(false);

function validate(): string {
  if (!oldPassword.value) return t("请输入原密码");
  if (newPassword.value.length < 8 || newPassword.value.length > 72) return t("新密码长度需为 8-72 位");
  if (!/[A-Za-z]/.test(newPassword.value) || !/\d/.test(newPassword.value)) return t("新密码需同时包含字母和数字");
  if (newPassword.value === oldPassword.value) return t("新密码不能与原密码相同");
  if (newPassword.value !== confirmPassword.value) return t("两次输入的新密码不一致");
  return "";
}

async function submit(): Promise<void> {
  error.value = validate();
  if (error.value) return;
  submitting.value = true;
  try {
    await admin.changePassword(oldPassword.value, newPassword.value);
    ElMessage.success(t("密码修改成功"));
    await router.replace({ name: "admin-dashboard" });
  } catch (err) {
    error.value = errorMessage(-1, err instanceof Error ? err.message : "");
  } finally {
    submitting.value = false;
  }
}
</script>

<template>
  <div class="admin-password">
    <form @submit.prevent="submit">
      <h1>{{ t("修改密码") }}</h1>
      <p v-if="admin.admin?.mustChangePassword" class="admin-hint">{{ t("首次登录须修改初始密码") }}</p>
      <label>{{ t("原密码") }}<input v-model="oldPassword" type="password" autocomplete="current-password" /></label>
      <label>{{ t("新密码") }}<input v-model="newPassword" type="password" autocomplete="new-password" /></label>
      <label>{{ t("确认新密码") }}<input v-model="confirmPassword" type="password" autocomplete="new-password" /></label>
      <p v-if="error" class="admin-error">{{ error }}</p>
      <button type="submit" :disabled="submitting">{{ submitting ? t("提交中…") : t("修改密码") }}</button>
    </form>
  </div>
</template>

<style scoped>
.admin-password { max-width: 360px; }
form { padding: 24px; background: #fff; border-radius: 10px; display: flex; flex-direction: column; gap: 12px; }
label { display: flex; flex-direction: column; gap: 4px; font-size: 14px; }
input { padding: 8px; border: 1px solid #d1d5db; border-radius: 6px; }
button { padding: 10px; border: 0; border-radius: 6px; background: #2563eb; color: #fff; cursor: pointer; }
.admin-hint { margin: 0; color: #b45309; font-size: 13px; }
.admin-error { color: #dc2626; font-size: 13px; }
</style>
<script setup lang="ts">
import { ElButton, ElForm, ElFormItem, ElInput } from "element-plus";
import { computed, ref } from "vue";
import { useRouter } from "vue-router";

import { getRealtimeClient, hasRealtimeClient } from "@/realtime/instance";
import { useAuthStore } from "@/stores/auth";
import { useConnectionStore } from "@/stores/connection";
import { errorMessage, errorCodeOf } from "@/utils/error";

const auth = useAuthStore();
const connection = useConnectionStore();
const router = useRouter();
const account = ref("");
const password = ref("");
const submitting = ref(false);
const error = ref("");

const notice = computed(() => {
  if (connection.state === "kicked") return connection.kickedMessage || "你已被强制下线";
  if (connection.authLost) return "登录已失效，请重新登录";
  return "";
});

async function submit(): Promise<void> {
  error.value = "";
  if (!account.value.trim() || !password.value) {
    error.value = "请输入账号和密码";
    return;
  }
  submitting.value = true;
  try {
    await auth.login(account.value.trim(), password.value);
    connection.setAuthLost(false);
    connection.setState("idle");
    if (hasRealtimeClient()) {
      void getRealtimeClient().start().catch((err: unknown) => console.warn("realtime connect failed", err));
    }
    await router.push({ name: "chat" });
  } catch (err) {
    const code = errorCodeOf(err);
    const message = err instanceof Error ? err.message : "";
    error.value = errorMessage(code ?? -1, message);
  } finally {
    submitting.value = false;
  }
}
</script>

<template>
  <div class="login-page">
    <div class="login-card">
      <h1>FIM 登录</h1>
      <div v-if="notice" class="login-notice" data-testid="login-notice">{{ notice }}</div>
      <ElForm label-position="top" @submit.prevent="submit">
        <ElFormItem label="账号">
          <ElInput v-model="account" data-testid="login-account" placeholder="请输入账号" />
        </ElFormItem>
        <ElFormItem label="密码">
          <ElInput
            v-model="password"
            data-testid="login-password"
            type="password"
            placeholder="请输入密码"
            @keyup.enter="submit"
          />
        </ElFormItem>
        <ElButton
          type="primary"
          :loading="submitting"
          data-testid="login-submit"
          style="width: 100%"
          @click="submit"
        >
          登录
        </ElButton>
      </ElForm>
      <div class="login-error" data-testid="login-error">{{ error }}</div>
    </div>
  </div>
</template>
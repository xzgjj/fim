<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { useRouter } from "vue-router";

import BaseIcon from "@/components/BaseIcon.vue";
import { getRealtimeClient, hasRealtimeClient } from "@/realtime/instance";
import { useAuthStore } from "@/stores/auth";
import { useConnectionStore } from "@/stores/connection";
import { clearAvatarCache } from "@/avatar/avatarCache";
import { t } from "@/i18n/locales";
import { errorCodeOf, errorMessage } from "@/utils/error";
import { forgetLogin, readSavedLogins, rememberLogin, type SavedLogin } from "@/utils/loginMemory";

const auth = useAuthStore();
const connection = useConnectionStore();
const router = useRouter();

type Mode = "login" | "register";
const mode = ref<Mode>("login");
const account = ref("");
const password = ref("");
const nickname = ref("");
const confirmPassword = ref("");
const submitting = ref(false);
const error = ref("");
const savedLogins = ref<SavedLogin[]>([]);
const remember = ref(true);

onMounted(() => {
  savedLogins.value = readSavedLogins();
  const latest = savedLogins.value[0];
  if (latest) {
    account.value = latest.account;
    password.value = latest.password;
  }
});

function pickSaved(login: SavedLogin): void {
  account.value = login.account;
  password.value = login.password;
  error.value = "";
}

function removeSaved(event: Event, login: SavedLogin): void {
  event.stopPropagation();
  savedLogins.value = forgetLogin(login.account);
  if (account.value.trim() === login.account) {
    account.value = "";
    password.value = "";
  }
}

const notice = computed(() => {
  if (connection.state === "kicked") return connection.kickedMessage || t("你已被强制下线");
  if (connection.authLost) return t("登录已失效，请重新登录");
  return "";
});

function switchMode(next: Mode): void {
  mode.value = next;
  error.value = "";
}

async function enterApp(): Promise<void> {
  connection.setAuthLost(false);
  connection.setState("idle");
  clearAvatarCache();
  try {
    await getRealtimeClient().start();
  } catch (err) {
    console.warn("realtime connect failed", err);
  }
  await router.push({ name: "chat" });
}

async function submit(): Promise<void> {
  error.value = "";
  const acc = account.value.trim();
  if (!acc || !password.value) {
    error.value = t("请输入账号和密码");
    return;
  }
  if (mode.value === "register") {
    if (acc.length < 6 || acc.length > 32 || !/^[A-Za-z0-9_.%@-]+$/.test(acc)) {
      error.value = t("账号需为 6-32 位字母、数字或 _ . % @ -");
      return;
    }
    const nick = nickname.value.trim();
    if (!nick) {
      error.value = t("请输入昵称");
      return;
    }
    if (nick.length > 20) {
      error.value = t("昵称不能超过 20 个字符");
      return;
    }
    if (password.value.length < 8) {
      error.value = t("密码至少需要 8 位");
      return;
    }
    if (password.value !== confirmPassword.value) {
      error.value = t("两次输入的密码不一致");
      return;
    }
  }
  submitting.value = true;
  try {
    if (mode.value === "register") {
      await auth.register(acc, password.value, nickname.value.trim());
    } else {
      await auth.login(acc, password.value);
    }
    if (remember.value) {
      savedLogins.value = rememberLogin(acc, password.value, auth.user?.nickname);
    }
    await enterApp();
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
    <div class="login-shell">
      <aside class="login-brand">
        <div class="brand-mark">
          <BaseIcon name="chat" :size="34" />
        </div>
        <h1>FIM</h1>
        <p>{{ $t("简单、干净、即时可达的沟通工具") }}</p>
        <ul class="brand-points">
          <li><span class="brand-dot" />{{ $t("即时消息与富媒体传输") }}</li>
          <li><span class="brand-dot" />{{ $t("好友、群聊与个人资料") }}</li>
          <li><span class="brand-dot" />{{ $t("语音与视频通话") }}</li>
        </ul>
      </aside>
      <section class="login-card">
        <div class="auth-tabs" role="tablist">
          <button
            type="button"
            role="tab"
            :aria-selected="mode === 'login'"
            :class="{ active: mode === 'login' }"
            data-testid="auth-tab-login"
            @click="switchMode('login')"
          >
            {{ $t("登录") }}
          </button>
          <button
            type="button"
            role="tab"
            :aria-selected="mode === 'register'"
            :class="{ active: mode === 'register' }"
            data-testid="auth-tab-register"
            @click="switchMode('register')"
          >
            {{ $t("注册账号") }}
          </button>
        </div>
        <p class="login-subtitle">
          {{ mode === "login" ? $t("欢迎回来，请登录你的账号") : $t("创建账号后即可添加好友并开始聊天") }}
        </p>
        <div v-if="notice" class="login-notice" data-testid="login-notice">{{ notice }}</div>
        <div v-if="savedLogins.length > 0 && mode === 'login'" class="saved-logins" data-testid="saved-logins">
          <span class="saved-logins-title">{{ $t("已记住的账号") }}</span>
          <div class="saved-logins-list">
            <div
              v-for="login in savedLogins"
              :key="login.account"
              class="saved-login-chip"
              :class="{ active: account.trim() === login.account }"
              role="button"
              tabindex="0"
              :data-testid="`saved-login-${login.account}`"
              @click="pickSaved(login)"
              @keyup.enter="pickSaved(login)"
            >
              <span class="saved-login-name">{{ login.nickname ? `${login.nickname}（${login.account}）` : login.account }}</span>
              <button
                type="button"
                class="saved-login-forget"
                :data-testid="`forget-login-${login.account}`"
                :aria-label="$t('移除已记住的账号')"
                @click="removeSaved($event, login)"
              >
                ×
              </button>
            </div>
          </div>
        </div>
        <form class="login-form" @submit.prevent="submit">
          <label class="login-field">
            <span>{{ $t("账号") }}</span>
            <input
              v-model="account"
              autocomplete="username"
              :placeholder="$t('请输入账号')"
              data-testid="login-account"
              maxlength="32"
            />
          </label>
          <label v-if="mode === 'register'" class="login-field">
            <span>{{ $t("昵称") }}</span>
            <input
              v-model="nickname"
              autocomplete="nickname"
              :placeholder="$t('请输入昵称')"
              data-testid="register-nickname"
              maxlength="20"
            />
          </label>
          <label class="login-field">
            <span>{{ $t("密码") }}</span>
            <input
              v-model="password"
              autocomplete="current-password"
              type="password"
              :placeholder="$t('请输入密码')"
              data-testid="login-password"
              maxlength="64"
              @keyup.enter="submit"
            />
          </label>
          <label v-if="mode === 'register'" class="login-field">
            <span>{{ $t("确认密码") }}</span>
            <input
              v-model="confirmPassword"
              autocomplete="new-password"
              type="password"
              :placeholder="$t('请再次输入密码')"
              data-testid="register-confirm"
              maxlength="64"
              @keyup.enter="submit"
            />
          </label>
          <label v-if="mode === 'login'" class="remember-login">
            <input v-model="remember" type="checkbox" data-testid="login-remember" />
            <span>{{ $t("记住账号和密码，下次自动填入") }}</span>
          </label>
          <button
            type="submit"
            class="primary-button login-submit"
            :disabled="submitting"
            data-testid="login-submit"
          >
            {{ submitting ? $t("请稍候…") : mode === "login" ? $t("登录") : $t("注册并登录") }}
          </button>
        </form>
        <div class="login-error" data-testid="login-error">{{ error }}</div>
        <div class="login-switch">
          <template v-if="mode === 'login'">
            {{ $t("还没有账号？") }}
            <button type="button" data-testid="switch-to-register" @click="switchMode('register')">{{ $t("立即注册") }}</button>
          </template>
          <template v-else>
            {{ $t("已有账号？") }}
            <button type="button" data-testid="switch-to-login" @click="switchMode('login')">{{ $t("返回登录") }}</button>
          </template>
        </div>
      </section>
    </div>
  </div>
</template>

<style scoped>
.saved-logins {
  margin: 4px 0 12px;
}

.saved-logins-title {
  display: block;
  margin-bottom: 6px;
  font-size: 12px;
  color: #8a8a8a;
}

.saved-logins-list {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.saved-login-chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 5px 8px 5px 10px;
  border: 1px solid #d9d9d9;
  border-radius: 16px;
  background: #fff;
  font-size: 12px;
  color: #333;
  cursor: pointer;
  user-select: none;
}

.saved-login-chip:hover,
.saved-login-chip.active {
  border-color: var(--accent, #07c160);
  color: var(--accent, #07c160);
}

.saved-login-forget {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 16px;
  height: 16px;
  padding: 0;
  border: none;
  border-radius: 50%;
  background: transparent;
  color: #999;
  font-size: 14px;
  line-height: 1;
  cursor: pointer;
}

.saved-login-forget:hover {
  background: #f0f0f0;
  color: #666;
}

.remember-login {
  display: flex;
  align-items: center;
  gap: 6px;
  margin: 2px 0 4px;
  font-size: 12px;
  color: #666;
  cursor: pointer;
}
</style>
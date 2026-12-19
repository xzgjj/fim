<script setup lang="ts">
import { ElDialog, ElMessage, ElMessageBox } from "element-plus";
import { computed, ref, watch } from "vue";
import { useRouter } from "vue-router";

import { authApi } from "@/api/auth";
import { clearAvatarCache } from "@/avatar/avatarCache";
import BaseIcon from "@/components/BaseIcon.vue";
import UserAvatar from "@/components/UserAvatar.vue";
import WxSwitch from "@/components/WxSwitch.vue";
import { setUiScaleMode } from "@/composables/uiScale";
import { runtime } from "@/config/runtime";
import { useI18n } from "@/i18n";
import { ensureSaveDirectory, FileManagerError, openSaveDirectory, pickSaveDirectory } from "@/media/fileStorage";
import { getRealtimeClient, hasRealtimeClient } from "@/realtime/instance";
import { describeDevice, useAuthStore } from "@/stores/auth";
import { useConnectionStore } from "@/stores/connection";
import { useContactStore } from "@/stores/contact";
import { useConversationStore } from "@/stores/conversation";
import { useGroupStore } from "@/stores/group";
import { useMessageStore } from "@/stores/message";
import { defaultPreferences, parsePreferences, prefsStorageKey, usePreferencesStore } from "@/stores/preferences";
import type { SessionDTO } from "@/types";
import { errorMessage } from "@/utils/error";

const props = defineProps<{ modelValue: boolean }>();
const emit = defineEmits<{ (e: "update:modelValue", value: boolean): void }>();

const auth = useAuthStore();
const prefs = usePreferencesStore();
const conversation = useConversationStore();
const messageStore = useMessageStore();
const contact = useContactStore();
const groupStore = useGroupStore();
const connection = useConnectionStore();
const router = useRouter();
const { locale, localeOptions, setLocale, t } = useI18n();

type SectionKey = "account" | "notify" | "general" | "files" | "backup" | "storage" | "message";

const sections = computed<Array<{ key: SectionKey; label: string; icon: string }>>(() => [
  { key: "account", label: t("账号设置"), icon: "user" },
  { key: "notify", label: t("消息通知"), icon: "bell" },
  { key: "general", label: t("通用设置"), icon: "monitor" },
  { key: "files", label: t("文件管理"), icon: "folder" },
  { key: "backup", label: t("备份与恢复"), icon: "backup" },
  { key: "storage", label: t("存储空间"), icon: "database" },
  { key: "message", label: t("消息设置"), icon: "message" }
]);

function onLocaleChange(event: Event): void {
  setLocale((event.target as HTMLSelectElement).value);
}

const active = ref<SectionKey>("account");
const sessions = ref<SessionDTO[]>([]);
const sessionsLoading = ref(false);
const sessionsExpanded = ref(false);
const SESSION_DISPLAY_LIMIT = 5;
const visibleSessions = computed(() =>
  sessionsExpanded.value ? sessions.value : sessions.value.slice(0, SESSION_DISPLAY_LIMIT)
);
const hiddenSessionCount = computed(() => Math.max(0, sessions.value.length - SESSION_DISPLAY_LIMIT));
const importInput = ref<HTMLInputElement | null>(null);

const visible = computed({
  get: () => props.modelValue,
  set: (value: boolean) => emit("update:modelValue", value)
});

const me = computed(() => auth.user);
const displayName = computed(() => me.value?.nickname || me.value?.account || t("我"));
const mutedConversations = computed(() =>
  conversation.list.filter((conv) => prefs.isMuted(conv.id))
);
const savePathLabel = computed(() => prefs.prefs.files.savePath || t("浏览器默认下载目录"));
const autoDownloadLimitMb = computed(() => Math.round(runtime.file.autoDownloadMaxSize / 1024 / 1024));

watch(visible, (open) => {
  if (!open) return;
  active.value = "account";
  prefs.bindAccount(auth.userId);
  void loadSessions();
});

watch(active, (section) => {
  if (section !== "files") return;
  void ensureSaveDirectory().then((handle) => {
    if (handle?.name) {
      if (prefs.prefs.files.savePath !== handle.name) prefs.setFiles({ savePath: handle.name });
    } else if (prefs.prefs.files.savePath) {
      // The stored directory handle is per-browser; clear a stale label from
      // another browser/profile so downloads fall back to the default folder.
      prefs.setFiles({ savePath: "" });
    }
  });
});

async function changeSavePath(): Promise<void> {
  try {
    const name = await pickSaveDirectory();
    if (!name) return;
    prefs.setFiles({ savePath: name });
    ElMessage.success(t("默认保存位置已设置为「{name}」", { name }));
  } catch (err) {
    ElMessage.warning(err instanceof FileManagerError ? t(err.message) : t("选择保存文件夹失败，请重试"));
  }
}

async function openSaveFolder(): Promise<void> {
  try {
    const name = await openSaveDirectory();
    if (!name) {
      ElMessage.warning(t("请先点击「更改」选择并授权保存文件夹"));
      return;
    }
    ElMessage.success(t("当前保存文件夹：{name}", { name }));
  } catch (err) {
    ElMessage.warning(err instanceof FileManagerError ? t(err.message) : t("无法打开保存文件夹，请重新授权"));
  }
}

function displaySessionName(session: SessionDTO): string {
  const name = (session.deviceName || "").trim();
  return name.includes("Mozilla/") ? describeDevice(name) : name;
}

function sessionKey(session: SessionDTO): string {
  const name = displaySessionName(session).toLowerCase().replace(/\s+/g, " ");
  return name ? `name:${name}` : `id:${session.deviceId}`;
}

function dedupeSessions(items: SessionDTO[]): SessionDTO[] {
  const indexByKey = new Map<string, number>();
  const result: SessionDTO[] = [];
  for (const item of items) {
    const key = sessionKey(item);
    const existingIndex = indexByKey.get(key);
    if (existingIndex === undefined) {
      indexByKey.set(key, result.length);
      result.push({ ...item, deviceName: displaySessionName(item) });
    } else if (item.current && !result[existingIndex]?.current) {
      result[existingIndex] = {
        ...item,
        deviceName: result[existingIndex]?.deviceName || displaySessionName(item)
      };
    }
  }
  return result;
}

async function loadSessions(): Promise<void> {
  if (!auth.isAuthenticated) return;
  sessionsLoading.value = true;
  try {
    const resp = await authApi.listSessions();
    sessions.value = dedupeSessions(resp.items ?? []);
    sessionsExpanded.value = false;
  } catch (err) {
    console.warn("load sessions failed", err);
  } finally {
    sessionsLoading.value = false;
  }
}

function formatTime(ms: number): string {
  if (!ms) return "—";
  const date = new Date(ms);
  return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}-${String(date.getDate()).padStart(2, "0")} ${String(
    date.getHours()
  ).padStart(2, "0")}:${String(date.getMinutes()).padStart(2, "0")}`;
}

async function kickSession(session: SessionDTO): Promise<void> {
  try {
    await ElMessageBox.confirm(t("确定退出「{name}」的登录？", { name: session.deviceName || session.deviceId }), t("退出登录"), {
      type: "warning"
    });
  } catch {
    return;
  }
  try {
    await authApi.kickSession(session.deviceId);
    sessions.value = sessions.value.filter((item) => item.deviceId !== session.deviceId);
    ElMessage.success(t("已退出该设备"));
  } catch (err) {
    ElMessage.error(errorMessage(-1, err instanceof Error ? err.message : ""));
  }
}

/** 切换账号后整页重载：实时连接、内存仓库与路由状态都按新账号重建。 */
function reloadPage(): void {
  const win = globalThis.window;
  if (win?.location && typeof win.location.reload === "function") {
    win.location.reload();
  }
}

function switchAccount(userId: number): void {
  if (userId === auth.userId) return;
  if (!auth.switchAccount(userId)) {
    ElMessage.error(t("该账号登录状态已失效，请重新登录"));
    return;
  }
  if (hasRealtimeClient()) getRealtimeClient().disconnect();
  resetDomainState();
  reloadPage();
}

function resetDomainState(): void {
  messageStore.reset();
  conversation.$reset();
  contact.resetData();
  groupStore.resetData();
  connection.reset();
  clearAvatarCache();
}

async function logout(): Promise<void> {
  try {
    await ElMessageBox.confirm(t("退出当前账号？"), t("退出登录"), { type: "warning" });
  } catch {
    return;
  }
  visible.value = false;
  if (hasRealtimeClient()) getRealtimeClient().disconnect();
  const nextAccount = await auth.logout();
  resetDomainState();
  if (nextAccount > 0) {
    reloadPage();
    return;
  }
  await router.push({ name: "login" });
}

function addAccount(): void {
  visible.value = false;
  void router.push({ name: "login", query: { add: "1" } });
}

function setScale(value: string): void {
  const mode = value === "auto" ? "auto" : Number(value);
  prefs.setUiScale(mode);
  setUiScaleMode(mode);
}

async function toggleDesktopNotify(next: boolean): Promise<void> {
  if (!next) {
    prefs.setNotify({ desktop: false });
    return;
  }
  const notification = globalThis.Notification;
  if (!notification || typeof notification.requestPermission !== "function") {
    ElMessage.warning(t("当前环境不支持桌面通知"));
    return;
  }
  const permission = await notification.requestPermission();
  if (permission !== "granted") {
    ElMessage.warning(t("浏览器未授权通知，请在地址栏权限中开启"));
    return;
  }
  prefs.setNotify({ desktop: true });
}

function goFiles(): void {
  visible.value = false;
  void router.push({ name: "files" });
}

function clearAvatar(): void {
  clearAvatarCache();
  ElMessage.success(t("头像缓存已清理，重新打开资料会自动刷新"));
}

function cacheBytes(): { prefs: number; accounts: number; other: number; total: number } {
  let prefsBytes = 0;
  let accountsBytes = 0;
  let otherBytes = 0;
  const storage = globalThis.localStorage;
  if (!storage) return { prefs: 0, accounts: 0, other: 0, total: 0 };
  for (let i = 0; i < storage.length; i += 1) {
    const key = storage.key(i);
    if (!key) continue;
    const value = storage.getItem(key) ?? "";
    const size = (key.length + value.length) * 2;
    if (key.startsWith("fim.prefs.")) prefsBytes += size;
    else if (key === "fim.accounts" || key === "fim.session") accountsBytes += size;
    else otherBytes += size;
  }
  return { prefs: prefsBytes, accounts: accountsBytes, other: otherBytes, total: prefsBytes + accountsBytes + otherBytes };
}

function kb(value: number): string {
  if (value <= 0) return "0 KB";
  if (value < 1024 * 1024) return `${Math.max(1, Math.round(value / 1024))} KB`;
  return `${(value / 1024 / 1024).toFixed(1)} MB`;
}

const storageStats = computed(() => {
  // 依赖 localStorage 的读写触发点：打开设置页或清理缓存后重新计算。
  void active.value;
  void prefs.prefs;
  return cacheBytes();
});

const storageSegments = computed(() => {
  const stats = storageStats.value;
  const total = Math.max(1, stats.total);
  return [
    { key: "prefs", label: t("本机偏好"), color: "#07c160", size: stats.prefs, ratio: (stats.prefs / total) * 100 },
    { key: "accounts", label: t("账号信息"), color: "#4a7dff", size: stats.accounts, ratio: (stats.accounts / total) * 100 },
    { key: "other", label: t("其他缓存"), color: "#f0b429", size: stats.other, ratio: (stats.other / total) * 100 }
  ];
});

const localMessageCount = computed(() =>
  Object.values(messageStore.buckets).reduce((sum, bucket) => sum + (bucket?.byId.size ?? 0), 0)
);

async function clearLocalCache(): Promise<void> {
  try {
    await ElMessageBox.confirm(t("清理后本机偏好会恢复默认，账号登录状态保留。继续？"), t("清理本机缓存"), {
      type: "warning"
    });
  } catch {
    return;
  }
  try {
    globalThis.localStorage?.removeItem(prefsStorageKey(auth.userId));
  } catch {
    // 存储不可用时忽略。
  }
  prefs.prefs = defaultPreferences();
  prefs.persist();
  setUiScaleMode(prefs.prefs.uiScale);
  clearAvatarCache();
  ElMessage.success(t("本机缓存已清理"));
}

function exportSettings(): void {
  const payload = {
    version: 1,
    exportedAt: new Date().toISOString(),
    prefs: prefs.prefs
  };
  const blob = new Blob([JSON.stringify(payload, null, 2)], { type: "application/json" });
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = `fim-settings-${auth.userId || "guest"}.json`;
  link.click();
  URL.revokeObjectURL(url);
  ElMessage.success(t("本机设置已导出"));
}

async function onImportChange(event: Event): Promise<void> {
  const input = event.target as HTMLInputElement | null;
  const file = input?.files?.[0];
  if (input) input.value = "";
  if (!file) return;
  try {
    const text = await file.text();
    const parsed = parsePreferences(text.includes('"prefs"') ? JSON.stringify((JSON.parse(text) as { prefs?: unknown }).prefs ?? {}) : text);
    prefs.prefs = parsed;
    prefs.persist();
    setUiScaleMode(parsed.uiScale);
    ElMessage.success(t("设置已恢复"));
  } catch {
    ElMessage.error(t("文件格式不正确，无法恢复"));
  }
}

function unmute(conversationId: number): void {
  prefs.toggleMute(conversationId, false);
}

function titleOf(conversationId: number): string {
  const conv = conversation.list.find((item) => item.id === conversationId);
  if (!conv) return t("会话 {id}", { id: conversationId });
  return conversation.titleOf(conv);
}
</script>

<template>
  <ElDialog
    v-model="visible"
    class="settings-dialog"
    width="820px"
    :show-close="false"
    data-testid="settings-dialog"
  >
    <div class="settings-window">
      <nav class="settings-nav" data-testid="settings-nav">
        <div class="settings-nav-title">{{ $t("设置") }}</div>
        <button
          v-for="item in sections"
          :key="item.key"
          type="button"
          :class="{ active: active === item.key }"
          :data-testid="`settings-nav-${item.key}`"
          @click="active = item.key"
        >
          <BaseIcon :name="item.icon" :size="16" />
          {{ item.label }}
        </button>
        <button type="button" class="rail-close" :aria-label="$t('关闭设置')" data-testid="settings-close" @click="visible = false">
          <BaseIcon name="close" :size="14" />
        </button>
      </nav>

      <div class="settings-content" data-testid="settings-content">
        <template v-if="active === 'account'">
          <h3>{{ $t("账号设置") }}</h3>
          <p class="settings-sub">{{ $t("登录状态与设备管理，多账号可在此切换。") }}</p>
          <div class="settings-card">
            <div class="settings-account-head">
              <UserAvatar :user-id="me?.userId" :avatar-file-id="me?.avatarFileId" :name="displayName" :size="56" />
              <div class="account-meta">
                <strong data-testid="settings-account-name">{{ displayName }}</strong>
                <span>{{ $t("账号") }}：{{ me?.account || "—" }}</span>
              </div>
            </div>
          </div>

          <div class="settings-card">
            <div class="setting-label"><strong>{{ $t("已登录设备") }}</strong><small>{{ $t("同一账号的多端登录会话，可单独退出。") }}</small></div>
            <div class="settings-account-list" data-testid="settings-sessions">
              <div v-for="session in visibleSessions" :key="session.deviceId" class="account-item">
                <BaseIcon name="monitor" :size="18" />
                <div class="account-name">
                  <strong>{{ displaySessionName(session) || session.deviceId }}</strong>
                  <span>{{ session.ip || $t("未知 IP") }} · {{ $t("最近活跃") }} {{ formatTime(session.lastActiveAt) }}</span>
                </div>
                <span v-if="session.current" class="current-tag">{{ $t("当前设备") }}</span>
                <button v-else type="button" class="ghost-button compact" @click="kickSession(session)">{{ $t("退出") }}</button>
              </div>
              <button
                v-if="hiddenSessionCount > 0"
                type="button"
                class="ghost-button compact sessions-toggle"
                data-testid="sessions-toggle"
                @click="sessionsExpanded = !sessionsExpanded"
              >
                {{
                  sessionsExpanded
                    ? $t("收起")
                    : $t("展开其余 {n} 台设备", { n: hiddenSessionCount })
                }}
              </button>
              <div v-if="!sessionsLoading && sessions.length === 0" class="settings-note">{{ $t("暂无其它登录设备") }}</div>
            </div>
          </div>

          <div class="settings-card">
            <div class="setting-label"><strong>{{ $t("切换账号") }}</strong><small>{{ $t("账号数据按 userId 隔离保存，切换后自动加载对应记录。") }}</small></div>
            <div class="settings-account-list" data-testid="settings-accounts">
              <div
                v-for="account in auth.accounts"
                :key="account.userId"
                class="account-item"
                :class="{ current: account.userId === auth.userId }"
              >
                <UserAvatar
                  :user-id="account.userId"
                  :avatar-file-id="account.user?.avatarFileId"
                  :name="account.user?.nickname || account.account"
                  :size="32"
                />
                <div class="account-name">
                  <strong>{{ account.user?.nickname || account.account }}</strong>
                  <span>{{ account.account }}</span>
                </div>
                <button
                  v-if="account.userId !== auth.userId"
                  type="button"
                  class="ghost-button compact"
                  data-testid="switch-account"
                  @click="switchAccount(account.userId)"
                >
                  {{ $t("切换") }}
                </button>
                <span v-else class="current-tag">{{ $t("使用中") }}</span>
              </div>
            </div>
            <div class="settings-actions">
              <button type="button" class="ghost-button" data-testid="add-account" @click="addAccount">
                <BaseIcon name="plus" :size="14" />
                {{ $t("添加账号") }}
              </button>
              <button type="button" class="danger-link" data-testid="settings-logout" @click="logout">{{ $t("退出登录") }}</button>
            </div>
          </div>
        </template>

        <template v-else-if="active === 'notify'">
          <h3>{{ $t("消息通知") }}</h3>
          <p class="settings-sub">{{ $t("控制新消息在系统中的提醒方式。") }}</p>
          <div class="settings-card">
            <div class="setting-row">
              <div class="setting-label"><strong>{{ $t("桌面通知") }}</strong><small>{{ $t("需要浏览器授权，窗口最小化时也能收到提醒。") }}</small></div>
              <WxSwitch
                :model-value="prefs.prefs.notify.desktop"
                :aria-label="$t('桌面通知')"
                data-testid="switch-desktop-notify"
                @update:model-value="toggleDesktopNotify"
              />
            </div>
            <div class="setting-row">
              <div class="setting-label"><strong>{{ $t("新消息提示音") }}</strong><small>{{ $t("收到消息时播放提示音。") }}</small></div>
              <WxSwitch
                :model-value="prefs.prefs.notify.sound"
                :aria-label="$t('新消息提示音')"
                data-testid="switch-notify-sound"
                @update:model-value="(v: boolean) => prefs.setNotify({ sound: v })"
              />
            </div>
            <div class="setting-row">
              <div class="setting-label"><strong>{{ $t("通知显示消息详情") }}</strong><small>{{ $t("关闭后通知只显示“你收到一条新消息”。") }}</small></div>
              <WxSwitch
                :model-value="prefs.prefs.notify.preview"
                :aria-label="$t('通知显示消息详情')"
                data-testid="switch-notify-preview"
                @update:model-value="(v: boolean) => prefs.setNotify({ preview: v })"
              />
            </div>
          </div>
          <p class="settings-note">{{ $t("免打扰的会话不会弹出提醒，可在「消息设置」中统一管理。") }}</p>
        </template>

        <template v-else-if="active === 'general'">
          <h3>{{ $t("通用设置") }}</h3>
          <p class="settings-sub">{{ $t("界面比例与显示偏好，按账号分别保存。") }}</p>
          <div class="settings-card">
            <div class="setting-row">
              <div class="setting-label"><strong>{{ $t("界面缩放") }}</strong><small>{{ $t("自适应会按窗口大小等比缩放，保持字号与间距比例。") }}</small></div>
              <select
                class="setting-select"
                :value="String(prefs.prefs.uiScale)"
                data-testid="select-ui-scale"
                @change="setScale(($event.target as HTMLSelectElement).value)"
              >
                <option value="auto">{{ $t("跟随窗口") }}</option>
                <option value="1">100%</option>
                <option value="1.1">110%</option>
                <option value="1.25">125%</option>
              </select>
            </div>
            <div class="setting-row">
              <div class="setting-label"><strong>{{ $t("群聊显示成员昵称") }}</strong><small>{{ $t("关闭后群消息只保留头像。") }}</small></div>
              <WxSwitch
                :model-value="prefs.prefs.showSenderName"
                :aria-label="$t('群聊显示成员昵称')"
                data-testid="switch-show-sender"
                @update:model-value="prefs.setShowSenderName"
              />
            </div>
            <div class="setting-row">
              <div class="setting-label"><strong>{{ $t("语言") }}</strong><small>{{ $t("界面显示语言，切换后立即全局生效，默认简体中文。") }}</small></div>
              <select
                class="setting-select"
                :value="locale"
                data-testid="settings-language-select"
                :aria-label="$t('语言')"
                @change="onLocaleChange"
              >
                <option v-for="item in localeOptions()" :key="item.code" :value="item.code">{{ item.label }}</option>
              </select>
            </div>
          </div>
        </template>

        <template v-else-if="active === 'files'">
          <h3>{{ $t("文件管理") }}</h3>
          <p class="settings-sub">{{ $t("聊天文件的自动下载、打开方式和默认保存位置。") }}</p>
          <div class="settings-card">
            <div class="setting-label"><strong>{{ $t("文件设置") }}</strong><small>{{ $t("与微信桌面端一致，按账号保存。") }}</small></div>
            <div class="setting-row">
              <div class="setting-label">
                <strong>{{ $t("开启文件自动下载（{size}MB 以内）", { size: autoDownloadLimitMb }) }}</strong>
                <small>{{ $t("收到不超过 {size}MB 的文件时自动保存到默认保存位置；需先授权一个保存文件夹。", { size: autoDownloadLimitMb }) }}</small>
              </div>
              <WxSwitch
                :model-value="prefs.prefs.files.autoDownload"
                :aria-label="$t('开启文件自动下载')"
                data-testid="switch-auto-download"
                @update:model-value="(v: boolean) => prefs.setFiles({ autoDownload: v })"
              />
            </div>
            <div class="setting-row">
              <div class="setting-label">
                <strong>{{ $t("以只读方式打开聊天中的文件") }}</strong>
                <small>{{ $t("聊天中的文件仅以只读预览或另存副本打开，不支持在线编辑，也不会回写服务器；该偏好随账号保存。") }}</small>
              </div>
              <WxSwitch
                :model-value="prefs.prefs.files.openReadonly"
                :aria-label="$t('以只读方式打开聊天中的文件')"
                data-testid="switch-open-readonly"
                @update:model-value="(v: boolean) => prefs.setFiles({ openReadonly: v })"
              />
            </div>
          </div>
          <div class="settings-card">
            <div class="setting-label"><strong>{{ $t("文件管理") }}</strong><small>{{ $t("默认保存位置") }}</small></div>
            <div class="setting-row">
              <div class="setting-label">
                <strong data-testid="save-path-label">{{ savePathLabel }}</strong>
                <small>{{ $t("下载的文件与自动保存的文件会写入该文件夹；未授权时回退到浏览器下载目录。") }}</small>
              </div>
              <div class="settings-inline-actions">
                <button type="button" class="ghost-button compact" data-testid="change-save-path" @click="changeSavePath">{{ $t("更改") }}</button>
                <button type="button" class="ghost-button compact" data-testid="open-save-folder" @click="openSaveFolder">{{ $t("打开文件夹") }}</button>
              </div>
            </div>
          </div>
          <div class="settings-card">
            <div class="setting-row">
              <div class="setting-label"><strong>{{ $t("聊天文件") }}</strong><small>{{ $t("按会话与时间查看所有图片、视频与文件。") }}</small></div>
              <button type="button" class="ghost-button compact" data-testid="open-chat-files" @click="goFiles">{{ $t("打开") }}</button>
            </div>
            <div class="setting-row">
              <div class="setting-label"><strong>{{ $t("头像缓存") }}</strong><small>{{ $t("头像使用短期签名地址，清理后会自动重新获取。") }}</small></div>
              <button type="button" class="ghost-button compact" data-testid="clear-avatar-cache" @click="clearAvatar">{{ $t("清理") }}</button>
            </div>
          </div>
          <p class="settings-note">{{ $t("文件按原类型、原内容下载；单个文件上限 100MB，视频上限 500MB，单次最多发送 20 个文件。未选择保存文件夹时由浏览器下载接管；选择后需授权浏览器写入该文件夹。") }}</p>
        </template>

        <template v-else-if="active === 'backup'">
          <h3>{{ $t("备份与恢复") }}</h3>
          <p class="settings-sub">{{ $t("聊天记录保存在服务端，这里备份的是本机设置与显示偏好。") }}</p>
          <div class="settings-card">
            <div class="setting-row">
              <div class="setting-label"><strong>{{ $t("导出本机设置") }}</strong><small>{{ $t("生成 JSON 文件，包含缩放、通知、免打扰与备注。") }}</small></div>
              <button type="button" class="ghost-button compact" data-testid="export-settings" @click="exportSettings">{{ $t("导出") }}</button>
            </div>
            <div class="setting-row">
              <div class="setting-label"><strong>{{ $t("从文件恢复") }}</strong><small>{{ $t("导入此前导出的 JSON，覆盖当前账号的本机偏好。") }}</small></div>
              <button type="button" class="ghost-button compact" data-testid="import-settings" @click="importInput?.click()">{{ $t("导入") }}</button>
              <input ref="importInput" class="hidden-input" type="file" accept="application/json" data-testid="import-input" @change="onImportChange" />
            </div>
          </div>
          <p class="settings-note">{{ $t("换设备登录后，会话与消息会自动同步；本机偏好不会跨设备同步。") }}</p>
        </template>

        <template v-else-if="active === 'storage'">
          <h3>{{ $t("存储空间") }}</h3>
          <p class="settings-sub">{{ $t("本机缓存的估算占用，聊天记录本体保存在服务端。") }}</p>
          <div class="settings-card">
            <div class="setting-label">
              <strong>{{ $t("本机缓存 {size}", { size: kb(storageStats.total) }) }}</strong>
              <small>{{ $t("当前会话消息 {count} 条", { count: localMessageCount }) }}</small>
            </div>
            <div class="storage-bar">
              <span
                v-for="seg in storageSegments"
                :key="seg.key"
                class="seg"
                :style="{ width: `${Math.max(seg.ratio, seg.size > 0 ? 2 : 0)}%`, background: seg.color }"
              />
            </div>
            <div class="storage-legend">
              <span v-for="seg in storageSegments" :key="seg.key">
                <i :style="{ background: seg.color }" />{{ seg.label }} {{ kb(seg.size) }}
              </span>
            </div>
            <div class="settings-actions">
              <button type="button" class="ghost-button" data-testid="clear-local-cache" @click="clearLocalCache">{{ $t("清理本机缓存") }}</button>
              <button type="button" class="ghost-button" @click="clearAvatar">{{ $t("清理头像缓存") }}</button>
            </div>
          </div>
        </template>

        <template v-else-if="active === 'message'">
          <h3>{{ $t("消息设置") }}</h3>
          <p class="settings-sub">{{ $t("免打扰会话与本机消息缓存。") }}</p>
          <div class="settings-card">
            <div class="setting-label"><strong>{{ $t("免打扰会话") }}</strong><small>{{ $t("共 {count} 个，不弹出提醒但保留未读计数。", { count: mutedConversations.length }) }}</small></div>
            <div class="settings-account-list">
              <div v-for="conv in mutedConversations" :key="conv.id" class="account-item">
                <BaseIcon name="bell" :size="16" />
                <div class="account-name"><strong>{{ titleOf(conv.id) }}</strong><span>{{ $t("消息免打扰") }}</span></div>
                <button type="button" class="ghost-button compact" @click="unmute(conv.id)">{{ $t("取消") }}</button>
              </div>
              <div v-if="mutedConversations.length === 0" class="settings-note">{{ $t("暂无免打扰会话") }}</div>
            </div>
          </div>
          <div class="settings-card">
            <div class="setting-row">
              <div class="setting-label"><strong>{{ $t("清空本机消息缓存") }}</strong><small>{{ $t("只清空当前页面缓存，重新进入会话会从服务端重新拉取。") }}</small></div>
              <button type="button" class="ghost-button compact" data-testid="clear-message-cache" @click="messageStore.reset()">{{ $t("清空") }}</button>
            </div>
          </div>
        </template>
      </div>
    </div>
  </ElDialog>
</template>

<style scoped>
.rail-close {
  margin-top: auto;
  align-self: flex-start;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: #999;
}

.rail-close:hover {
  background: #ececec;
  color: #333;
}

.current-tag {
  font-size: 11px;
  color: var(--accent);
  border: 1px solid rgba(7, 193, 96, 0.4);
  border-radius: 10px;
  padding: 1px 8px;
}
</style>
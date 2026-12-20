import { createPinia } from "pinia";
import { watch } from "vue";
import { createApp } from "vue";
import "element-plus/dist/index.css";

import { $t } from "@/i18n/locales";
import App from "./App.vue";
import { configureHttpHooks } from "./api/http";
import { installUiScale } from "./composables/uiScale";
import { initRuntime } from "./config/runtime";
import { RealtimeClient } from "./realtime/RealtimeClient";
import { setRealtimeClient } from "./realtime/instance";
import { router } from "./router";
import { useAdminStore } from "./stores/admin";
import { useAuthStore } from "./stores/auth";
import { useConnectionStore } from "./stores/connection";
import { useContactStore } from "./stores/contact";
import { useConversationStore } from "./stores/conversation";
import { useGroupStore } from "./stores/group";
import { useMessageStore } from "./stores/message";
import { usePreferencesStore } from "./stores/preferences";
import "./styles.css";
import "./styles/wechat.css";

async function bootstrap(): Promise<void> {
  await initRuntime();
  const app = createApp(App);
  app.config.globalProperties.$t = $t;
  const pinia = createPinia();
  app.use(pinia);

  const auth = useAuthStore(pinia);
  const admin = useAdminStore(pinia);
  const connection = useConnectionStore(pinia);
  const conversationStore = useConversationStore(pinia);
  const messageStore = useMessageStore(pinia);
  const contactStore = useContactStore(pinia);
  const groupStore = useGroupStore(pinia);
  const preferences = usePreferencesStore(pinia);
  // 登录/切换账号后把偏好重新绑定到当前账号，避免备注等账号级偏误写到 guest 键。
  watch(
    () => auth.userId,
    (userId) => {
      preferences.bindAccount(userId);
      installUiScale(preferences.prefs.uiScale);
    },
    { immediate: true }
  );

  const clearSessionState = (): void => {
    messageStore.reset();
    conversationStore.$reset();
    contactStore.resetData();
    groupStore.resetData();
  };

  let realtime: RealtimeClient | undefined;
  configureHttpHooks({
    getAccessToken: () => auth.accessToken || undefined,
    getDeviceId: () => auth.deviceId,
    refresh: () => auth.refreshSession(),
    onSessionExpired: () => {
      auth.clearSession();
      connection.setAuthLost(true);
      realtime?.disconnect();
      clearSessionState();
      void router.push({ name: "login" });
    },
    onAdminAuthExpired: () => {
      admin.logout();
      void router.replace({ name: "admin-login" });
    }
  });

  realtime = new RealtimeClient({
    ticket: () => auth.wsTicket(),
    refresh: () => auth.refreshSession(),
    logger: console,
    onFrame: (frame) => messageStore.handleFrame(frame),
    onState: (state) => connection.setState(state),
    onOpen: () => {
      void messageStore.resyncAll().catch((err: unknown) => console.warn("resync failed", err));
    },
    onKicked: (_reason, message) => {
      connection.setKicked(_reason, message);
      auth.clearSession();
      clearSessionState();
      void router.push({ name: "login" });
    },
    onAuthLost: () => {
      auth.clearSession();
      connection.setAuthLost(true);
      clearSessionState();
      void router.push({ name: "login" });
    }
  });
  setRealtimeClient(realtime);
  contactStore.bindRealtime(realtime);
  groupStore.bindRealtime(realtime);

  app.use(router);
  app.mount("#app");
}

void bootstrap();
import { createPinia } from "pinia";
import { createApp } from "vue";
import "element-plus/dist/index.css";

import App from "./App.vue";
import { configureHttpHooks } from "./api/http";
import { initRuntime } from "./config/runtime";
import { RealtimeClient } from "./realtime/RealtimeClient";
import { setRealtimeClient } from "./realtime/instance";
import { router } from "./router";
import { useAuthStore } from "./stores/auth";
import { useConnectionStore } from "./stores/connection";
import { useConversationStore } from "./stores/conversation";
import { useMessageStore } from "./stores/message";
import "./styles.css";

async function bootstrap(): Promise<void> {
  await initRuntime();
  const app = createApp(App);
  const pinia = createPinia();
  app.use(pinia);

  const auth = useAuthStore(pinia);
  const connection = useConnectionStore(pinia);
  const conversationStore = useConversationStore(pinia);
  const messageStore = useMessageStore(pinia);

  let realtime: RealtimeClient | undefined;
  configureHttpHooks({
    getAccessToken: () => auth.accessToken || undefined,
    getDeviceId: () => auth.deviceId,
    refresh: () => auth.refreshSession(),
    onSessionExpired: () => {
      auth.clearSession();
      connection.setAuthLost(true);
      realtime?.disconnect();
      messageStore.reset();
      conversationStore.$reset();
      void router.push({ name: "login" });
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
      messageStore.reset();
      conversationStore.$reset();
      void router.push({ name: "login" });
    },
    onAuthLost: () => {
      auth.clearSession();
      connection.setAuthLost(true);
      messageStore.reset();
      conversationStore.$reset();
      void router.push({ name: "login" });
    }
  });
  setRealtimeClient(realtime);

  app.use(router);
  app.mount("#app");
}

void bootstrap();
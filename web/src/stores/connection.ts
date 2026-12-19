import { defineStore } from "pinia";

import type { ConnectionState } from "@/realtime/RealtimeClient";
import { t } from "@/i18n/locales";

export const useConnectionStore = defineStore("connection", {
  state: () => ({
    state: "idle" as ConnectionState,
    kickedReason: "",
    kickedMessage: "",
    authLost: false
  }),
  getters: {
    connected: (state): boolean => state.state === "open",
    statusLabel: (state): string => {
      switch (state.state) {
        case "connecting":
          return t("连接中");
        case "open":
          return t("已连接");
        case "reconnecting":
          return t("重连中");
        case "kicked":
          return t("被踢下线");
        case "closed":
          return t("已断开");
        default:
          return t("未连接");
      }
    }
  },
  actions: {
    setState(next: ConnectionState): void {
      this.state = next;
    },
    setKicked(reason: string, message: string): void {
      this.state = "kicked";
      this.kickedReason = reason;
      this.kickedMessage = message;
    },
    setAuthLost(lost: boolean): void {
      this.authLost = lost;
    },
    reset(): void {
      this.state = "idle";
      this.kickedReason = "";
      this.kickedMessage = "";
      this.authLost = false;
    }
  }
});
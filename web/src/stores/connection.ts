import { defineStore } from "pinia";

import type { ConnectionState } from "@/realtime/RealtimeClient";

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
          return "连接中";
        case "open":
          return "已连接";
        case "reconnecting":
          return "重连中";
        case "kicked":
          return "被踢下线";
        case "closed":
          return "已断开";
        default:
          return "未连接";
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
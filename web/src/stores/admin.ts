import { defineStore } from "pinia";

import { adminChangePassword, adminLogin, setAdminToken, type AdminProfile, type AdminSession } from "@/api/admin";

const STORAGE_KEY = "fim.admin.session";

interface StoredSession {
  token: string;
  admin: AdminProfile;
  expiresAt: number;
}

function load(): StoredSession | undefined {
  try {
    const raw = globalThis.localStorage?.getItem(STORAGE_KEY);
    if (!raw) return undefined;
    const parsed = JSON.parse(raw) as StoredSession;
    if (!parsed.token || parsed.expiresAt <= Date.now()) return undefined;
    return parsed;
  } catch {
    return undefined;
  }
}

export const useAdminStore = defineStore("admin", {
  state: () => {
    const saved = load();
    setAdminToken(saved?.token ?? "");
    return {
      token: saved?.token ?? "",
      admin: (saved?.admin ?? null) as AdminProfile | null,
      expiresAt: saved?.expiresAt ?? 0
    };
  },
  getters: {
    isAuthenticated: (state): boolean => Boolean(state.token) && state.expiresAt > Date.now(),
    isSuper: (state): boolean => state.admin?.role === "super"
  },
  actions: {
    applySession(session: AdminSession): void {
      this.token = session.token;
      this.admin = session.admin;
      this.expiresAt = Date.now() + session.expiresIn * 1000;
      setAdminToken(session.token);
      try {
        localStorage.setItem(STORAGE_KEY, JSON.stringify({ token: this.token, admin: this.admin, expiresAt: this.expiresAt }));
      } catch {
        // storage is optional
      }
    },
    async login(username: string, password: string): Promise<void> {
      this.applySession(await adminLogin(username, password));
    },
    async changePassword(oldPassword: string, newPassword: string): Promise<void> {
      this.applySession(await adminChangePassword(oldPassword, newPassword));
    },
    logout(): void {
      this.token = "";
      this.admin = null;
      this.expiresAt = 0;
      setAdminToken("");
      try {
        localStorage.removeItem(STORAGE_KEY);
      } catch {
        // storage is optional
      }
    }
  }
});
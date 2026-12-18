import { defineStore } from "pinia";

import { authApi } from "@/api/auth";
import type { LoginResult, RefreshResult, UserDTO, WsTicket } from "@/types";
import { ApiError, ErrorCode } from "@/utils/error";
import { nextId } from "@/utils/ulid";

const SESSION_KEY = "fim.session";
const DEVICE_KEY = "fim.deviceId";

interface StoredSession {
  accessToken: string;
  refreshToken: string;
  user: UserDTO | null;
}

let refreshInflight: Promise<boolean> | undefined;

function readSession(): StoredSession | null {
  try {
    const raw = globalThis.localStorage?.getItem(SESSION_KEY);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as Partial<StoredSession>;
    if (typeof parsed.accessToken !== "string" || typeof parsed.refreshToken !== "string") return null;
    return {
      accessToken: parsed.accessToken,
      refreshToken: parsed.refreshToken,
      user: parsed.user ?? null
    };
  } catch {
    return null;
  }
}

function writeSession(session: StoredSession | null): void {
  try {
    if (!session) {
      globalThis.localStorage?.removeItem(SESSION_KEY);
      return;
    }
    globalThis.localStorage?.setItem(SESSION_KEY, JSON.stringify(session));
  } catch {
    // Storage can be unavailable (private mode); in-memory session still works.
  }
}

function ensureDeviceId(): string {
  try {
    const existing = globalThis.localStorage?.getItem(DEVICE_KEY);
    if (existing) return existing;
    const created = nextId();
    globalThis.localStorage?.setItem(DEVICE_KEY, created);
    return created;
  } catch {
    return nextId();
  }
}

function deviceName(): string {
  return typeof navigator !== "undefined" ? navigator.userAgent || "fim-web" : "fim-web";
}

export const useAuthStore = defineStore("auth", {
  state: () => {
    const stored = readSession();
    return {
      accessToken: stored?.accessToken ?? "",
      refreshToken: stored?.refreshToken ?? "",
      user: stored?.user as UserDTO | null,
      deviceId: ensureDeviceId()
    };
  },
  getters: {
    isAuthenticated: (state): boolean => state.accessToken.length > 0,
    userId: (state): number => state.user?.userId ?? 0
  },
  actions: {
    applyLogin(result: LoginResult): void {
      this.accessToken = result.accessToken;
      this.refreshToken = result.refreshToken;
      if (result.user) this.user = result.user;
      writeSession({ accessToken: this.accessToken, refreshToken: this.refreshToken, user: this.user });
    },
    applyRefresh(result: RefreshResult): void {
      this.accessToken = result.accessToken;
      this.refreshToken = result.refreshToken;
      writeSession({ accessToken: this.accessToken, refreshToken: this.refreshToken, user: this.user });
    },
    setUser(user: UserDTO): void {
      this.user = user;
      writeSession({ accessToken: this.accessToken, refreshToken: this.refreshToken, user: this.user });
    },
    async login(account: string, password: string): Promise<void> {
      const result = await authApi.login(account, password, this.deviceId, deviceName());
      this.applyLogin(result);
    },
    /** Registers a new account and signs it in with the same device id. */
    async register(account: string, password: string, nickname: string): Promise<void> {
      await authApi.register(account, password, nickname, this.deviceId);
      await this.login(account, password);
    },
    async refreshSession(): Promise<boolean> {
      if (!this.refreshToken) return false;
      if (refreshInflight) return refreshInflight;
      refreshInflight = (async () => {
        const refreshToken = this.refreshToken;
        try {
          const result = await authApi.refresh(refreshToken, this.deviceId);
          // A logout or a newer login while refreshing must not be overwritten.
          if (this.refreshToken !== refreshToken) return false;
          this.applyRefresh(result);
          return true;
        } catch (err) {
          if (
            this.refreshToken === refreshToken &&
            err instanceof ApiError &&
            (err.code === ErrorCode.SESSION_REVOKED || err.code === ErrorCode.UNAUTHORIZED)
          ) {
            this.clearSession();
          }
          return false;
        } finally {
          refreshInflight = undefined;
        }
      })();
      return refreshInflight;
    },
    async wsTicket(): Promise<WsTicket> {
      return authApi.wsTicket();
    },
    clearSession(): void {
      this.accessToken = "";
      this.refreshToken = "";
      this.user = null;
      writeSession(null);
    },
    async logout(): Promise<void> {
      try {
        await authApi.logout();
      } catch {
        // Best effort: local session is cleared even when the gateway is unreachable.
      } finally {
        this.clearSession();
      }
    }
  }
});
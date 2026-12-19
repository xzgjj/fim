import { defineStore } from "pinia";

import { authApi } from "@/api/auth";
import type { LoginResult, RefreshResult, UserDTO, WsTicket } from "@/types";
import { ApiError, ErrorCode } from "@/utils/error";
import { nextId } from "@/utils/ulid";

const SESSION_KEY = "fim.session";
const ACCOUNTS_KEY = "fim.accounts";
const ACTIVE_KEY = "fim.activeAccount";
const DEVICE_KEY = "fim.deviceId";

interface StoredSession {
  accessToken: string;
  refreshToken: string;
  user: UserDTO | null;
}

/** 一台设备上已登录过的账号（多账号切换，session 各自独立）。 */
export interface StoredAccount extends StoredSession {
  userId: number;
  account: string;
  addedAt: number;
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

function readAccounts(): StoredAccount[] {
  try {
    const raw = globalThis.localStorage?.getItem(ACCOUNTS_KEY);
    if (!raw) return [];
    const parsed: unknown = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    return parsed.filter((item): item is StoredAccount => {
      if (!item || typeof item !== "object") return false;
      const acc = item as Partial<StoredAccount>;
      return typeof acc.userId === "number" && acc.userId > 0 && typeof acc.accessToken === "string" && typeof acc.refreshToken === "string";
    });
  } catch {
    return [];
  }
}

function writeAccounts(accounts: StoredAccount[]): void {
  try {
    if (accounts.length === 0) {
      globalThis.localStorage?.removeItem(ACCOUNTS_KEY);
      return;
    }
    globalThis.localStorage?.setItem(ACCOUNTS_KEY, JSON.stringify(accounts));
  } catch {
    // 同上：不可写时仅内存态生效。
  }
}

function readActiveId(): number {
  try {
    const raw = globalThis.localStorage?.getItem(ACTIVE_KEY);
    const id = Number(raw);
    return Number.isFinite(id) && id > 0 ? id : 0;
  } catch {
    return 0;
  }
}

function writeActiveId(userId: number): void {
  try {
    if (userId <= 0) globalThis.localStorage?.removeItem(ACTIVE_KEY);
    else globalThis.localStorage?.setItem(ACTIVE_KEY, String(userId));
  } catch {
    // ignore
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

/** 把原始 UA 收敛成稳定的“系统 · 浏览器”设备标签，避免同一浏览器反复显示多条记录。 */
export function describeDevice(userAgent: string): string {
  const ua = userAgent || "";
  const os = /Windows/i.test(ua)
    ? "Windows"
    : /Android/i.test(ua)
      ? "Android"
      : /iPhone|iPad|iPod/i.test(ua)
        ? "iOS"
        : /Mac OS X|Macintosh/i.test(ua)
          ? "macOS"
          : /Linux/i.test(ua)
            ? "Linux"
            : "Web";
  const browser = /Edg\//i.test(ua)
    ? "Edge"
    : /Firefox\//i.test(ua)
      ? "Firefox"
      : /Chrome\/|CriOS\//i.test(ua)
        ? "Chrome"
        : /Safari\//i.test(ua)
          ? "Safari"
          : "Browser";
  return `${os} · ${browser}`;
}

function deviceName(): string {
  return typeof navigator !== "undefined" ? describeDevice(navigator.userAgent || "") : "Web · Browser";
}

function accountFromSession(session: StoredSession): StoredAccount | null {
  const user = session.user;
  if (!user) return null;
  return {
    userId: user.userId,
    account: user.account,
    accessToken: session.accessToken,
    refreshToken: session.refreshToken,
    user,
    addedAt: Date.now()
  };
}

/**
 * 兼容旧版本只存 `fim.session` 的登录态：账号表为空但有 session 时，
 * 用 session 里的用户资料补一条账号记录，用户升级后无需重新登录。
 */
function bootstrapAccounts(session: StoredSession | null): StoredAccount[] {
  const accounts = readAccounts();
  if (accounts.length > 0 || !session) return accounts;
  const seeded = accountFromSession(session);
  if (!seeded) return accounts;
  writeAccounts([seeded]);
  writeActiveId(seeded.userId);
  return [seeded];
}

export const useAuthStore = defineStore("auth", {
  state: () => {
    const stored = readSession();
    const accounts = bootstrapAccounts(stored);
    const activeId = readActiveId();
    return {
      accessToken: stored?.accessToken ?? "",
      refreshToken: stored?.refreshToken ?? "",
      user: stored?.user as UserDTO | null,
      deviceId: ensureDeviceId(),
      accounts,
      activeUserId: activeId || (stored?.user?.userId ?? 0)
    };
  },
  getters: {
    isAuthenticated: (state): boolean => state.accessToken.length > 0,
    userId: (state): number => state.user?.userId ?? 0,
    /** 除当前账号外的其它已登录账号。 */
    otherAccounts: (state): StoredAccount[] =>
      state.accounts.filter((acc) => acc.userId !== (state.user?.userId ?? 0))
  },
  actions: {
    syncActiveAccount(): void {
      const current = this.accounts.find((acc) => acc.userId === this.userId);
      if (!current) return;
      current.accessToken = this.accessToken;
      current.refreshToken = this.refreshToken;
      if (this.user) current.user = this.user;
      writeAccounts(this.accounts);
    },
    applyLogin(result: LoginResult): void {
      this.accessToken = result.accessToken;
      this.refreshToken = result.refreshToken;
      if (result.user) this.user = result.user;
      writeSession({ accessToken: this.accessToken, refreshToken: this.refreshToken, user: this.user });
      this.rememberAccount();
    },
    /** 把当前登录态写入账号表（同一 userId 覆盖，保留首次添加时间）。 */
    rememberAccount(): void {
      if (!this.user) return;
      const user = this.user;
      const existing = this.accounts.find((acc) => acc.userId === user.userId);
      if (existing) {
        existing.account = user.account;
        existing.accessToken = this.accessToken;
        existing.refreshToken = this.refreshToken;
        existing.user = user;
      } else {
        this.accounts.push({
          userId: user.userId,
          account: user.account,
          accessToken: this.accessToken,
          refreshToken: this.refreshToken,
          user,
          addedAt: Date.now()
        });
      }
      this.activeUserId = user.userId;
      writeAccounts(this.accounts);
      writeActiveId(user.userId);
    },
    applyRefresh(result: RefreshResult): void {
      this.accessToken = result.accessToken;
      this.refreshToken = result.refreshToken;
      writeSession({ accessToken: this.accessToken, refreshToken: this.refreshToken, user: this.user });
      this.syncActiveAccount();
    },
    setUser(user: UserDTO): void {
      this.user = user;
      writeSession({ accessToken: this.accessToken, refreshToken: this.refreshToken, user: this.user });
      this.syncActiveAccount();
    },
    /**
     * 切换到已登录的另一个账号；返回是否切换成功。
     * 调用方负责重置各领域 store，并重新加载页面数据。
     */
    switchAccount(userId: number): boolean {
      if (userId === this.userId) return false;
      const target = this.accounts.find((acc) => acc.userId === userId);
      if (!target) return false;
      this.accessToken = target.accessToken;
      this.refreshToken = target.refreshToken;
      this.user = target.user;
      this.activeUserId = target.userId;
      writeSession({ accessToken: this.accessToken, refreshToken: this.refreshToken, user: this.user });
      writeActiveId(target.userId);
      return true;
    },
    /** 从账号列表移除（不调用服务端，用于账号过期或用户手动删除）。 */
    forgetAccount(userId: number): void {
      this.accounts = this.accounts.filter((acc) => acc.userId !== userId);
      writeAccounts(this.accounts);
      if (userId === this.userId) this.clearSession();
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
      const previous = this.activeUserId;
      this.activeUserId = 0;
      writeActiveId(0);
      if (previous > 0) {
        this.accounts = this.accounts.filter((acc) => acc.userId !== previous);
        writeAccounts(this.accounts);
      }
    },
    /**
     * 退出当前账号：先撤销服务端会话，再清理本地记录。
     * 若仍有其它账号，则自动切换到最近添加的那个，避免用户被迫重新登录。
     */
    async logout(): Promise<number> {
      try {
        await authApi.logout();
      } catch {
        // Best effort: local session is cleared even when the gateway is unreachable.
      } finally {
        this.clearSession();
        const next = this.accounts[this.accounts.length - 1];
        if (next && this.switchAccount(next.userId)) return next.userId;
      }
      return 0;
    }
  }
});
import { defineStore } from "pinia";

import { useAuthStore } from "@/stores/auth";
import type { ConversationDTO } from "@/types";
import { conversationRemarkKey, groupRemarkKey, remarkOfConversation, remarkOfUser } from "@/utils/remark";

/**
 * 账号级本地偏好（per-account preferences）。
 *
 * 同一台设备可以登录多个账号（多账号切换），聊天相关的会话级选择
 * （置顶以外的免打扰、备注、清空记录水位）必须跟随账号而不是浏览器，
 * 因此统一存到 `fim.prefs.<userId>`，切换账号时整块替换。
 */

export interface NotifyPreferences {
  /** 桌面通知（Web Notification）。 */
  desktop: boolean;
  /** 新消息提示音。 */
  sound: boolean;
  /** 通知内容是否展示消息摘要。 */
  preview: boolean;
}

export interface FilePreferences {
  /** 收到不超过 200MB 的文件时自动保存到默认保存文件夹。 */
  autoDownload: boolean;
  /** 以只读方式打开聊天中的文件。 */
  openReadonly: boolean;
  /** 用户授权的默认保存文件夹名称；为空表示跟随浏览器下载目录。 */
  savePath: string;
}

export interface Preferences {
  /** 界面缩放："auto" 跟随视口，数字为固定比例（100/110/125）。 */
  uiScale: "auto" | number;
  /** 群聊是否展示成员昵称。 */
  showSenderName: boolean;
  notify: NotifyPreferences;
  /** 消息免打扰的会话 id。 */
  muted: number[];
  /** 已清空的会话消息水位：seq <= 该值的消息在本机不再展示。 */
  cleared: Record<string, number>;
  /** 会话备注（仅自己可见）。 */
  remarks: Record<string, string>;
  /** 取消「保存到通讯录」的群 id（默认全部已保存）。 */
  unsavedGroups: number[];
  files: FilePreferences;
}

const PREF_KEY_PREFIX = "fim.prefs.";
const GUEST_KEY = "guest";

export function defaultPreferences(): Preferences {
  return {
    uiScale: "auto",
    showSenderName: true,
    notify: { desktop: false, sound: true, preview: true },
    muted: [],
    cleared: {},
    remarks: {},
    unsavedGroups: [],
    files: { autoDownload: true, openReadonly: true, savePath: "" }
  };
}

export function prefsStorageKey(userId: number): string {
  return `${PREF_KEY_PREFIX}${userId > 0 ? userId : GUEST_KEY}`;
}

function numberRecord(raw: unknown): Record<string, number> {
  if (!raw || typeof raw !== "object") return {};
  const out: Record<string, number> = {};
  for (const [key, value] of Object.entries(raw as Record<string, unknown>)) {
    if (typeof value === "number" && Number.isFinite(value) && value > 0) out[key] = value;
  }
  return out;
}

function stringRecord(raw: unknown): Record<string, string> {
  if (!raw || typeof raw !== "object") return {};
  const out: Record<string, string> = {};
  for (const [key, value] of Object.entries(raw as Record<string, unknown>)) {
    if (typeof value === "string" && value.trim()) out[key] = value;
  }
  return out;
}

/** 反序列化时逐字段校验，避免旧版本或被手工改坏的缓存把页面打挂。 */
export function parsePreferences(raw: string | null): Preferences {
  const base = defaultPreferences();
  if (!raw) return base;
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return base;
  }
  if (!parsed || typeof parsed !== "object") return base;
  const data = parsed as Record<string, unknown>;
  const scale = data.uiScale;
  if (scale === "auto" || (typeof scale === "number" && Number.isFinite(scale))) {
    base.uiScale = scale === "auto" ? "auto" : Math.min(1.5, Math.max(0.75, scale));
  }
  if (typeof data.showSenderName === "boolean") base.showSenderName = data.showSenderName;
  const notify = data.notify;
  if (notify && typeof notify === "object") {
    const n = notify as Record<string, unknown>;
    if (typeof n.desktop === "boolean") base.notify.desktop = n.desktop;
    if (typeof n.sound === "boolean") base.notify.sound = n.sound;
    if (typeof n.preview === "boolean") base.notify.preview = n.preview;
  }
  if (Array.isArray(data.muted)) {
    base.muted = data.muted.filter((id): id is number => typeof id === "number" && Number.isFinite(id));
  }
  base.cleared = numberRecord(data.cleared);
  base.remarks = stringRecord(data.remarks);
  if (Array.isArray(data.unsavedGroups)) {
    base.unsavedGroups = data.unsavedGroups.filter((id): id is number => typeof id === "number" && Number.isFinite(id));
  }
  const files = data.files;
  if (files && typeof files === "object") {
    const f = files as Record<string, unknown>;
    if (typeof f.autoDownload === "boolean") base.files.autoDownload = f.autoDownload;
    if (typeof f.openReadonly === "boolean") base.files.openReadonly = f.openReadonly;
    if (typeof f.savePath === "string") base.files.savePath = f.savePath.trim();
  }
  return base;
}

export function readPreferences(userId: number): Preferences {
  try {
    return parsePreferences(globalThis.localStorage?.getItem(prefsStorageKey(userId)) ?? null);
  } catch {
    return defaultPreferences();
  }
}

export function writePreferences(userId: number, prefs: Preferences): void {
  try {
    globalThis.localStorage?.setItem(prefsStorageKey(userId), JSON.stringify(prefs));
  } catch {
    // 存储不可用（隐私模式）时仅保留内存态，不影响使用。
  }
}

export const usePreferencesStore = defineStore("preferences", {
  state: () => ({
    ownerId: 0,
    prefs: defaultPreferences() as Preferences
  }),
  getters: {
    isMuted: (state) => (conversationId: number): boolean => state.prefs.muted.includes(conversationId),
    remarkOf: (state) => (conversationId: number): string =>
      state.prefs.remarks[groupRemarkKey(conversationId)] ?? state.prefs.remarks[String(conversationId)] ?? "",
    remarkOfConversation: (state) => (
      conv: Pick<ConversationDTO, "id" | "peer"> | undefined,
      conversationId: number
    ): string => remarkOfConversation(state.prefs, conv, conversationId),
    remarkOfUser: (state) => (userId: number): string => remarkOfUser(state.prefs, userId),
    clearedSeqOf: (state) => (conversationId: number): number => state.prefs.cleared[String(conversationId)] ?? 0,
    isGroupSaved: (state) => (groupId: number): boolean => !state.prefs.unsavedGroups.includes(groupId),
    isConversationVisible: (state) => (conversationId: number, seq: number): boolean => {
      const cleared = state.prefs.cleared[String(conversationId)] ?? 0;
      return seq > cleared;
    }
  },
  actions: {
    /** 切换账号或登录后调用，加载该账号自己的偏好。 */
    bindAccount(userId: number): void {
      if (this.ownerId === userId && userId > 0) return;
      this.ownerId = userId;
      this.prefs = readPreferences(userId);
    },
    persist(): void {
      writePreferences(this.ownerId, this.prefs);
    },
    reset(): void {
      this.ownerId = 0;
      this.prefs = defaultPreferences();
    },
    setUiScale(value: "auto" | number): void {
      this.prefs.uiScale = value;
      this.persist();
    },
    setShowSenderName(value: boolean): void {
      this.prefs.showSenderName = value;
      this.persist();
    },
    setNotify(patch: Partial<NotifyPreferences>): void {
      this.prefs.notify = { ...this.prefs.notify, ...patch };
      this.persist();
    },
    setFiles(patch: Partial<FilePreferences>): void {
      this.prefs.files = { ...this.prefs.files, ...patch };
      this.persist();
    },
    toggleMute(conversationId: number, muted?: boolean): boolean {
      const next = muted ?? !this.prefs.muted.includes(conversationId);
      const set = new Set(this.prefs.muted);
      if (next) set.add(conversationId);
      else set.delete(conversationId);
      this.prefs.muted = [...set];
      this.persist();
      return next;
    },
    /** 「保存到通讯录」：关闭后该群不再出现在群聊列表，默认保存。 */
    setGroupSaved(groupId: number, saved: boolean): void {
      const set = new Set(this.prefs.unsavedGroups);
      if (saved) set.delete(groupId);
      else set.add(groupId);
      this.prefs.unsavedGroups = [...set];
      this.persist();
    },
    setRemark(conversationId: number, remark: string): void {
      const key = String(conversationId);
      const trimmed = remark.trim();
      if (trimmed) this.prefs.remarks[key] = trimmed;
      else delete this.prefs.remarks[key];
      this.persist();
    },
    /**
     * 按会话写入备注：单聊落到 u:<userId>（通讯录与对话列表共用），群聊落到 g:<convId>，
     * 同时镜像旧版会话 id 键，保证 `remarkOf(conversationId)` 与历史数据仍可读到。
     */
    setRemarkForConversation(
      conversationId: number,
      conv: Pick<ConversationDTO, "id" | "peer"> | undefined,
      remark: string
    ): void {
      const canonical = conversationRemarkKey(conv, conversationId);
      const legacy = String(conversationId);
      const trimmed = remark.trim();
      if (trimmed) {
        this.prefs.remarks[canonical] = trimmed;
        this.prefs.remarks[legacy] = trimmed;
      } else {
        delete this.prefs.remarks[canonical];
        delete this.prefs.remarks[legacy];
      }
      this.persist();
    },
    /** 记录清空水位；返回写入后的水位，方便页面同步本地列表。 */
    clearConversation(conversationId: number, maxSeq: number): number {
      const key = String(conversationId);
      const current = this.prefs.cleared[key] ?? 0;
      const next = Math.max(current, Math.floor(maxSeq));
      this.prefs.cleared[key] = next;
      this.persist();
      return next;
    }
  }
});

/** 供非组件环境（如消息仓库）读取当前账号的偏好快照。 */
export function currentPreferences(): Preferences {
  const auth = useAuthStore();
  return readPreferences(auth.userId);
}
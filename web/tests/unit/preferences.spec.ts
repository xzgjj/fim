import { setActivePinia, createPinia } from "pinia";
import { beforeEach, describe, expect, it } from "vitest";

import { useAuthStore } from "@/stores/auth";
import {
  defaultPreferences,
  parsePreferences,
  prefsStorageKey,
  readPreferences,
  usePreferencesStore,
  writePreferences
} from "@/stores/preferences";
import { remarkOfContact } from "@/utils/remark";

function loginAs(userId: number, account: string): void {
  useAuthStore().applyLogin({
    accessToken: `token-${userId}`,
    refreshToken: `refresh-${userId}`,
    expiresIn: 3600,
    user: { userId, account, nickname: account }
  });
}

describe("parsePreferences", () => {
  it("空值与损坏 JSON 回退默认值", () => {
    expect(parsePreferences(null)).toEqual(defaultPreferences());
    expect(parsePreferences("{oops")).toEqual(defaultPreferences());
    expect(parsePreferences("null")).toEqual(defaultPreferences());
    expect(parsePreferences("[]")).toEqual(defaultPreferences());
  });

  it("逐字段校验，丢弃错误类型", () => {
    const parsed = parsePreferences(
      JSON.stringify({
        uiScale: "auto",
        showSenderName: "yes",
        notify: { desktop: true, sound: "no", preview: 1 },
        muted: [3, "4", null],
        cleared: { "7": 12, "8": -1, "9": "x" },
        remarks: { "7": "项目组", "8": "   " }
      })
    );
    expect(parsed.uiScale).toBe("auto");
    expect(parsed.showSenderName).toBe(true);
    expect(parsed.notify).toEqual({ desktop: true, sound: true, preview: true });
    expect(parsed.muted).toEqual([3]);
    expect(parsed.cleared).toEqual({ "7": 12 });
    expect(parsed.remarks).toEqual({ "7": "项目组" });
  });

  it("缩放数字被限制在 0.75 - 1.5", () => {
    expect(parsePreferences(JSON.stringify({ uiScale: 3 })).uiScale).toBe(1.5);
    expect(parsePreferences(JSON.stringify({ uiScale: 0.1 })).uiScale).toBe(0.75);
  });
});

describe("preferences 持久化", () => {
  beforeEach(() => {
    localStorage.clear();
    setActivePinia(createPinia());
  });

  it("按账号隔离存储", () => {
    const a = defaultPreferences();
    a.showSenderName = false;
    writePreferences(7, a);
    expect(readPreferences(7).showSenderName).toBe(false);
    expect(readPreferences(8).showSenderName).toBe(true);
    expect(prefsStorageKey(7)).toBe("fim.prefs.7");
    expect(prefsStorageKey(0)).toBe("fim.prefs.guest");
  });

  it("bindAccount 切换账号时整块替换偏好", () => {
    const prefs = usePreferencesStore();
    loginAs(1, "alice");
    prefs.bindAccount(1);
    prefs.toggleMute(100, true);
    prefs.setRemark(100, "甲方群");

    loginAs(2, "bob");
    prefs.bindAccount(2);
    expect(prefs.isMuted(100)).toBe(false);
    expect(prefs.remarkOf(100)).toBe("");

    prefs.bindAccount(1);
    expect(prefs.isMuted(100)).toBe(true);
    expect(prefs.remarkOf(100)).toBe("甲方群");
  });

  it("免打扰开关可显式指定目标值", () => {
    const prefs = usePreferencesStore();
    prefs.bindAccount(1);
    expect(prefs.toggleMute(5)).toBe(true);
    expect(prefs.isMuted(5)).toBe(true);
    expect(prefs.toggleMute(5, false)).toBe(false);
    expect(prefs.isMuted(5)).toBe(false);
  });

  it("清空水位只增不减，并驱动消息可见性判断", () => {
    const prefs = usePreferencesStore();
    prefs.bindAccount(1);
    expect(prefs.clearConversation(9, 20)).toBe(20);
    expect(prefs.clearConversation(9, 5)).toBe(20);
    expect(prefs.clearedSeqOf(9)).toBe(20);
    expect(prefs.isConversationVisible(9, 21)).toBe(true);
    expect(prefs.isConversationVisible(9, 20)).toBe(false);
  });

  it("备注去空格，空备注会删除", () => {
    const prefs = usePreferencesStore();
    prefs.bindAccount(1);
    prefs.setRemark(3, "  客户 A  ");
    expect(prefs.remarkOf(3)).toBe("客户 A");
    prefs.setRemark(3, "   ");
    expect(prefs.remarkOf(3)).toBe("");
  });

  it("会话备注按单聊对端/群聊会话归一化存储，并能被通讯录与对话标题读取", () => {
    const prefs = usePreferencesStore();
    prefs.bindAccount(1);
    prefs.setRemarkForConversation(20, { id: 20, peer: { userId: 9 } as never }, "  老同学 ");
    expect(prefs.remarkOfUser(9)).toBe("老同学");
    expect(prefs.remarkOfConversation({ id: 20, peer: { userId: 9 } as never }, 20)).toBe("老同学");
    // 兼容旧接口按会话 id 读取
    expect(prefs.remarkOf(20)).toBe("老同学");
    prefs.setRemarkForConversation(20, { id: 20, peer: { userId: 9 } as never }, "");
    expect(prefs.remarkOfUser(9)).toBe("");
    expect(prefs.remarkOfConversation({ id: 20, peer: { userId: 9 } as never }, 20)).toBe("");
    expect(prefs.remarkOf(20)).toBe("");

    prefs.setRemarkForConversation(10, { id: 10 }, "研发群");
    expect(prefs.remarkOfConversation({ id: 10 }, 10)).toBe("研发群");
    expect(prefs.remarkOf(10)).toBe("研发群");
    // 旧版本仅按会话 id 存储的备注仍可读取
    prefs.prefs.remarks = { "30": "旧备注" };
    expect(prefs.remarkOfConversation({ id: 30, peer: { userId: 15 } as never }, 30)).toBe("旧备注");
    // 通讯录通过单聊会话回退读取旧键备注，规范键优先
    const conversations = [{ id: 30, peer: { userId: 15 } as never }];
    expect(remarkOfContact(prefs.prefs, 15, conversations)).toBe("旧备注");
    expect(remarkOfContact(prefs.prefs, 16, conversations)).toBe("");
    prefs.setRemarkForConversation(30, { id: 30, peer: { userId: 15 } as never }, "新备注");
    expect(remarkOfContact(prefs.prefs, 15, conversations)).toBe("新备注");
    expect(prefs.remarkOf(30)).toBe("新备注");
  });

  it("setUiScale / setNotify 落盘", () => {
    const prefs = usePreferencesStore();
    prefs.bindAccount(4);
    prefs.setUiScale(1.1);
    prefs.setNotify({ desktop: true });
    expect(readPreferences(4).uiScale).toBe(1.1);
    expect(readPreferences(4).notify.desktop).toBe(true);
    prefs.reset();
    expect(prefs.ownerId).toBe(0);
    expect(prefs.prefs).toEqual(defaultPreferences());
  });

  it("文件管理偏好逐字段解析并落盘", () => {
    const parsed = parsePreferences(
      JSON.stringify({ files: { autoDownload: false, openReadonly: "no", savePath: "  FIM Files  " } })
    );
    expect(parsed.files).toEqual({ autoDownload: false, openReadonly: true, savePath: "FIM Files" });
    expect(defaultPreferences().files).toEqual({ autoDownload: true, openReadonly: true, savePath: "" });

    const prefs = usePreferencesStore();
    prefs.bindAccount(6);
    prefs.setFiles({ autoDownload: false });
    prefs.setFiles({ savePath: "聊天文件" });
    expect(readPreferences(6).files).toEqual({ autoDownload: false, openReadonly: true, savePath: "聊天文件" });
  });

  it("保存到通讯录开关默认保存，取消后落盘且跨登录恢复", () => {
    const prefs = usePreferencesStore();
    prefs.bindAccount(5);
    expect(prefs.isGroupSaved(5)).toBe(true);
    expect(defaultPreferences().unsavedGroups).toEqual([]);
    prefs.setGroupSaved(5, false);
    expect(prefs.isGroupSaved(5)).toBe(false);
    expect(readPreferences(5).unsavedGroups).toEqual([5]);
    prefs.setGroupSaved(5, true);
    expect(prefs.isGroupSaved(5)).toBe(true);
    expect(readPreferences(5).unsavedGroups).toEqual([]);
  });
});
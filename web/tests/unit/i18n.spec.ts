import { beforeEach, describe, expect, it } from "vitest";

import { callReasonText } from "@/call/CallManager";
import { bootstrapLocale } from "@/i18n";
import {
  $t,
  BUILTIN_LOCALES,
  DEFAULT_LOCALE,
  availableLocales,
  hasLocale,
  registerLocale,
  resetLocaleForTests,
  setLocale,
  t,
  translate,
  useI18n
} from "@/i18n/locales";
import { ErrorCode, errorMessage } from "@/utils/error";
import { callMediaText, callStatusText, messagePreview } from "@/utils/format";

describe("i18n", () => {
  beforeEach(() => {
    localStorage.clear();
    resetLocaleForTests();
  });

  it("默认简体中文，内置简体中文与 English 两个选项", () => {
    const { locale, localeOptions } = useI18n();
    expect(DEFAULT_LOCALE).toBe("zh-CN");
    expect(locale.value).toBe("zh-CN");
    expect(localeOptions().map((item) => item.code)).toEqual(["zh-CN", "en-US"]);
    expect(localeOptions().map((item) => item.label)).toEqual(["简体中文", "English"]);
    expect(t("保存")).toBe("保存");
    expect($t("保存")).toBe("保存");
  });

  it("切换到 English 立即生效、更新 html lang 并持久化，再切回中文恢复", () => {
    expect(setLocale("en-US")).toBe(true);
    expect(useI18n().locale.value).toBe("en-US");
    expect(t("保存")).toBe("Save");
    expect(t("消息不能超过 {max} 个字符", { max: 2000 })).toBe("Message cannot exceed 2000 characters");
    expect(document.documentElement.lang).toBe("en-US");
    expect(localStorage.getItem("fim.locale.v1")).toBe("en-US");

    expect(setLocale("zh-CN")).toBe(true);
    expect(t("保存")).toBe("保存");
    expect(document.documentElement.lang).toBe("zh-CN");
    expect(localStorage.getItem("fim.locale.v1")).toBe("zh-CN");
  });

  it("拒绝未注册语言代码，保留当前语言", () => {
    localStorage.clear();
    expect(setLocale("xx-YY")).toBe(false);
    expect(hasLocale("xx-YY")).toBe(false);
    expect(useI18n().locale.value).toBe("zh-CN");
    expect(localStorage.getItem("fim.locale.v1")).toBeNull();
  });

  it("缺少翻译或参数时回退中文源文案，未知 key 原样返回", () => {
    setLocale("en-US");
    expect(translate("en-US", "不存在的文案")).toBe("不存在的文案");
    expect(translate("en-US", "保存")).toBe("Save");
    expect(translate("en-US", "消息不能超过 {max} 个字符", { max: 5 })).toBe("Message cannot exceed 5 characters");
    expect(translate("en-US", "群号 {no} · {count} 人")).toBe("Group {no} · {count} members");
    expect(translate("zh-CN", "保存")).toBe("保存");
  });

  it("启动时读取已保存语言，非法值回退默认中文", () => {
    resetLocaleForTests();
    localStorage.setItem("fim.locale.v1", "en-US");
    bootstrapLocale(BUILTIN_LOCALES);
    expect(useI18n().locale.value).toBe("en-US");
    expect(t("取消")).toBe("Cancel");

    resetLocaleForTests();
    localStorage.setItem("fim.locale.v1", "not-a-locale");
    bootstrapLocale(BUILTIN_LOCALES);
    expect(useI18n().locale.value).toBe("zh-CN");
  });

  it("错误码文案与回退文案随语言切换", () => {
    expect(errorMessage(ErrorCode.RECALL_EXPIRED)).toBe("超过24小时不可撤回");
    expect(errorMessage(ErrorCode.EDIT_EXPIRED)).toBe("超过24小时不可编辑");
    expect(errorMessage(ErrorCode.EDIT_NOT_ALLOWED, "仅本人消息可编辑")).toBe("该消息不支持编辑");

    setLocale("en-US");
    expect(errorMessage(ErrorCode.RECALL_EXPIRED)).toBe("Messages older than 24 hours cannot be recalled");
    expect(errorMessage(ErrorCode.EDIT_EXPIRED)).toBe("Messages older than 24 hours cannot be edited");
    expect(errorMessage(ErrorCode.EDIT_NOT_ALLOWED, "仅文本消息可编辑")).toBe("This message cannot be edited");
    expect(errorMessage(-1, "操作失败")).toBe("Operation failed");
    expect(errorMessage(-1)).toBe("Operation failed");
  });

  it("媒体预览与通话文案随语言切换", () => {
    expect(callMediaText("video")).toBe("视频通话");
    expect(callStatusText(1)).toBe("已结束");
    expect(messagePreview(2, {})).toBe("[图片]");
    expect(messagePreview(3, { name: "a.pdf" })).toBe("[文件] a.pdf");
    expect(messagePreview(3, {})).toBe("[文件]");
    expect(messagePreview(4, {})).toBe("[语音]");
    expect(messagePreview(5, {})).toBe("[视频]");
    expect(messagePreview(8, { media: "video" })).toBe("[视频通话]");
    expect(messagePreview(9, {})).toBe("[消息]");
    expect(messagePreview(1, { text: "hello" })).toBe("hello");
    expect(callReasonText("busy")).toBe("对方正在通话中");

    setLocale("en-US");
    expect(callMediaText("video")).toBe("Video call");
    expect(callMediaText("audio")).toBe("Voice call");
    expect(callStatusText(3)).toBe("Timed out");
    expect(callStatusText(99)).toBe("Not connected");
    expect(messagePreview(2, {})).toBe("[Image]");
    expect(messagePreview(3, { name: "a.pdf" })).toBe("[File] a.pdf");
    expect(messagePreview(3, {})).toBe("[File]");
    expect(messagePreview(4, {})).toBe("[Voice]");
    expect(messagePreview(5, {})).toBe("[Video]");
    expect(messagePreview(8, { media: "video" })).toBe("[Video call]");
    expect(messagePreview(9, {})).toBe("[Message]");
    expect(messagePreview(1, JSON.stringify({ text: "hello" }))).toBe("hello");
    expect(messagePreview(1, "raw-text")).toBe("raw-text");
    expect(callReasonText("busy")).toBe("The other side is on another call");
    expect(callReasonText("hangup")).toBe("The other side hung up");
  });

  it("保留扩展点：注册新语言后即可全局切换并回退缺失条目", () => {
    registerLocale({
      code: "fr-FR",
      label: "Français",
      messages: { 保存: "Enregistrer", 取消: "Annuler" }
    });
    expect(hasLocale("fr-FR")).toBe(true);
    expect(availableLocales().map((item) => item.code)).toContain("fr-FR");
    expect(setLocale("fr-FR")).toBe(true);
    expect(t("保存")).toBe("Enregistrer");
    expect(t("取消")).toBe("Annuler");
    expect(t("登录")).toBe("登录");
    expect(localStorage.getItem("fim.locale.v1")).toBe("fr-FR");
  });
});
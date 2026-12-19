import { t } from "@/i18n/locales";

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return "0 B";
  const units = ["B", "KB", "MB", "GB"];
  let value = bytes;
  let index = 0;
  while (value >= 1024 && index < units.length - 1) {
    value /= 1024;
    index += 1;
  }
  const rounded = index === 0 ? Math.round(value) : Math.round(value * 10) / 10;
  return `${rounded} ${units[index]}`;
}

/** Formats seconds as mm:ss (e.g. 65 -> "01:05"); hours roll into minutes. */
export function formatDuration(seconds: number): string {
  const total = Number.isFinite(seconds) && seconds > 0 ? Math.floor(seconds) : 0;
  const mins = Math.floor(total / 60);
  const secs = total % 60;
  return `${String(mins).padStart(2, "0")}:${String(secs).padStart(2, "0")}`;
}

export const CALL_STATUS_TEXT: Record<number, string> = {
  1: "已结束",
  2: "已拒绝",
  3: "超时",
  4: "已取消"
};

export function callStatusText(status: number): string {
  return t(CALL_STATUS_TEXT[status] ?? "未接通");
}

export function callMediaText(media: string): string {
  return media === "video" ? t("视频通话") : t("语音通话");
}

/** Short preview used by quoted replies and conversation list entries. */
export function messagePreview(msgType: number, rawContent: unknown): string {
  let content: Record<string, unknown> = {};
  if (rawContent && typeof rawContent === "object") {
    content = rawContent as Record<string, unknown>;
  } else if (typeof rawContent === "string") {
    try {
      const parsed: unknown = JSON.parse(rawContent);
      if (parsed && typeof parsed === "object") content = parsed as Record<string, unknown>;
    } catch {
      return rawContent;
    }
  }
  switch (msgType) {
    case 1:
      return typeof content.text === "string" ? content.text : String(rawContent ?? "");
    case 2:
      return t("[图片]");
    case 3:
      return typeof content.name === "string" && content.name ? t("[文件] {name}", { name: content.name }) : t("[文件]");
    case 4:
      return t("[语音]");
    case 5:
      return t("[视频]");
    case 8:
      return `[${callMediaText(typeof content.media === "string" ? content.media : "audio")}]`;
    default:
      return t("[消息]");
  }
}
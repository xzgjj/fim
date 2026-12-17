import dayjs from "dayjs";

const sameDay = (a: number, b: number): boolean => dayjs(a).isSame(dayjs(b), "day");

/** Formats a message timestamp for the conversation list and bubbles. */
export function formatMessageTime(ms: number, now: number = Date.now()): string {
  if (!ms) return "";
  if (sameDay(ms, now)) return dayjs(ms).format("HH:mm");
  if (dayjs(ms).isSame(dayjs(now), "year")) return dayjs(ms).format("MM-DD HH:mm");
  return dayjs(ms).format("YYYY-MM-DD HH:mm");
}
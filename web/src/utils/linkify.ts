export interface TextSegment {
  type: "text" | "link";
  text: string;
  href?: string;
}

// Stop at whitespace and full-width punctuation, which are never part of a URL in chat text.
const URL_PATTERN = /https?:\/\/[^\s，。；：！？）》】」』、]+/gi;
/** Punctuation that commonly trails a URL in chat text and is not part of it. */
const TRAILING = new Set([".", ",", ";", ":", "!", "?", "'", '"', ">", "，", "。", "；", "：", "！", "？", "、"]);
const OPEN_TO_CLOSE: Record<string, string> = { "(": ")", "[": "]", "{": "}", "（": "）", "【": "】", "《": "》" };
const CLOSING = new Set(Object.values(OPEN_TO_CLOSE));

function trimTrailing(raw: string): string {
  let end = raw.length;
  while (end > 0) {
    const ch = raw[end - 1]!;
    if (CLOSING.has(ch)) {
      // Keep a closing bracket only when its opener is inside the URL.
      const opener = Object.keys(OPEN_TO_CLOSE).find((key) => OPEN_TO_CLOSE[key] === ch)!;
      const inner = raw.slice(0, end);
      const opens = inner.split(opener).length - 1;
      const closes = inner.split(ch).length - 1;
      if (closes <= opens) break;
      end -= 1;
      continue;
    }
    if (!TRAILING.has(ch)) break;
    end -= 1;
  }
  return raw.slice(0, end);
}

/**
 * Splits plain chat text into safe text and http(s) link segments.
 * Only http/https URLs are linkified so rendered anchors can never execute
 * scripts or custom schemes.
 */
export function linkifyText(input: string): TextSegment[] {
  if (!input) return [];
  const segments: TextSegment[] = [];
  let cursor = 0;
  URL_PATTERN.lastIndex = 0;
  let match = URL_PATTERN.exec(input);
  while (match) {
    const start = match.index;
    const candidate = trimTrailing(match[0]);
    const href = candidate.replace(/^https?:\/\//i, (scheme) => scheme.toLowerCase());
    // Reject scheme-only fragments such as "https://".
    if (candidate.length <= href.indexOf("://") + 3) {
      match = URL_PATTERN.exec(input);
      continue;
    }
    if (start > cursor) segments.push({ type: "text", text: input.slice(cursor, start) });
    segments.push({ type: "link", text: candidate, href });
    cursor = start + candidate.length;
    URL_PATTERN.lastIndex = cursor;
    match = URL_PATTERN.exec(input);
  }
  if (cursor < input.length) segments.push({ type: "text", text: input.slice(cursor) });
  return segments;
}
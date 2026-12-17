export const ErrorCode = {
  INVALID_PARAM: 10001,
  PAYLOAD_TOO_LARGE: 10002,
  UNAUTHORIZED: 20001,
  SESSION_REVOKED: 20002,
  FORBIDDEN: 20003,
  WS_TICKET_INVALID: 20004,
  CONVERSATION_NOT_FOUND: 40001,
  NOT_CONVERSATION_MEMBER: 40002,
  MESSAGE_NOT_FOUND: 40003,
  RECALL_EXPIRED: 40004,
  INTERNAL_ERROR: 80001,
  RATE_LIMITED: 90001
} as const;

export class ApiError extends Error {
  readonly code: number;

  constructor(code: number, message?: string) {
    super(errorMessage(code, message));
    this.name = "ApiError";
    this.code = code;
  }
}

const ERROR_TEXT: Record<number, string> = {
  [ErrorCode.INVALID_PARAM]: "请求参数有误",
  [ErrorCode.PAYLOAD_TOO_LARGE]: "内容过大",
  [ErrorCode.UNAUTHORIZED]: "登录已失效，请重新登录",
  [ErrorCode.SESSION_REVOKED]: "会话已失效，请重新登录",
  [ErrorCode.FORBIDDEN]: "无权限执行该操作",
  [ErrorCode.CONVERSATION_NOT_FOUND]: "会话不存在",
  [ErrorCode.NOT_CONVERSATION_MEMBER]: "你不在该会话中",
  [ErrorCode.MESSAGE_NOT_FOUND]: "消息不存在",
  [ErrorCode.RECALL_EXPIRED]: "超过可撤回时间",
  [ErrorCode.INTERNAL_ERROR]: "服务暂不可用，请稍后重试",
  [ErrorCode.RATE_LIMITED]: "操作过于频繁"
};

/** Maps a business error code to user-facing copy; unknown codes fall back. */
export function errorMessage(code: number, fallback?: string): string {
  const mapped = ERROR_TEXT[code];
  if (mapped) return mapped;
  if (fallback && fallback.length > 0) return fallback;
  return "操作失败";
}

export function isApiError(err: unknown): err is ApiError {
  return err instanceof ApiError;
}

export function errorCodeOf(err: unknown): number | undefined {
  return isApiError(err) ? err.code : undefined;
}
import { t } from "@/i18n/locales";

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
  NOT_GROUP_CONVERSATION: 40005,
  FAVORITE_NOT_FOUND: 40006,
  EDIT_EXPIRED: 40007,
  EDIT_NOT_ALLOWED: 40008,
  FILE_TOO_LARGE: 60001,
  FILE_TYPE_NOT_ALLOWED: 60002,
  FILE_NOT_FOUND: 60003,
  UPLOAD_FAILED: 60004,
  CONFIG_NOT_FOUND: 70001,
  CANNOT_ADD_SELF: 30005,
  USER_NOT_FOUND: 30001,
  PASSWORD_INCORRECT: 30002,
  ACCOUNT_EXISTS: 30003,
  USER_BANNED: 30004,
  ALREADY_FRIENDS: 30006,
  FRIEND_REQUEST_NOT_FOUND: 30007,
  BLOCKED_RELATION: 30008,
  SESSION_ALREADY_ACTIVE: 30009,
  GROUP_NOT_FOUND: 50001,
  NOT_GROUP_MEMBER: 50002,
  GROUP_DISBANDED: 50003,
  GROUP_PERMISSION_DENIED: 50004,
  GROUP_MUTE_ALL: 50005,
  MEMBER_MUTED: 50006,
  GROUP_MEMBER_FULL: 50007,
  OWNER_CANNOT_LEAVE: 50008,
  CANNOT_OPERATE_OWNER: 50009,
  JOIN_REQUEST_NOT_FOUND: 50010,
  NOTICE_LIMIT_EXCEEDED: 50011,
  NOTICE_NOT_FOUND: 50012,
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
  [ErrorCode.USER_NOT_FOUND]: "用户不存在",
  [ErrorCode.PASSWORD_INCORRECT]: "账号或密码错误",
  [ErrorCode.ACCOUNT_EXISTS]: "账号已被注册",
  [ErrorCode.USER_BANNED]: "账号已被封禁",
  [ErrorCode.NOT_GROUP_CONVERSATION]: "该会话不是群聊",
  [ErrorCode.FILE_TOO_LARGE]: "文件大小超出限制",
  [ErrorCode.FILE_TYPE_NOT_ALLOWED]: "不支持的文件类型",
  [ErrorCode.FILE_NOT_FOUND]: "文件不存在或已失效",
  [ErrorCode.UPLOAD_FAILED]: "上传失败，请重试",
  [ErrorCode.CONFIG_NOT_FOUND]: "配置不存在",
  [ErrorCode.CONVERSATION_NOT_FOUND]: "会话不存在",
  [ErrorCode.NOT_CONVERSATION_MEMBER]: "你不在该会话中",
  [ErrorCode.MESSAGE_NOT_FOUND]: "消息不存在",
  [ErrorCode.RECALL_EXPIRED]: "超过24小时不可撤回",
  [ErrorCode.FAVORITE_NOT_FOUND]: "收藏不存在或已删除",
  [ErrorCode.EDIT_EXPIRED]: "超过24小时不可编辑",
  [ErrorCode.EDIT_NOT_ALLOWED]: "该消息不支持编辑",
  [ErrorCode.CANNOT_ADD_SELF]: "不能添加自己为好友",
  [ErrorCode.ALREADY_FRIENDS]: "你们已经是好友",
  [ErrorCode.FRIEND_REQUEST_NOT_FOUND]: "好友申请不存在或已处理",
  [ErrorCode.BLOCKED_RELATION]: "存在拉黑关系，无法操作",
  [ErrorCode.SESSION_ALREADY_ACTIVE]: "该账号已在本设备登录，请先退出登录",
  [ErrorCode.GROUP_NOT_FOUND]: "群不存在",
  [ErrorCode.NOT_GROUP_MEMBER]: "你不是该群成员",
  [ErrorCode.GROUP_DISBANDED]: "群已解散或不可用",
  [ErrorCode.GROUP_PERMISSION_DENIED]: "无权限执行该群操作",
  [ErrorCode.GROUP_MUTE_ALL]: "全员禁言中，仅群主和管理员可发言",
  [ErrorCode.MEMBER_MUTED]: "你已被禁言",
  [ErrorCode.GROUP_MEMBER_FULL]: "群成员已达上限",
  [ErrorCode.OWNER_CANNOT_LEAVE]: "群主不能退出群聊，请先转让或解散群",
  [ErrorCode.CANNOT_OPERATE_OWNER]: "不能操作群主",
  [ErrorCode.JOIN_REQUEST_NOT_FOUND]: "入群申请不存在或已处理",
  [ErrorCode.NOTICE_LIMIT_EXCEEDED]: "群公告最多保留 2 条，请编辑或删除旧公告",
  [ErrorCode.NOTICE_NOT_FOUND]: "群公告不存在或已删除",
  [ErrorCode.INTERNAL_ERROR]: "服务暂不可用，请稍后重试",
  [ErrorCode.RATE_LIMITED]: "操作过于频繁"
};

/** Maps a business error code to user-facing copy; unknown codes fall back. */
export function errorMessage(code: number, fallback?: string): string {
  const mapped = ERROR_TEXT[code];
  if (mapped) return t(mapped);
  if (fallback && fallback.length > 0) return t(fallback);
  return t("操作失败");
}

export function isApiError(err: unknown): err is ApiError {
  return err instanceof ApiError;
}

export function errorCodeOf(err: unknown): number | undefined {
  return isApiError(err) ? err.code : undefined;
}
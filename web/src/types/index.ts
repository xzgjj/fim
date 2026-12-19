export type FrameData = Record<string, unknown> | unknown;

export interface Frame<T = FrameData> {
  cmd: string;
  reqId?: string;
  sid?: number;
  ts: number;
  data?: T;
}

export interface ApiEnvelope<T> {
  code: number;
  message: string;
  data: T;
  traceId: string;
}

export interface UserDTO {
  userId: number;
  account: string;
  nickname: string;
  avatarFileId?: number;
  signature?: string;
  gender?: number;
}

export interface GroupDTO {
  id: number;
  name: string;
  avatarFileId?: number;
  memberCount?: number;
}

export interface MessageDTO {
  id: number;
  conversationId: number;
  seq: number;
  senderId: number;
  msgType: number;
  content: unknown;
  clientMsgId?: string;
  replyToId?: number;
  status: number;
  createdAt: number;
  editedAt?: number;
}

/** UI projection of a message; only `sending`/`failed` are client-only. */
export interface LocalMessage extends MessageDTO {
  sending?: boolean;
  failed?: boolean;
  /** Set while a large media upload is in progress (spec4-3: progress bubble + cancel). */
  uploading?: boolean;
  uploadProgress?: number;
  uploadName?: string;
  /** Upload failure detail kept on the optimistic bubble so the file stays retryable. */
  uploadError?: string;
  previewUrl?: string;
}

export interface ConversationDTO {
  id: number;
  type: number;
  uniqueKey?: string;
  groupId?: number;
  lastSeq: number;
  lastMessageId?: number;
  lastMessageAt?: number;
  unreadCount?: number;
  pinned?: boolean;
  pinnedAt?: number;
  status?: number;
  peer?: UserDTO;
  group?: GroupDTO;
  lastMessage?: MessageDTO;
}

export interface LoginResult {
  accessToken: string;
  refreshToken: string;
  expiresIn: number;
  user?: UserDTO;
}

export interface RefreshResult {
  accessToken: string;
  refreshToken: string;
  expiresIn: number;
}

export interface WsTicket {
  ticket: string;
  expiresIn: number;
}

/** 已登录设备（GET /api/v1/auth/sessions）。 */
export interface SessionDTO {
  deviceId: string;
  deviceName: string;
  ip: string;
  lastActiveAt: number;
  current: boolean;
}

/** 聊天文件条目：只包含图片/文件/语音/视频四类消息的快照。 */
export interface ChatFileDTO {
  messageId: number;
  conversationId: number;
  senderId: number;
  msgType: number;
  content: Record<string, unknown>;
  createdAt: number;
}

/** 收藏条目：收藏时写入的消息快照，不随原消息撤回而消失。 */
export interface FavoriteDTO {
  favoriteId: number;
  messageId: number;
  conversationId: number;
  senderId: number;
  msgType: number;
  content: Record<string, unknown>;
  createdAt: number;
}

export interface PresenceState {
  userId: number;
  online: boolean;
  lastActiveAt?: number;
}

export interface PageResult<T> {
  items: T[];
  hasMore: boolean;
  nextCursor?: number | string;
}

export interface SyncItem {
  conversationId: number;
  afterSeq: number;
  limit?: number;
}

export interface SyncResult {
  conversationId: number;
  lastSeq: number;
  messages: MessageDTO[];
  hasMore: boolean;
}

export interface TextContent {
  text: string;
}

export const MSG_TYPE_TEXT = 1;
export const MSG_TYPE_IMAGE = 2;
export const MSG_TYPE_FILE = 3;
export const MSG_TYPE_VOICE = 4;
export const MSG_TYPE_VIDEO = 5;
export const MSG_TYPE_RECALL = 6;
export const MSG_TYPE_SYSTEM = 7;
export const MSG_TYPE_CALL_RECORD = 8;

export const FILE_CATEGORY_IMAGE = 1;
export const FILE_CATEGORY_FILE = 2;
export const FILE_CATEGORY_VOICE = 3;
export const FILE_CATEGORY_VIDEO = 4;

export const MSG_STATUS_NORMAL = 0;
export const MSG_STATUS_RECALLED = 1;
export const CONV_TYPE_SINGLE = 1;
export const CONV_TYPE_GROUP = 2;

export type FileCategory = typeof FILE_CATEGORY_IMAGE | typeof FILE_CATEGORY_FILE | typeof FILE_CATEGORY_VOICE | typeof FILE_CATEGORY_VIDEO;

export interface UploadResult {
  fileId: number;
  name: string;
  size: number;
  mime: string;
  category: number;
  url?: string;
  expiresAt?: number;
}

export interface FileAccess {
  fileId: number;
  uploaderId?: number;
  name?: string;
  size?: number;
  mime?: string;
  url: string;
  expiresAt: number;
}

export interface ImageContent {
  fileId: number;
  width?: number;
  height?: number;
  name?: string;
  size?: number;
  mime?: string;
}

export interface FileContent {
  fileId: number;
  name?: string;
  size?: number;
  mime?: string;
}

export interface VoiceContent {
  fileId: number;
  duration: number;
  name?: string;
  size?: number;
  mime?: string;
}

export interface VideoContent {
  fileId: number;
  duration: number;
  width?: number;
  height?: number;
  posterFileId?: number;
  name?: string;
  size?: number;
  mime?: string;
}

export interface CallRecordContent {
  callId: string;
  media: "audio" | "video";
  duration: number;
  status: number;
}

export interface IceConfig {
  urls: string | string[];
  username: string;
  credential: string;
  ttl: number;
}

export type CallMedia = "video" | "audio";

export type CallState =
  | { name: "idle" }
  | {
      name: "calling" | "ringing" | "connected" | "ended";
      callId: string;
      peerUserId: number;
      media: CallMedia;
      reason?: string;
    };
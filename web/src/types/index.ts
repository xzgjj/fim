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
}

/** UI projection of a message; only `sending`/`failed` are client-only. */
export interface LocalMessage extends MessageDTO {
  sending?: boolean;
  failed?: boolean;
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
export const MSG_TYPE_SYSTEM = 2;
export const MSG_STATUS_NORMAL = 0;
export const MSG_STATUS_RECALLED = 1;
export const CONV_TYPE_SINGLE = 1;
export const CONV_TYPE_GROUP = 2;
export interface ChatUserBrief {
  userId: number;
  nickname?: string;
  account?: string;
  avatarFileId?: number;
}

/** Social DTOs matching gateway REST contracts (spec3-1/3-2). */

export interface FriendDTO {
  userId: number;
  account: string;
  nickname: string;
  avatarFileId?: number;
  alias?: string;
  online: boolean;
  blockedByMe?: boolean;
}

export interface FriendRequestDTO {
  requestId: number;
  fromUserId: number;
  toUserId: number;
  message: string;
  status: number;
  createdAt: number;
  handledAt?: number;
  fromNickname?: string;
  fromAccount?: string;
  toNickname?: string;
  toAccount?: string;
}

export interface PublicUserDTO {
  userId: number;
  account: string;
  nickname: string;
  avatarFileId?: number;
  signature?: string;
}

export interface GroupDTO {
  groupId: number;
  groupNo: string;
  conversationId: number;
  name: string;
  avatarFileId?: number;
  ownerId: number;
  memberCount: number;
  maxMember: number;
  myRole: number;
  muteUntil: number;
  muteAll: boolean;
  status: number;
  banReason?: string;
  createdAt: number;
}

export interface GroupMemberDTO {
  groupId: number;
  userId: number;
  account: string;
  nickname: string;
  avatarFileId?: number;
  role: number;
  status: number;
  muteUntil: number;
  nicknameInGroup: string;
  joinedAt: number;
}

export interface GroupNoticeDTO {
  noticeId: number;
  groupId: number;
  publisherId: number;
  content: string;
  createdAt: number;
}

export interface JoinRequestDTO {
  requestId: number;
  groupId: number;
  groupName: string;
  userId: number;
  nickname: string;
  account: string;
  inviterId: number;
  message: string;
  status: number;
  createdAt: number;
  handledAt?: number;
}

export interface FriendApplyPayload {
  requestId: number;
  fromUserId: number;
  toUserId: number;
  message?: string;
}

export interface FriendAcceptPayload {
  requestId: number;
  fromUserId: number;
  toUserId: number;
  result: string;
}

export interface FriendDeletePayload {
  operatorId: number;
  friendId: number;
}

export interface PresencePayload {
  userId: number;
  online: boolean;
  lastActiveAt?: number;
}

export interface GroupNotifyPayload {
  groupId: number;
  eventType: string;
  data?: Record<string, unknown>;
}

export const GROUP_STATUS_ACTIVE = 0;
export const GROUP_STATUS_DISBANDED = 1;
export const GROUP_STATUS_BANNED = 2;

export const GROUP_ROLE_OWNER = 1;
export const GROUP_ROLE_ADMIN = 2;
export const GROUP_ROLE_USER = 3;

export const FRIEND_REQUEST_PENDING = 0;
export const FRIEND_REQUEST_ACCEPTED = 1;
export const FRIEND_REQUEST_REJECTED = 2;
export const FRIEND_REQUEST_CANCELED = 3;
export const FRIEND_REQUEST_EXPIRED = 4;

export const JOIN_REQUEST_PENDING = 0;
export const JOIN_REQUEST_ACCEPTED = 1;
export const JOIN_REQUEST_REJECTED = 2;
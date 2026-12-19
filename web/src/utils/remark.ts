import type { Preferences } from "@/stores/preferences";
import type { ConversationDTO } from "@/types";

/** 单聊备注按对端用户 id 存储，保证通讯录与对话列表使用同一份备注。 */
import { t } from "@/i18n/locales";

export function peerRemarkKey(userId: number): string {
  return `u:${userId}`;
}

/** 群聊备注按会话 id 存储（群 id 只在群聊场景可见，会话 id 在聊天与详情面板都稳定可用）。 */
export function groupRemarkKey(conversationId: number): string {
  return `g:${conversationId}`;
}

export function conversationRemarkKey(conv: Pick<ConversationDTO, "id" | "peer"> | undefined, conversationId: number): string {
  const peerId = conv?.peer?.userId;
  return peerId && peerId > 0 ? peerRemarkKey(peerId) : groupRemarkKey(conversationId);
}

/** 读取会话备注：优先规范键，兼容旧版本按会话 id 保存的本地偏好。 */
export function remarkOfConversation(
  prefs: Preferences,
  conv: Pick<ConversationDTO, "id" | "peer"> | undefined,
  conversationId: number
): string {
  const canonical = conv?.peer?.userId
    ? prefs.remarks[peerRemarkKey(conv.peer.userId)]
    : prefs.remarks[groupRemarkKey(conversationId)];
  return canonical ?? prefs.remarks[String(conversationId)] ?? "";
}

/** 通讯录侧按用户 id 读取备注。 */
export function remarkOfUser(prefs: Preferences, userId: number): string {
  return prefs.remarks[peerRemarkKey(userId)] ?? "";
}

/** 通讯录备注：优先按用户 id 的规范键，兼容旧版按单聊会话 id 保存的备注。 */
export function remarkOfContact(
  prefs: Preferences,
  userId: number,
  conversations: Pick<ConversationDTO, "id" | "peer">[]
): string {
  const canonical = remarkOfUser(prefs, userId);
  if (canonical) return canonical;
  const conv = conversations.find((item) => item.peer?.userId === userId);
  return conv ? remarkOfConversation(prefs, conv, conv.id) : "";
}

/** 会话展示名：备注 > 群名称/好友昵称 > 账号 > 兜底。 */
export function displayTitle(
  conv: Pick<ConversationDTO, "id" | "peer" | "group">,
  remark = "",
  groupNameFallback = ""
): string {
  if (remark) return remark;
  if (conv.peer) return conv.peer.nickname || conv.peer.account || t("用户 {id}", { id: conv.peer.userId });
  const groupName = conv.group?.name || groupNameFallback;
  if (groupName) return groupName;
  return t("会话 {id}", { id: conv.id });
}
<script setup lang="ts">
import { ElDialog, ElMessage, ElMessageBox } from "element-plus";
import { computed, ref, watch } from "vue";
import { useRouter } from "vue-router";

import { fileApi } from "@/api/file";
import { clearGroupAvatarCache, invalidateGroupAvatar } from "@/avatar/groupAvatarCache";
import BaseIcon from "@/components/BaseIcon.vue";
import GroupAvatar from "@/components/GroupAvatar.vue";
import UserAvatar from "@/components/UserAvatar.vue";
import WxSwitch from "@/components/WxSwitch.vue";
import { runtime } from "@/config/runtime";
import { validateLocalFile } from "@/media/uploader";
import { useAuthStore } from "@/stores/auth";
import { useContactStore } from "@/stores/contact";
import { useConversationStore } from "@/stores/conversation";
import { useGroupStore } from "@/stores/group";
import { useMessageStore } from "@/stores/message";
import { usePreferencesStore } from "@/stores/preferences";
import { FILE_CATEGORY_IMAGE } from "@/types";
import {
  GROUP_ROLE_ADMIN,
  GROUP_ROLE_OWNER,
  type FriendDTO,
  type GroupMemberDTO
} from "@/types/social";
import { errorMessage } from "@/utils/error";

/**
 * 群聊详情面板（仅群聊，独立于单聊好友面板）。
 * 布局对齐微信「聊天信息」：搜索群成员 → 成员九宫格（添加/移出）→
 * 群聊名称 → 群头像（位于群名下方，仅群主/管理员可改）→ 群公告 → 备注 →
 * 我在本群的昵称 → 聊天记录 → 四个开关 → 清空聊天记录 / 退出（解散）群聊。
 */
const props = defineProps<{
  modelValue: boolean;
  conversationId: number | null;
  groupId: number | null;
}>();

const emit = defineEmits<{
  (e: "update:modelValue", value: boolean): void;
  (e: "left"): void;
  (e: "cleared", conversationId: number): void;
}>();

const auth = useAuthStore();
const contact = useContactStore();
const conversation = useConversationStore();
const groupStore = useGroupStore();
const messageStore = useMessageStore();
const prefs = usePreferencesStore();
const router = useRouter();

const visible = computed({
  get: () => props.modelValue,
  set: (value: boolean) => emit("update:modelValue", value)
});

const group = computed(() => groupStore.currentGroup);
const members = computed(() => groupStore.members);
const memberTotal = computed(() => group.value?.memberCount ?? groupStore.members.length);
const canManage = computed(
  () => group.value?.myRole === GROUP_ROLE_OWNER || group.value?.myRole === GROUP_ROLE_ADMIN
);
const isOwner = computed(() => group.value?.myRole === GROUP_ROLE_OWNER);
const meMember = computed<GroupMemberDTO | undefined>(() =>
  groupStore.members.find((member) => member.userId === auth.userId)
);
const conversationItem = computed(() =>
  conversation.list.find((item) => item.id === props.conversationId)
);
const remark = ref("");
const editingName = ref(false);
const editingRemark = ref(false);
const nameDraft = ref("");
const searchKeyword = ref("");
const noticeVisible = ref(false);
const noticeDraft = ref("");
const removing = ref(false);
const avatarInput = ref<HTMLInputElement | null>(null);
const uploading = ref(false);
const inviteVisible = ref(false);
const inviteSelected = ref<number[]>([]);
const pinned = computed(() => Boolean(conversationItem.value?.pinned));
const muted = computed(() => (props.conversationId ? prefs.isMuted(props.conversationId) : false));
const savedToContacts = computed(() => (props.groupId ? prefs.isGroupSaved(props.groupId) : true));
const latestNotice = computed(() => groupStore.notices[0]);
const groupAvatarId = computed(() => group.value?.avatarFileId ?? 0);

const filteredMembers = computed(() => {
  const keyword = searchKeyword.value.trim().toLowerCase();
  if (!keyword) return members.value;
  return members.value.filter((member) =>
    [member.nicknameInGroup, member.nickname, member.account]
      .filter(Boolean)
      .some((name) => name.toLowerCase().includes(keyword))
  );
});

/** 可邀请的好友：排除已在群里的人。 */
const inviteCandidates = computed<FriendDTO[]>(() => {
  const joined = new Set(members.value.map((member) => member.userId));
  return contact.friends.filter((friend) => !joined.has(friend.userId) && !friend.blockedByMe);
});

function displayName(member: GroupMemberDTO): string {
  return member.nicknameInGroup || member.nickname || member.account;
}

function reportError(err: unknown): void {
  ElMessage.error(errorMessage(-1, err instanceof Error ? err.message : ""));
}

async function loadGroup(): Promise<void> {
  const gid = props.groupId;
  if (!gid || gid <= 0) return;
  try {
    await groupStore.fetchGroup(gid);
    await Promise.all([groupStore.fetchMembers(gid), groupStore.fetchNotices(gid)]);
    nameDraft.value = groupStore.currentGroup?.name ?? "";
  } catch (err) {
    reportError(err);
  }
}

watch(
  () => [props.modelValue, props.conversationId, props.groupId] as const,
  ([open, convId]) => {
    if (!open) {
      editingName.value = false;
      editingRemark.value = false;
      removing.value = false;
      searchKeyword.value = "";
      return;
    }
    remark.value = convId ? prefs.remarkOfConversation(conversationItem.value, convId) : "";
    if (props.groupId !== null && props.groupId > 0) void loadGroup();
  },
  { immediate: true }
);

function openFiles(): void {
  if (!props.conversationId) return;
  visible.value = false;
  void router.push({ name: "files", query: { conversationId: String(props.conversationId) } });
}

async function saveName(): Promise<void> {
  const gid = props.groupId;
  if (gid === null || !canManage.value) return;
  const name = nameDraft.value.trim();
  if (!name) {
    ElMessage.error("群聊名称不能为空");
    return;
  }
  if ([...name].length > runtime.group.nameMaxLen) {
    ElMessage.error(`群聊名称不能超过 ${runtime.group.nameMaxLen} 个字符`);
    return;
  }
  try {
    await groupStore.updateGroup(gid, { name });
    editingName.value = false;
    ElMessage.success("群聊名称已更新");
  } catch (err) {
    reportError(err);
  }
}

function pickAvatar(): void {
  if (!canManage.value) return;
  avatarInput.value?.click();
}

async function onAvatarChange(event: Event): Promise<void> {
  const gid = props.groupId;
  const input = event.target as HTMLInputElement | null;
  const file = input?.files?.[0];
  if (input) input.value = "";
  if (!gid || !file || !canManage.value) return;
  const invalid = validateLocalFile(file);
  if (invalid) {
    ElMessage.error(invalid);
    return;
  }
  uploading.value = true;
  try {
    const uploaded = await fileApi.upload(file, file.name || "group.png", FILE_CATEGORY_IMAGE);
    await groupStore.updateGroup(gid, { avatarFileId: uploaded.fileId });
    invalidateGroupAvatar(gid);
    ElMessage.success("群头像已更新");
  } catch (err) {
    reportError(err);
  } finally {
    uploading.value = false;
  }
}

function saveRemark(): void {
  if (!props.conversationId) return;
  prefs.setRemarkForConversation(props.conversationId, conversationItem.value, remark.value);
  editingRemark.value = false;
  ElMessage.success("备注已保存");
}

function toggleMute(next: boolean): void {
  if (!props.conversationId) return;
  prefs.toggleMute(props.conversationId, next);
}

async function togglePin(next: boolean): Promise<void> {
  if (!props.conversationId) return;
  try {
    await conversation.pin(props.conversationId, next);
  } catch (err) {
    reportError(err);
  }
}

function toggleSaved(next: boolean): void {
  if (!props.groupId) return;
  prefs.setGroupSaved(props.groupId, next);
}

async function publishNotice(): Promise<void> {
  const gid = props.groupId;
  if (!gid || !canManage.value) return;
  const content = noticeDraft.value.trim();
  if (!content) {
    ElMessage.error("公告内容不能为空");
    return;
  }
  if ([...content].length > runtime.group.noticeMaxLen) {
    ElMessage.error(`公告不能超过 ${runtime.group.noticeMaxLen} 个字符`);
    return;
  }
  try {
    await groupStore.publishNotice(gid, content);
    noticeDraft.value = "";
    ElMessage.success("公告已发布");
  } catch (err) {
    reportError(err);
  }
}

async function openInvite(): Promise<void> {
  const gid = props.groupId;
  if (!gid) return;
  if (contact.friends.length === 0) {
    try {
      await contact.fetchFriends();
    } catch {
      // 好友列表拉取失败时仍打开弹窗并提示为空
    }
  }
  inviteSelected.value = [];
  inviteVisible.value = true;
}

function toggleInvite(userId: number): void {
  const index = inviteSelected.value.indexOf(userId);
  if (index >= 0) inviteSelected.value.splice(index, 1);
  else inviteSelected.value.push(userId);
}

async function confirmInvite(): Promise<void> {
  const gid = props.groupId;
  if (!gid || inviteSelected.value.length === 0) {
    ElMessage.warning("请选择要添加的好友");
    return;
  }
  try {
    const added = await groupStore.inviteMembers(gid, inviteSelected.value);
    inviteVisible.value = false;
    await groupStore.fetchMembers(gid);
    ElMessage.success(added > 0 ? `已添加 ${added} 位成员` : "所选好友均已在群内");
  } catch (err) {
    reportError(err);
  }
}

async function onMemberClick(member: GroupMemberDTO): Promise<void> {
  if (!removing.value || !canManage.value || member.userId === auth.userId) return;
  if (member.role === GROUP_ROLE_OWNER) {
    ElMessage.warning("不能移出群主");
    return;
  }
  if (member.role === GROUP_ROLE_ADMIN && !isOwner.value) {
    ElMessage.warning("只有群主可以移出管理员");
    return;
  }
  const gid = props.groupId;
  if (!gid) return;
  try {
    await ElMessageBox.confirm(`确定将「${displayName(member)}」移出群聊？`, "移出成员", {
      type: "warning"
    });
  } catch {
    return;
  }
  try {
    await groupStore.kickMember(gid, member.userId);
    await groupStore.fetchMembers(gid);
    ElMessage.success("已移出该成员");
  } catch (err) {
    reportError(err);
  }
}

async function clearHistory(): Promise<void> {
  const convId = props.conversationId;
  if (!convId) return;
  try {
    await ElMessageBox.confirm("清空后本机将不再显示该会话的历史消息，服务端记录不受影响。", "清空聊天记录", {
      type: "warning"
    });
  } catch {
    return;
  }
  const bucket = messageStore.buckets[convId];
  const maxSeq = bucket?.maxSeq ?? conversationItem.value?.lastSeq ?? 0;
  prefs.clearConversation(convId, maxSeq);
  emit("cleared", convId);
  ElMessage.success("已清空本机聊天记录");
}

async function leaveGroup(): Promise<void> {
  const gid = props.groupId;
  if (!gid) return;
  if (isOwner.value) {
    ElMessage.warning("群主不能直接退出，请先解散群聊");
    return;
  }
  try {
    await ElMessageBox.confirm("退出后不再接收该群消息，确定退出？", "退出群聊", { type: "warning" });
  } catch {
    return;
  }
  try {
    await groupStore.leaveGroup(gid);
    clearGroupAvatarCache();
    visible.value = false;
    emit("left");
  } catch (err) {
    reportError(err);
  }
}

async function disbandGroup(): Promise<void> {
  const gid = props.groupId;
  if (!gid) return;
  try {
    await ElMessageBox.confirm("解散后群聊不可恢复，确定解散并退出？", "解散群聊", { type: "warning" });
  } catch {
    return;
  }
  try {
    await groupStore.disbandGroup(gid);
    visible.value = false;
    emit("left");
  } catch (err) {
    reportError(err);
  }
}
</script>

<template>
  <aside v-if="visible" class="chat-detail group-detail" data-testid="group-detail">
    <div class="detail-scroll">
      <div class="group-member-search">
        <BaseIcon name="search" :size="14" />
        <input
          v-model="searchKeyword"
          type="search"
          placeholder="搜索群成员"
          aria-label="搜索群成员"
          data-testid="group-member-search"
        />
      </div>

      <div class="detail-members" data-testid="detail-member-grid">
        <button
          v-for="member in filteredMembers"
          :key="member.userId"
          type="button"
          class="detail-member"
          :class="{ removing: removing && canManage && member.userId !== auth.userId }"
          :data-testid="`detail-member-${member.userId}`"
          @click="onMemberClick(member)"
        >
          <UserAvatar :user-id="member.userId" :avatar-file-id="member.avatarFileId" :name="displayName(member)" :size="44" />
          <span class="member-name">{{ displayName(member) }}</span>
        </button>
        <button
          v-if="!searchKeyword && filteredMembers.length === 0"
          type="button"
          class="detail-member group-member-empty"
        >
          <span class="member-name">暂无成员</span>
        </button>
        <button
          v-if="!searchKeyword"
          type="button"
          class="detail-member"
          data-testid="detail-member-add"
          @click="openInvite"
        >
          <span class="detail-member-add"><BaseIcon name="plus" :size="16" /></span>
          <span class="member-name">添加</span>
        </button>
        <button
          v-if="!searchKeyword && canManage"
          type="button"
          class="detail-member"
          :class="{ removing }"
          data-testid="detail-member-remove"
          @click="removing = !removing"
        >
          <span class="detail-member-add"><BaseIcon name="minus" :size="16" /></span>
          <span class="member-name">{{ removing ? "选择成员" : "移出" }}</span>
        </button>
      </div>

      <div v-if="group" class="detail-section group-meta-section">
        <button
          type="button"
          class="detail-row"
          :class="{ clickable: canManage }"
          data-testid="detail-group-name-row"
          @click="canManage && (editingName = !editingName)"
        >
          <span class="detail-row-label">群聊名称</span>
          <span class="detail-row-value" data-testid="detail-group-name">
            {{ group.name }}<BaseIcon v-if="canManage" name="chevron" :size="12" />
          </span>
        </button>
        <div v-if="editingName && canManage" class="detail-actions">
          <input
            v-model="nameDraft"
            class="detail-inline-input"
            :maxlength="runtime.group.nameMaxLen"
            data-testid="detail-group-name-input"
            @keyup.enter="saveName"
          />
          <button type="button" class="ghost-button compact" data-testid="detail-group-name-save" @click="saveName">保存</button>
        </div>

        <!-- 群头像紧跟在群聊名称下方；仅群主/管理员可更换 -->
        <div class="detail-row group-avatar-row">
          <span class="detail-row-label">群头像</span>
          <button
            v-if="canManage"
            type="button"
            class="group-avatar-edit compact"
            :aria-label="uploading ? '群头像上传中' : '更换群头像'"
            data-testid="group-avatar-button"
            @click="pickAvatar"
          >
            <GroupAvatar :group-id="group.groupId" :avatar-file-id="groupAvatarId" :name="group.name" :size="36" />
            <span class="avatar-tip">{{ uploading ? "上传中" : "更换" }}</span>
          </button>
          <span v-else class="group-avatar-readonly" data-testid="group-avatar-readonly">
            <GroupAvatar :group-id="group.groupId" :avatar-file-id="groupAvatarId" :name="group.name" :size="36" />
          </span>
          <input
            ref="avatarInput"
            class="hidden-input"
            type="file"
            accept="image/*"
            data-testid="group-avatar-input"
            @change="onAvatarChange"
          />
        </div>

        <button type="button" class="detail-row clickable" data-testid="detail-notice-row" @click="noticeVisible = true">
          <span class="detail-row-label">群公告</span>
          <span class="detail-row-value">{{ latestNotice?.content || "未设置" }}<BaseIcon name="chevron" :size="12" /></span>
        </button>
        <div class="detail-row">
          <span class="detail-row-label">备注</span>
          <input
            v-if="editingRemark"
            v-model="remark"
            class="detail-inline-input"
            maxlength="32"
            placeholder="群聊的备注仅自己可见"
            data-testid="detail-remark-input"
            @keyup.enter="saveRemark"
            @blur="saveRemark"
          />
          <button v-else type="button" class="detail-row-value" data-testid="detail-remark-edit" @click="editingRemark = true">
            {{ remark || "群聊的备注仅自己可见" }}
          </button>
        </div>
        <div class="detail-row">
          <span class="detail-row-label">我在本群的昵称</span>
          <span class="detail-row-value" data-testid="detail-my-nickname">
            {{ meMember?.nicknameInGroup || auth.user?.nickname || auth.user?.account }}
          </span>
        </div>
        <button type="button" class="detail-row clickable" data-testid="detail-history-row" @click="openFiles">
          <span class="detail-row-label">聊天记录</span>
          <span class="detail-row-value"><BaseIcon name="chevron" :size="12" /></span>
        </button>
      </div>

      <div class="detail-section">
        <div class="detail-row">
          <span class="detail-row-label">显示群成员昵称</span>
          <WxSwitch
            :model-value="prefs.prefs.showSenderName"
            aria-label="显示群成员昵称"
            data-testid="detail-switch-sender-name"
            @update:model-value="prefs.setShowSenderName"
          />
        </div>
        <div class="detail-row">
          <span class="detail-row-label">消息免打扰</span>
          <WxSwitch
            :model-value="muted"
            aria-label="消息免打扰"
            data-testid="detail-switch-mute"
            @update:model-value="toggleMute"
          />
        </div>
        <div class="detail-row">
          <span class="detail-row-label">置顶聊天</span>
          <WxSwitch
            :model-value="pinned"
            aria-label="置顶聊天"
            data-testid="detail-switch-pin"
            @update:model-value="togglePin"
          />
        </div>
        <div class="detail-row">
          <span class="detail-row-label">保存到通讯录</span>
          <WxSwitch
            :model-value="savedToContacts"
            aria-label="保存到通讯录"
            data-testid="detail-switch-save-contacts"
            @update:model-value="toggleSaved"
          />
        </div>
      </div>

      <div class="detail-danger-group">
        <button type="button" class="detail-danger" data-testid="detail-clear-history" @click="clearHistory">清空聊天记录</button>
        <button v-if="!isOwner" type="button" class="detail-danger" data-testid="detail-leave-group" @click="leaveGroup">退出群聊</button>
        <button v-else type="button" class="detail-danger" data-testid="detail-disband-group" @click="disbandGroup">解散群聊</button>
      </div>
    </div>

    <ElDialog v-model="noticeVisible" title="群公告" width="420px" data-testid="notice-dialog">
      <div class="notice-list" data-testid="detail-notice-list">
        <div v-for="notice in groupStore.notices" :key="notice.noticeId" class="notice-item">
          <div>{{ notice.content }}</div>
          <small>{{ new Date(notice.createdAt).toLocaleString() }}</small>
        </div>
        <div v-if="groupStore.notices.length === 0" class="empty-hint">暂无公告</div>
      </div>
      <textarea
        v-if="canManage"
        v-model="noticeDraft"
        class="detail-inline-input notice-textarea"
        rows="3"
        :maxlength="runtime.group.noticeMaxLen"
        placeholder="发布新的群公告"
        data-testid="detail-notice-input"
      />
      <template #footer>
        <button type="button" class="ghost-button" @click="noticeVisible = false">关闭</button>
        <button v-if="canManage" type="button" class="primary-button" data-testid="detail-notice-publish" @click="publishNotice">发布</button>
      </template>
    </ElDialog>

    <ElDialog v-model="inviteVisible" title="添加群成员" width="360px" data-testid="invite-dialog">
      <div class="invite-friends" data-testid="invite-candidates">
        <button
          v-for="friend in inviteCandidates"
          :key="friend.userId"
          type="button"
          class="invite-friend"
          :class="{ selected: inviteSelected.includes(friend.userId) }"
          :data-testid="`invite-friend-${friend.userId}`"
          @click="toggleInvite(friend.userId)"
        >
          <UserAvatar :user-id="friend.userId" :avatar-file-id="friend.avatarFileId" :name="friend.alias || friend.nickname" :size="32" />
          <span class="invite-name">{{ friend.alias || friend.nickname || friend.account }}</span>
          <BaseIcon v-if="inviteSelected.includes(friend.userId)" name="check" :size="14" />
        </button>
        <div v-if="inviteCandidates.length === 0" class="empty-hint">没有可添加的好友</div>
      </div>
      <template #footer>
        <button type="button" class="ghost-button" @click="inviteVisible = false">取消</button>
        <button type="button" class="primary-button" data-testid="invite-confirm" @click="confirmInvite">确定</button>
      </template>
    </ElDialog>
  </aside>
</template>

<style scoped>
.group-member-search {
  display: flex;
  align-items: center;
  gap: 6px;
  height: 32px;
  padding: 0 10px;
  margin-bottom: 14px;
  border-radius: 6px;
  background: #ececec;
  color: #999;
}

.group-member-search input {
  flex: 1;
  min-width: 0;
  border: none;
  outline: none;
  background: transparent;
  font-size: 13px;
  color: #333;
}

.group-member-empty {
  grid-column: 1 / -1;
  cursor: default;
}

.group-avatar-row {
  gap: 8px;
}

.group-avatar-edit.compact {
  width: 36px;
  height: 36px;
  border-radius: 16%;
}

.group-avatar-readonly {
  display: inline-flex;
  width: 36px;
  height: 36px;
  border-radius: 16%;
  overflow: hidden;
}

.detail-member.removing .detail-member-add {
  color: var(--danger);
  border-color: var(--danger);
}

.detail-member.removing {
  cursor: pointer;
}

.detail-danger-group {
  margin-top: 4px;
}

.notice-textarea {
  width: 100%;
  height: auto;
  margin-top: 10px;
  padding: 8px;
  resize: vertical;
  font-family: inherit;
}

.notice-item small {
  color: #999;
}

.invite-friends {
  display: flex;
  flex-direction: column;
  gap: 4px;
  max-height: 320px;
  overflow-y: auto;
}

.invite-friend {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 6px 8px;
  border: none;
  border-radius: 6px;
  background: transparent;
  font-size: 13px;
  text-align: left;
}

.invite-friend:hover {
  background: #f5f5f5;
}

.invite-friend.selected {
  background: #eef6ee;
  color: var(--accent);
}

.invite-name {
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>
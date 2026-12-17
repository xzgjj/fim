<script setup lang="ts">
import {
  ElButton,
  ElDialog,
  ElDrawer,
  ElInput,
  ElMessage,
  ElMessageBox,
  ElOption,
  ElSelect,
  ElSwitch,
  ElTabPane,
  ElTabs,
  ElTag
} from "element-plus";
import { computed, ref, watch } from "vue";

import GroupMemberItem from "@/components/group/GroupMemberItem.vue";
import { runtime } from "@/config/runtime";
import { useAuthStore } from "@/stores/auth";
import { useContactStore } from "@/stores/contact";
import { useGroupStore } from "@/stores/group";
import {
  GROUP_ROLE_ADMIN,
  GROUP_ROLE_OWNER,
  GROUP_ROLE_USER,
  JOIN_REQUEST_PENDING,
  type GroupMemberDTO
} from "@/types/social";
import { debounce } from "@/utils/debounce";
import { errorMessage } from "@/utils/error";

const props = defineProps<{
  modelValue: boolean;
  groupId: number | null;
}>();

const emit = defineEmits<{
  (e: "update:modelValue", value: boolean): void;
  (e: "left"): void;
}>();

const auth = useAuthStore();
const groupStore = useGroupStore();
const contact = useContactStore();

const activeTab = ref("info");
const memberKeyword = ref("");
const inviteVisible = ref(false);
const inviteUserIds = ref<number[]>([]);
const noticeContent = ref("");
const editName = ref("");

const visible = computed({
  get: () => props.modelValue,
  set: (value: boolean) => emit("update:modelValue", value)
});
const group = computed(() => groupStore.currentGroup);
const isOwner = computed(() => group.value?.myRole === GROUP_ROLE_OWNER);
const canManage = computed(
  () => group.value?.myRole === GROUP_ROLE_OWNER || group.value?.myRole === GROUP_ROLE_ADMIN
);
const meMember = computed<GroupMemberDTO>(() => {
  const found = groupStore.members.find((m) => m.userId === auth.userId);
  if (found) return found;
  return {
    groupId: props.groupId ?? 0,
    userId: auth.userId,
    account: "",
    nickname: auth.user?.nickname ?? "",
    role: group.value?.myRole ?? GROUP_ROLE_USER,
    status: 0,
    muteUntil: 0,
    nicknameInGroup: "",
    joinedAt: 0
  };
});
const pendingRequests = computed(() => groupStore.joinRequests.filter((r) => r.status === JOIN_REQUEST_PENDING));

async function load(): Promise<void> {
  const id = props.groupId;
  if (!props.modelValue || !id) return;
  activeTab.value = "info";
  memberKeyword.value = "";
  try {
    await groupStore.fetchGroup(id);
    editName.value = groupStore.currentGroup?.name ?? "";
    await Promise.all([groupStore.fetchMembers(id), groupStore.fetchNotices(id)]);
    if (groupStore.canManageCurrent) await groupStore.fetchJoinRequests("received");
  } catch (err) {
    ElMessage.error(errorMessage(-1, err instanceof Error ? err.message : ""));
  }
}

watch(() => [props.modelValue, props.groupId] as const, () => void load());

const searchMembersDebounced = debounce((keyword: string) => {
  const id = props.groupId;
  if (!id) return;
  void groupStore.fetchMembers(id, keyword).catch((err: unknown) => {
    ElMessage.error(errorMessage(-1, err instanceof Error ? err.message : ""));
  });
}, runtime.ui.interactionDebounceMs);

function onMemberSearch(value: string): void {
  memberKeyword.value = value;
  searchMembersDebounced(value);
}

function reportError(err: unknown): void {
  ElMessage.error(errorMessage(-1, err instanceof Error ? err.message : ""));
}

async function saveGroupInfo(): Promise<void> {
  const id = props.groupId;
  if (!id) return;
  const name = editName.value.trim();
  if (!name) {
    ElMessage.error("群名称不能为空");
    return;
  }
  if (name.length > runtime.group.nameMaxLen) {
    ElMessage.error(`群名称不能超过 ${runtime.group.nameMaxLen} 个字符`);
    return;
  }
  try {
    await groupStore.updateGroup(id, { name });
    ElMessage.success("群资料已更新");
  } catch (err) {
    reportError(err);
  }
}

async function toggleMuteAll(enabled: boolean): Promise<void> {
  const id = props.groupId;
  if (!id) return;
  try {
    await groupStore.setMuteAll(id, enabled);
    ElMessage.success(enabled ? "已开启全员禁言" : "已关闭全员禁言");
  } catch (err) {
    reportError(err);
  }
}

async function openInvite(): Promise<void> {
  if (contact.friends.length === 0) {
    await contact.fetchFriends().catch(() => undefined);
  }
  inviteUserIds.value = [];
  inviteVisible.value = true;
}

async function confirmInvite(): Promise<void> {
  const id = props.groupId;
  if (!id) return;
  const ids = inviteUserIds.value;
  if (ids.length === 0) {
    ElMessage.error("请选择要邀请的好友");
    return;
  }
  const total = (group.value?.memberCount ?? 0) + ids.length;
  if (total > runtime.group.maxMember) {
    ElMessage.error(`群成员不能超过 ${runtime.group.maxMember} 人`);
    return;
  }
  try {
    const added = await groupStore.inviteMembers(id, ids);
    inviteVisible.value = false;
    ElMessage.success(`已邀请 ${added} 位成员`);
  } catch (err) {
    reportError(err);
  }
}

async function handleJoin(requestId: number, action: "accept" | "reject"): Promise<void> {
  try {
    await groupStore.handleJoinRequest(requestId, action);
    ElMessage.success(action === "accept" ? "已同意入群申请" : "已拒绝入群申请");
  } catch (err) {
    reportError(err);
  }
}

async function publishNotice(): Promise<void> {
  const id = props.groupId;
  if (!id) return;
  const content = noticeContent.value.trim();
  if (!content) {
    ElMessage.error("公告内容不能为空");
    return;
  }
  if (content.length > runtime.group.noticeMaxLen) {
    ElMessage.error(`公告不能超过 ${runtime.group.noticeMaxLen} 个字符`);
    return;
  }
  try {
    await groupStore.publishNotice(id, content);
    noticeContent.value = "";
    ElMessage.success("公告已发布");
  } catch (err) {
    reportError(err);
  }
}

async function leaveGroup(): Promise<void> {
  const id = props.groupId;
  if (!id) return;
  if (isOwner.value) {
    ElMessage.warning("群主不能退出群聊，请先解散群聊");
    return;
  }
  try {
    await ElMessageBox.confirm("确定退出该群聊？", "退出群聊", { type: "warning" });
  } catch {
    return;
  }
  try {
    await groupStore.leaveGroup(id);
    ElMessage.success("已退出群聊");
    visible.value = false;
    emit("left");
  } catch (err) {
    reportError(err);
  }
}

async function disbandGroup(): Promise<void> {
  const id = props.groupId;
  if (!id) return;
  try {
    await ElMessageBox.confirm("解散后群聊将不可恢复，确定解散？", "解散群聊", { type: "warning" });
  } catch {
    return;
  }
  try {
    await groupStore.disbandGroup(id);
    ElMessage.success("群聊已解散");
    visible.value = false;
    emit("left");
  } catch (err) {
    reportError(err);
  }
}
</script>

<template>
  <ElDrawer v-model="visible" title="群管理" size="480px" data-testid="group-manage-drawer">
    <div v-if="group" class="group-drawer">
      <div class="group-drawer-head">
        <strong data-testid="drawer-group-name">{{ group.name }}</strong>
        <span class="group-no">群号 {{ group.groupNo }}</span>
        <ElTag v-if="group.status === 1" type="info" size="small">已解散</ElTag>
        <ElTag v-else-if="group.status === 2" type="danger" size="small">已封禁</ElTag>
      </div>
      <ElTabs v-model="activeTab">
        <ElTabPane label="群资料" name="info">
          <div class="drawer-section">
            <div>我的角色：{{ group.myRole === GROUP_ROLE_OWNER ? "群主" : group.myRole === GROUP_ROLE_ADMIN ? "管理员" : "成员" }}</div>
            <div>成员数：{{ group.memberCount }} / {{ group.maxMember }}</div>
            <div v-if="group.muteUntil > 0">我的禁言截止：{{ new Date(group.muteUntil).toLocaleString() }}</div>
            <div v-if="canManage" class="inline-form">
              <ElInput v-model="editName" :maxlength="runtime.group.nameMaxLen" placeholder="群名称" data-testid="group-name-input" />
              <ElButton type="primary" data-testid="save-group-info" @click="saveGroupInfo">保存</ElButton>
            </div>
            <div v-if="canManage" class="inline-form">
              <span>全员禁言</span>
              <ElSwitch :model-value="group.muteAll" data-testid="mute-all-switch" @change="(v: string | number | boolean) => toggleMuteAll(Boolean(v))" />
            </div>
            <ElButton v-if="canManage" data-testid="open-invite" @click="openInvite">邀请成员</ElButton>
            <div class="danger-zone">
              <ElButton v-if="!isOwner" type="warning" plain data-testid="leave-group" @click="leaveGroup">退出群聊</ElButton>
              <ElButton v-else disabled data-testid="leave-group-owner">群主不能退群</ElButton>
              <ElButton v-if="isOwner" type="danger" data-testid="disband-group" @click="disbandGroup">解散群聊</ElButton>
            </div>
          </div>
        </ElTabPane>
        <ElTabPane label="群成员" name="members">
          <ElInput
            :model-value="memberKeyword"
            placeholder="搜索成员"
            clearable
            data-testid="member-search"
            @update:model-value="onMemberSearch"
          />
          <div class="member-list" data-testid="member-list">
            <GroupMemberItem
              v-for="member in groupStore.members"
              :key="member.userId"
              :member="member"
              :me="meMember"
              @changed="void groupStore.fetchMembers(group!.groupId)"
            />
            <div v-if="groupStore.members.length === 0" class="empty-hint">暂无成员</div>
          </div>
        </ElTabPane>
        <ElTabPane v-if="canManage" label="群申请" name="requests">
          <div class="request-list" data-testid="join-request-list">
            <div v-for="req in pendingRequests" :key="req.requestId" class="request-item">
              <div class="request-main">
                <strong>{{ req.nickname || req.account }}</strong>
                <span>{{ req.message || "申请加入群聊" }}</span>
              </div>
              <div class="request-actions">
                <ElButton size="small" type="primary" data-testid="accept-join" @click="handleJoin(req.requestId, 'accept')">同意</ElButton>
                <ElButton size="small" data-testid="reject-join" @click="handleJoin(req.requestId, 'reject')">拒绝</ElButton>
              </div>
            </div>
            <div v-if="pendingRequests.length === 0" class="empty-hint">暂无待处理申请</div>
          </div>
        </ElTabPane>
        <ElTabPane label="群公告" name="notices">
          <div v-if="canManage" class="notice-editor">
            <ElInput
              v-model="noticeContent"
              type="textarea"
              :rows="3"
              :maxlength="runtime.group.noticeMaxLen"
              placeholder="输入群公告"
              data-testid="notice-input"
            />
            <ElButton type="primary" data-testid="publish-notice" @click="publishNotice">发布公告</ElButton>
          </div>
          <div class="notice-list" data-testid="notice-list">
            <div v-for="notice in groupStore.notices" :key="notice.noticeId" class="notice-item">
              <div>{{ notice.content }}</div>
              <small>{{ new Date(notice.createdAt).toLocaleString() }}</small>
            </div>
            <div v-if="groupStore.notices.length === 0" class="empty-hint">暂无公告</div>
          </div>
        </ElTabPane>
      </ElTabs>
      <ElDialog v-model="inviteVisible" title="邀请成员" width="360px">
        <ElSelect v-model="inviteUserIds" multiple placeholder="选择好友" style="width: 100%" data-testid="invite-select">
          <ElOption
            v-for="friend in contact.friends"
            :key="friend.userId"
            :label="friend.alias || friend.nickname || friend.account"
            :value="friend.userId"
          />
        </ElSelect>
        <template #footer>
          <ElButton @click="inviteVisible = false">取消</ElButton>
          <ElButton type="primary" data-testid="confirm-invite" @click="confirmInvite">邀请</ElButton>
        </template>
      </ElDialog>
    </div>
  </ElDrawer>
</template>
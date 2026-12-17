<script setup lang="ts">
import { ElButton, ElDialog, ElDropdown, ElDropdownItem, ElDropdownMenu, ElInputNumber, ElMessage, ElMessageBox, ElTag } from "element-plus";
import { computed, ref } from "vue";

import { runtime } from "@/config/runtime";
import { useGroupStore } from "@/stores/group";
import {
  GROUP_ROLE_ADMIN,
  GROUP_ROLE_OWNER,
  GROUP_ROLE_USER,
  type GroupMemberDTO
} from "@/types/social";
import { errorMessage } from "@/utils/error";

const props = defineProps<{
  member: GroupMemberDTO;
  me: GroupMemberDTO;
}>();

const emit = defineEmits<{ (e: "changed"): void }>();
const groupStore = useGroupStore();
const muteDialogVisible = ref(false);
const muteMinutes = ref(10);

const canManage = computed(
  () =>
    (props.me.role === GROUP_ROLE_OWNER || props.me.role === GROUP_ROLE_ADMIN) &&
    props.member.role !== GROUP_ROLE_OWNER &&
    !(props.me.role === GROUP_ROLE_ADMIN && props.member.role === GROUP_ROLE_ADMIN)
);
const canSetRole = computed(
  () => props.me.role === GROUP_ROLE_OWNER && props.member.userId !== props.me.userId
);
const showMenu = computed(() => canManage.value || canSetRole.value);

function reportError(err: unknown): void {
  ElMessage.error(errorMessage(-1, err instanceof Error ? err.message : ""));
}

async function promote(): Promise<void> {
  try {
    await groupStore.setRole(props.member.groupId, props.member.userId, GROUP_ROLE_ADMIN);
    ElMessage.success("已设为管理员");
    emit("changed");
  } catch (err) {
    reportError(err);
  }
}

async function demote(): Promise<void> {
  try {
    await ElMessageBox.confirm(`确定取消 ${props.member.nickname} 的管理员身份？`, "取消管理员", { type: "warning" });
  } catch {
    return;
  }
  try {
    await groupStore.setRole(props.member.groupId, props.member.userId, GROUP_ROLE_USER);
    ElMessage.success("已取消管理员");
    emit("changed");
  } catch (err) {
    reportError(err);
  }
}

function openMuteDialog(): void {
  muteMinutes.value = Math.min(10, runtime.group.muteMaxMinutes);
  muteDialogVisible.value = true;
}

async function confirmMute(): Promise<void> {
  const minutes = muteMinutes.value;
  if (!Number.isInteger(minutes) || minutes < 0 || minutes > runtime.group.muteMaxMinutes) {
    ElMessage.error(`禁言时长需在 0 到 ${runtime.group.muteMaxMinutes} 分钟之间`);
    return;
  }
  try {
    if (minutes === 0) {
      await groupStore.muteMember(props.member.groupId, props.member.userId, false, 0);
      ElMessage.success("已解除禁言");
    } else {
      await groupStore.muteMember(props.member.groupId, props.member.userId, true, minutes);
      ElMessage.success("已更新禁言状态");
    }
    muteDialogVisible.value = false;
    emit("changed");
  } catch (err) {
    reportError(err);
  }
}

async function unmute(): Promise<void> {
  try {
    await groupStore.muteMember(props.member.groupId, props.member.userId, false, 0);
    ElMessage.success("已解除禁言");
    emit("changed");
  } catch (err) {
    reportError(err);
  }
}

async function kick(): Promise<void> {
  try {
    await ElMessageBox.confirm(`确定将 ${props.member.nickname} 移出群聊？`, "踢出成员", { type: "warning" });
  } catch {
    return;
  }
  try {
    await groupStore.kickMember(props.member.groupId, props.member.userId);
    ElMessage.success("已移出群聊");
    emit("changed");
  } catch (err) {
    reportError(err);
  }
}
</script>

<template>
  <div class="member-row" data-testid="group-member-item" :data-user-id="member.userId">
    <div class="member-main">
      <span class="name">{{ member.nicknameInGroup || member.nickname || member.account }}</span>
      <ElTag v-if="member.role === GROUP_ROLE_OWNER" type="danger" size="small">群主</ElTag>
      <ElTag v-else-if="member.role === GROUP_ROLE_ADMIN" type="warning" size="small">管理员</ElTag>
      <ElTag v-if="member.muteUntil > 0" type="info" size="small">已禁言</ElTag>
    </div>
    <ElDropdown v-if="showMenu" trigger="click">
      <ElButton text size="small" data-testid="member-menu">更多</ElButton>
      <template #dropdown>
        <ElDropdownMenu>
          <ElDropdownItem v-if="canSetRole && member.role === GROUP_ROLE_USER" @click="promote">设为管理员</ElDropdownItem>
          <ElDropdownItem v-if="canSetRole && member.role === GROUP_ROLE_ADMIN" @click="demote">取消管理员</ElDropdownItem>
          <ElDropdownItem v-if="canManage && member.muteUntil > 0" @click="unmute">解除禁言</ElDropdownItem>
          <ElDropdownItem v-if="canManage" @click="openMuteDialog">禁言</ElDropdownItem>
          <ElDropdownItem v-if="canManage" divided @click="kick">移出群聊</ElDropdownItem>
        </ElDropdownMenu>
      </template>
    </ElDropdown>
    <ElDialog v-model="muteDialogVisible" title="禁言成员" width="320px">
      <div class="mute-dialog-body">
        <span>禁言时长（分钟，0 表示解除）</span>
        <ElInputNumber v-model="muteMinutes" :min="0" :max="runtime.group.muteMaxMinutes" />
      </div>
      <template #footer>
        <ElButton @click="muteDialogVisible = false">取消</ElButton>
        <ElButton type="primary" data-testid="confirm-mute" @click="confirmMute">确定</ElButton>
      </template>
    </ElDialog>
  </div>
</template>
<script setup lang="ts">
import { t } from "@/i18n/locales";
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
    ElMessage.success(t("已设为管理员"));
    emit("changed");
  } catch (err) {
    reportError(err);
  }
}

async function demote(): Promise<void> {
  try {
    await ElMessageBox.confirm(t("确定取消 {name} 的管理员身份？", { name: props.member.nickname }), t("取消管理员"), { type: "warning" });
  } catch {
    return;
  }
  try {
    await groupStore.setRole(props.member.groupId, props.member.userId, GROUP_ROLE_USER);
    ElMessage.success(t("已取消管理员"));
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
    ElMessage.error(t("禁言时长需在 0 到 {max} 分钟之间", { max: runtime.group.muteMaxMinutes }));
    return;
  }
  try {
    if (minutes === 0) {
      await groupStore.muteMember(props.member.groupId, props.member.userId, false, 0);
      ElMessage.success(t("已解除禁言"));
    } else {
      await groupStore.muteMember(props.member.groupId, props.member.userId, true, minutes);
      ElMessage.success(t("已更新禁言状态"));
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
    ElMessage.success(t("已解除禁言"));
    emit("changed");
  } catch (err) {
    reportError(err);
  }
}

async function kick(): Promise<void> {
  try {
    await ElMessageBox.confirm(t("确定将 {name} 移出群聊？", { name: props.member.nickname }), t("踢出成员"), { type: "warning" });
  } catch {
    return;
  }
  try {
    await groupStore.kickMember(props.member.groupId, props.member.userId);
    ElMessage.success(t("已移出群聊"));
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
      <ElTag v-if="member.role === GROUP_ROLE_OWNER" type="danger" size="small">{{ $t("群主") }}</ElTag>
      <ElTag v-else-if="member.role === GROUP_ROLE_ADMIN" type="warning" size="small">{{ $t("管理员") }}</ElTag>
      <ElTag v-if="member.muteUntil > 0" type="info" size="small">{{ $t("已禁言") }}</ElTag>
    </div>
    <ElDropdown v-if="showMenu" trigger="click">
      <ElButton text size="small" data-testid="member-menu">{{ $t("更多") }}</ElButton>
      <template #dropdown>
        <ElDropdownMenu>
          <ElDropdownItem v-if="canSetRole && member.role === GROUP_ROLE_USER" @click="promote">{{ $t("设为管理员") }}</ElDropdownItem>
          <ElDropdownItem v-if="canSetRole && member.role === GROUP_ROLE_ADMIN" @click="demote">{{ $t("取消管理员") }}</ElDropdownItem>
          <ElDropdownItem v-if="canManage && member.muteUntil > 0" @click="unmute">{{ $t("解除禁言") }}</ElDropdownItem>
          <ElDropdownItem v-if="canManage" @click="openMuteDialog">{{ $t("禁言") }}</ElDropdownItem>
          <ElDropdownItem v-if="canManage" divided @click="kick">{{ $t("移出群聊") }}</ElDropdownItem>
        </ElDropdownMenu>
      </template>
    </ElDropdown>
    <ElDialog v-model="muteDialogVisible" :title="$t('禁言成员')" width="320px">
      <div class="mute-dialog-body">
        <span>{{ $t("禁言时长（分钟，0 表示解除）") }}</span>
        <ElInputNumber v-model="muteMinutes" :min="0" :max="runtime.group.muteMaxMinutes" />
      </div>
      <template #footer>
        <ElButton @click="muteDialogVisible = false">{{ $t("取消") }}</ElButton>
        <ElButton type="primary" data-testid="confirm-mute" @click="confirmMute">{{ $t("确定") }}</ElButton>
      </template>
    </ElDialog>
  </div>
</template>
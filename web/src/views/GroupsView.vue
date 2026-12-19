<script setup lang="ts">
import {
  ElButton,
  ElDialog,
  ElInput,
  ElMessage,
  ElOption,
  ElSelect,
  ElTabPane,
  ElTabs,
  ElTag
} from "element-plus";
import { computed, onMounted, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";

import AppNav from "@/components/AppNav.vue";
import BaseIcon from "@/components/BaseIcon.vue";
import GroupManageDrawer from "@/components/group/GroupManageDrawer.vue";
import UserAvatar from "@/components/UserAvatar.vue";
import { runtime } from "@/config/runtime";
import { useAuthStore } from "@/stores/auth";
import { useContactStore } from "@/stores/contact";
import { useConversationStore } from "@/stores/conversation";
import { useGroupStore } from "@/stores/group";
import { usePreferencesStore } from "@/stores/preferences";
import {
  GROUP_ROLE_ADMIN,
  GROUP_ROLE_OWNER,
  GROUP_STATUS_ACTIVE,
  GROUP_STATUS_DISBANDED,
  type GroupDTO
} from "@/types/social";
import { debounce } from "@/utils/debounce";
import { errorMessage } from "@/utils/error";

const auth = useAuthStore();
const contact = useContactStore();
const conversation = useConversationStore();
const groupStore = useGroupStore();
const prefs = usePreferencesStore();
const router = useRouter();
const route = useRoute();

const activeTab = ref<"created" | "joined">("created");
const searchKeyword = ref("");
const pageError = ref("");
const createVisible = ref(false);
const createName = ref("");
const createMemberIds = ref<number[]>([]);
const joinVisible = ref(false);
const joinTarget = ref<GroupDTO | null>(null);
const joinMessage = ref("");
const manageVisible = ref(false);
const manageGroupId = ref<number | null>(null);
const selectedGroupId = ref<number | null>(null);

// 「保存到通讯录」关闭的群不再出现在「我加入的群」中（仍保留在会话列表）。
const currentList = computed(() =>
  activeTab.value === "created"
    ? groupStore.mineCreated
    : groupStore.mineJoined.filter((g) => prefs.isGroupSaved(g.groupId))
);
const selectedGroup = computed(
  () => currentList.value.find((g) => g.groupId === selectedGroupId.value) ?? currentList.value[0] ?? null
);
const searchResults = computed(() => groupStore.searchResults);
const availableFriends = computed(() => contact.friends);

function reportError(err: unknown): void {
  ElMessage.error(errorMessage(-1, err instanceof Error ? err.message : ""));
}

function roleLabel(role: number): string {
  if (role === GROUP_ROLE_OWNER) return "群主";
  if (role === GROUP_ROLE_ADMIN) return "管理员";
  return "群成员";
}

function statusLabel(status: number): string {
  if (status === GROUP_STATUS_DISBANDED) return "已解散";
  if (status === GROUP_STATUS_ACTIVE) return "";
  return "已封禁";
}

async function enterGroup(group: GroupDTO): Promise<void> {
  if (group.status !== GROUP_STATUS_ACTIVE) {
    ElMessage.warning(group.status === GROUP_STATUS_DISBANDED ? "群已解散，无法进入" : "群已被封禁，无法进入");
    return;
  }
  const convId = group.conversationId;
  if (!convId) {
    ElMessage.warning("群会话尚未就绪");
    return;
  }
  try {
    await conversation.fetchList(true);
  } catch {
    // Entering the chat still works when the list refresh fails.
  }
  if (!conversation.list.some((c) => c.id === convId)) {
    conversation.upsertConversation({
      id: convId,
      type: 2,
      groupId: group.groupId,
      group: { id: group.groupId, name: group.name, avatarFileId: group.avatarFileId }
    });
  }
  conversation.select(convId);
  await router.push({ name: "chat", query: { conversationId: String(convId) } });
}

const runGroupSearch = debounce((keyword: string) => {
  void groupStore.searchGroups(keyword).catch((err: unknown) => reportError(err));
}, runtime.ui.interactionDebounceMs);

function onGroupSearchInput(value: string): void {
  searchKeyword.value = value;
  runGroupSearch(value);
}

async function openCreateDialog(): Promise<void> {
  createName.value = "";
  createMemberIds.value = [];
  if (contact.friends.length === 0) {
    await contact.fetchFriends().catch(() => undefined);
  }
  createVisible.value = true;
}

async function confirmCreate(): Promise<void> {
  const name = createName.value.trim();
  if (!name) {
    ElMessage.error("群名称不能为空");
    return;
  }
  if (name.length > runtime.group.nameMaxLen) {
    ElMessage.error(`群名称不能超过 ${runtime.group.nameMaxLen} 个字符`);
    return;
  }
  const total = 1 + createMemberIds.value.length;
  if (total > runtime.group.maxMember) {
    ElMessage.error(`群成员不能超过 ${runtime.group.maxMember} 人`);
    return;
  }
  try {
    const created = await groupStore.createGroup(name, createMemberIds.value);
    createVisible.value = false;
    ElMessage.success("群聊创建成功");
    if (created) await enterGroup(created);
  } catch (err) {
    reportError(err);
  }
}

function openJoinDialog(group: GroupDTO): void {
  joinTarget.value = group;
  joinMessage.value = "";
  joinVisible.value = true;
}

async function confirmJoin(): Promise<void> {
  const target = joinTarget.value;
  if (!target) return;
  try {
    await groupStore.applyJoin(target.groupId, joinMessage.value.trim());
    joinVisible.value = false;
    ElMessage.success("申请已发送，等待审批");
  } catch (err) {
    reportError(err);
  }
}

function openManage(group: GroupDTO): void {
  manageGroupId.value = group.groupId;
  manageVisible.value = true;
}

async function onLeftGroup(): Promise<void> {
  manageVisible.value = false;
  await Promise.all([groupStore.fetchMine("created"), groupStore.fetchMine("joined")]).catch(() => undefined);
}

watch(
  () => groupStore.lastDisbandedGroupId,
  (groupId) => {
    if (groupId !== null && manageGroupId.value === groupId) {
      manageVisible.value = false;
      ElMessage.warning("群已解散");
    }
  }
);

onMounted(() => {
  void (async () => {
    if (!auth.isAuthenticated) {
      await router.replace({ name: "login" });
      return;
    }
    try {
      await Promise.all([groupStore.fetchMine("created"), groupStore.fetchMine("joined")]);
    } catch (err) {
      pageError.value = errorMessage(-1, err instanceof Error ? err.message : "");
    }
    if (route.query.create === "1") {
      await openCreateDialog();
    }
  })();
});
</script>

<template>
  <div class="social-page groups-page" data-testid="groups-view">
    <div class="shell-layout">
      <AppNav />
      <section class="social-panel">
        <div class="panel-header">
          <strong>群聊</strong>
          <button type="button" class="primary-button compact" data-testid="create-group" @click="openCreateDialog">
            <BaseIcon name="plus" :size="15" />
            发起群聊
          </button>
        </div>
        <div v-if="pageError" class="login-error" data-testid="groups-error">{{ pageError }}</div>
        <div class="group-search-box">
          <div class="pane-search">
            <BaseIcon name="search" :size="15" />
            <ElInput
              :model-value="searchKeyword"
              placeholder="搜索群名称/群号"
              clearable
              data-testid="group-search-input"
              @update:model-value="onGroupSearchInput"
            />
          </div>
          <div v-if="searchKeyword.trim()" class="search-results" data-testid="group-search-results">
            <div v-for="group in searchResults" :key="group.groupId" class="group-row" data-testid="group-search-item">
              <div class="group-main">
                <UserAvatar :group="true" :name="group.name" :size="40" />
                <div class="friend-text">
                  <strong>{{ group.name }}</strong>
                  <div class="sub-text">群号 {{ group.groupNo }} · {{ group.memberCount }} 人</div>
                </div>
              </div>
              <button
                type="button"
                class="row-action-button"
                title="申请加入"
                aria-label="申请加入"
                data-testid="apply-join-group"
                @click="openJoinDialog(group)"
              >
                <BaseIcon name="plus" :size="17" />
              </button>
            </div>
            <div v-if="searchResults.length === 0" class="empty-hint">未找到群组</div>
          </div>
        </div>

        <ElTabs v-model="activeTab" class="social-tabs group-tabs">
          <ElTabPane label="我创建的群" name="created" />
          <ElTabPane label="我加入的群" name="joined" />
        </ElTabs>
        <div class="social-section group-list">
          <div
            v-for="group in currentList"
            :key="group.groupId"
            class="group-row selectable"
            :class="{ selected: selectedGroup?.groupId === group.groupId }"
            data-testid="group-item"
            @click="selectedGroupId = group.groupId"
          >
            <div class="group-main">
              <UserAvatar :group="true" :name="group.name" :size="40" />
              <div class="friend-text">
                <strong>{{ group.name }}</strong>
                <div class="sub-text">群号 {{ group.groupNo }} · {{ group.memberCount }}/{{ group.maxMember }} 人</div>
                <div class="group-tags">
                  <ElTag size="small" effect="plain">{{ roleLabel(group.myRole) }}</ElTag>
                  <ElTag v-if="group.status !== GROUP_STATUS_ACTIVE" type="danger" size="small">{{ statusLabel(group.status) }}</ElTag>
                  <ElTag v-if="group.muteAll" type="info" size="small">全员禁言</ElTag>
                </div>
              </div>
            </div>
            <div class="group-actions" @click.stop>
              <button
                type="button"
                class="row-action-button"
                title="进入群聊"
                aria-label="进入群聊"
                :disabled="group.status !== GROUP_STATUS_ACTIVE"
                data-testid="enter-group"
                @click="enterGroup(group)"
              >
                <BaseIcon name="chat" :size="17" />
              </button>
              <button
                type="button"
                class="row-action-button"
                title="管理群聊"
                aria-label="管理群聊"
                data-testid="manage-group"
                @click="openManage(group)"
              >
                <BaseIcon name="more" :size="17" />
              </button>
            </div>
          </div>
          <div v-if="currentList.length === 0" class="empty-hint">
            {{ activeTab === "created" ? "还没有创建的群聊" : "还没有加入的群聊" }}
          </div>
        </div>
      </section>

      <main class="social-main group-detail" data-testid="group-detail">
        <template v-if="selectedGroup">
          <div class="contact-card group-card">
            <UserAvatar :group="true" :name="selectedGroup.name" :size="84" />
            <h2>{{ selectedGroup.name }}</h2>
            <div class="contact-account">群号：{{ selectedGroup.groupNo }}</div>
            <div class="contact-meta">{{ selectedGroup.memberCount }} / {{ selectedGroup.maxMember }} 人 · {{ roleLabel(selectedGroup.myRole) }}</div>
            <div class="contact-card-actions">
              <button
                type="button"
                class="primary-button"
                :disabled="selectedGroup.status !== GROUP_STATUS_ACTIVE"
                data-testid="detail-enter-group"
                @click="enterGroup(selectedGroup)"
              >
                <BaseIcon name="chat" :size="16" />
                进入群聊
              </button>
              <button type="button" class="ghost-button" @click="openManage(selectedGroup)">群管理</button>
            </div>
          </div>
        </template>
        <div v-else class="empty-detail">
          <BaseIcon name="groups" :size="42" />
          <strong>选择群聊查看详情</strong>
          <span>创建群聊、搜索加入或管理已有群组</span>
        </div>
      </main>
    </div>

    <ElDialog v-model="createVisible" title="发起群聊" width="440px">
      <div class="form-row">
        <label>群名称</label>
        <ElInput v-model="createName" :maxlength="runtime.group.nameMaxLen" placeholder="输入群名称" data-testid="create-group-name" />
      </div>
      <div class="form-row">
        <label>选择成员（{{ createMemberIds.length }}/{{ runtime.group.maxMember - 1 }}）</label>
        <ElSelect v-model="createMemberIds" multiple placeholder="从好友中选择" style="width: 100%" data-testid="create-group-members">
          <ElOption
            v-for="friend in availableFriends"
            :key="friend.userId"
            :label="friend.alias || friend.nickname || friend.account"
            :value="friend.userId"
          />
        </ElSelect>
      </div>
      <template #footer>
        <ElButton @click="createVisible = false">取消</ElButton>
        <ElButton type="primary" data-testid="confirm-create-group" @click="confirmCreate">创建</ElButton>
      </template>
    </ElDialog>

    <ElDialog v-model="joinVisible" title="申请加入群聊" width="360px">
      <div class="sub-text">群：{{ joinTarget?.name }}</div>
      <ElInput v-model="joinMessage" :maxlength="255" placeholder="附言（可选）" data-testid="join-message-input" />
      <template #footer>
        <ElButton @click="joinVisible = false">取消</ElButton>
        <ElButton type="primary" data-testid="confirm-join-group" @click="confirmJoin">发送申请</ElButton>
      </template>
    </ElDialog>

    <GroupManageDrawer v-model="manageVisible" :group-id="manageGroupId" @left="onLeftGroup" />
  </div>
</template>
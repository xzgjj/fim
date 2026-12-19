<script setup lang="ts">
import {
  ElButton,
  ElDialog,
  ElDropdown,
  ElDropdownItem,
  ElDropdownMenu,
  ElInput,
  ElMessage,
  ElMessageBox,
  ElTabPane,
  ElTabs,
  ElTag
} from "element-plus";
import { computed, onMounted, ref } from "vue";
import { useRouter } from "vue-router";

import { conversationApi } from "@/api/conversation";
import { userApi } from "@/api/user";
import AppNav from "@/components/AppNav.vue";
import BaseIcon from "@/components/BaseIcon.vue";
import UserAvatar from "@/components/UserAvatar.vue";
import FriendRequestList from "@/components/contact/FriendRequestList.vue";
import { useProfileDialog } from "@/composables/profileDialog";
import { runtime } from "@/config/runtime";
import { useAuthStore } from "@/stores/auth";
import { useContactStore } from "@/stores/contact";
import { useConversationStore } from "@/stores/conversation";
import { usePreferencesStore } from "@/stores/preferences";
import type { FriendDTO, PublicUserDTO } from "@/types/social";
import { debounce } from "@/utils/debounce";
import { errorMessage } from "@/utils/error";
import { remarkOfContact } from "@/utils/remark";

const auth = useAuthStore();
const contact = useContactStore();
const conversation = useConversationStore();
const prefs = usePreferencesStore();
const router = useRouter();
const profile = useProfileDialog();

const activeTab = ref("friends");
const searchKeyword = ref("");
const friendKeyword = ref("");
const pageError = ref("");
const applyDialogVisible = ref(false);
const applyTarget = ref<PublicUserDTO | null>(null);
const applyMessage = ref("");
const addDialogVisible = ref(false);
const addKeyword = ref("");
const addResults = ref<PublicUserDTO[]>([]);
const addLoading = ref(false);
const addSearched = ref(false);
const selectedFriend = ref<FriendDTO | null>(null);
const selectedProfile = ref<PublicUserDTO | null>(null);

const friendIds = computed(() => new Set(contact.friendIds));
const selected = computed(() => selectedFriend.value ?? contact.friends[0] ?? null);
const pendingCount = computed(() => contact.pendingReceived.length);
const sentPendingIds = computed(
  () => new Set(contact.requestsSent.filter((item) => item.status === 0).map((item) => item.toUserId))
);
const filteredFriends = computed(() => {
  const keyword = friendKeyword.value.trim().toLowerCase();
  if (!keyword) return contact.friends;
  return contact.friends.filter((friend) =>
    [effectiveRemarkOf(friend), friend.alias, friend.nickname, friend.account]
      .filter(Boolean)
      .some((field) => String(field).toLowerCase().includes(keyword))
  );
});

function reportError(err: unknown, fallback = "操作失败"): void {
  const text = errorMessage(-1, err instanceof Error ? err.message : "");
  if (text === "操作失败" && !(err instanceof Error)) ElMessage.error(fallback);
  else ElMessage.error(text);
}

function isOnline(friend: FriendDTO): boolean {
  return contact.onlineMap[friend.userId] ?? friend.online;
}

function effectiveRemarkOf(friend: FriendDTO): string {
  return remarkOfContact(prefs.prefs, friend.userId, conversation.list);
}

function remarkOf(friend: FriendDTO): string {
  return effectiveRemarkOf(friend) || friend.alias || "";
}

function displayName(friend: FriendDTO): string {
  return remarkOf(friend) || friend.nickname || friend.account;
}

async function selectFriend(friend: FriendDTO): Promise<void> {
  selectedFriend.value = friend;
  selectedProfile.value = null;
  try {
    selectedProfile.value = await userApi.get(friend.userId);
  } catch {
    // Detail panel still shows the cached friend entry when the request fails.
  }
}

function openSingleChat(friend: FriendDTO): void {
  void (async () => {
    pageError.value = "";
    try {
      const resp = await conversationApi.createSingle(friend.userId);
      await conversation.fetchList(true).catch(() => undefined);
      conversation.select(resp.conversationId);
      await router.push({ name: "chat", query: { conversationId: String(resp.conversationId) } });
    } catch (err) {
      pageError.value = errorMessage(-1, err instanceof Error ? err.message : "");
    }
  })();
}

const runSearch = debounce((keyword: string) => {
  void contact.searchUsers(keyword).catch((err: unknown) => reportError(err));
}, runtime.ui.interactionDebounceMs);

function onSearchInput(value: string): void {
  searchKeyword.value = value;
  runSearch(value);
}

const runAddSearch = debounce((keyword: string) => {
  void (async () => {
    const trimmed = keyword.trim();
    addSearched.value = trimmed.length > 0;
    if (!trimmed) {
      addResults.value = [];
      return;
    }
    addLoading.value = true;
    try {
      const resp = await userApi.search(trimmed, runtime.search.maxResults);
      addResults.value = resp.items;
    } catch (err) {
      reportError(err, "搜索用户失败");
    } finally {
      addLoading.value = false;
    }
  })();
}, runtime.ui.interactionDebounceMs);

function openAddFriend(): void {
  addDialogVisible.value = true;
  addKeyword.value = "";
  addResults.value = [];
  addSearched.value = false;
  addLoading.value = false;
  applyTarget.value = null;
  applyMessage.value = "";
}

function onAddKeyword(value: string): void {
  addKeyword.value = value;
  applyTarget.value = null;
  runAddSearch(value);
}

function selectAddTarget(user: PublicUserDTO): void {
  applyTarget.value = user;
  applyMessage.value = "";
}

async function sendAddRequest(): Promise<void> {
  const target = applyTarget.value;
  if (!target) return;
  try {
    await contact.applyFriend(target.userId, applyMessage.value.trim());
    ElMessage.success("已发送好友申请");
    applyTarget.value = null;
    applyMessage.value = "";
  } catch (err) {
    reportError(err);
  }
}

function openApply(user: PublicUserDTO): void {
  applyTarget.value = user;
  applyMessage.value = "";
  applyDialogVisible.value = true;
}

async function confirmApply(): Promise<void> {
  const target = applyTarget.value;
  if (!target) return;
  try {
    await contact.applyFriend(target.userId, applyMessage.value.trim());
    applyDialogVisible.value = false;
    ElMessage.success("已发送好友申请");
  } catch (err) {
    reportError(err);
  }
}

async function deleteFriend(friend: FriendDTO): Promise<void> {
  try {
    await ElMessageBox.confirm(`确定删除好友 ${friend.nickname || friend.account}？`, "删除好友", { type: "warning" });
  } catch {
    return;
  }
  try {
    await contact.deleteFriend(friend.userId);
    if (selectedFriend.value?.userId === friend.userId) selectedFriend.value = null;
    ElMessage.success("已删除好友");
  } catch (err) {
    reportError(err);
  }
}

async function blockUser(friend: FriendDTO): Promise<void> {
  try {
    await ElMessageBox.confirm(`确定将 ${friend.nickname || friend.account} 加入黑名单？`, "拉黑用户", { type: "warning" });
  } catch {
    return;
  }
  try {
    await contact.blockUser(friend.userId, { nickname: friend.nickname, account: friend.account });
    if (selectedFriend.value?.userId === friend.userId) selectedFriend.value = null;
    ElMessage.success("已加入黑名单");
  } catch (err) {
    reportError(err);
  }
}

async function unblock(userId: number, nickname: string): Promise<void> {
  try {
    await ElMessageBox.confirm(`确定将 ${nickname || `用户 ${userId}`} 移出黑名单？`, "取消拉黑", { type: "warning" });
  } catch {
    return;
  }
  try {
    await contact.unblockUser(userId);
    ElMessage.success("已取消拉黑");
  } catch (err) {
    reportError(err);
  }
}

function openProfileEditor(): void {
  profile.open();
}

onMounted(() => {
  void (async () => {
    if (!auth.isAuthenticated) {
      await router.replace({ name: "login" });
      return;
    }
    try {
      await Promise.all([contact.fetchFriends(), contact.fetchRequests("received"), contact.fetchRequests("sent")]);
    } catch (err) {
      pageError.value = errorMessage(-1, err instanceof Error ? err.message : "");
    }
  })();
});
</script>

<template>
  <div class="social-page contacts-page" data-testid="contacts-view">
    <div class="shell-layout">
      <AppNav />
      <section class="social-panel">
        <div class="panel-header">
          <strong>通讯录</strong>
          <div class="panel-header-actions">
            <button
              type="button"
              class="icon-button"
              title="添加朋友"
              aria-label="添加朋友"
              data-testid="add-friend-entry"
              @click="openAddFriend"
            >
              <BaseIcon name="user-plus" :size="18" />
            </button>
            <button type="button" class="icon-button" title="编辑资料" aria-label="编辑资料" data-testid="edit-profile" @click="openProfileEditor">
              <BaseIcon name="settings" :size="18" />
            </button>
          </div>
        </div>
        <div class="contact-search">
          <BaseIcon name="search" :size="15" />
          <input
            v-model="friendKeyword"
            type="search"
            data-testid="friend-search-input"
            placeholder="搜索好友（昵称/备注/账号）"
            aria-label="搜索好友"
          />
          <button v-if="friendKeyword" type="button" class="contact-search-clear" aria-label="清空搜索" @click="friendKeyword = ''">
            <BaseIcon name="close" :size="12" />
          </button>
        </div>
        <button type="button" class="contact-entry" data-testid="new-friends-entry" @click="activeTab = 'requests'">
          <span class="contact-entry-icon"><BaseIcon name="user-plus" :size="18" /></span>
          <span class="contact-entry-label">新的朋友</span>
          <span v-if="pendingCount > 0" class="contact-entry-badge" data-testid="new-friends-badge">{{ pendingCount }}</span>
          <BaseIcon name="chevron" :size="14" />
        </button>
        <div v-if="pageError" class="login-error" data-testid="contacts-error">{{ pageError }}</div>
        <ElTabs v-model="activeTab" class="social-tabs contacts-tabs">
          <ElTabPane label="好友" name="friends">
            <div class="social-section">
              <div v-if="contact.friends.length === 0" class="empty-hint">暂无好友，点右上角“添加朋友”搜索添加</div>
              <div v-else-if="filteredFriends.length === 0" class="empty-hint" data-testid="friend-search-empty">
                没有匹配“{{ friendKeyword }}”的好友
              </div>
              <div
                v-for="friend in filteredFriends"
                :key="friend.userId"
                class="friend-row selectable"
                :class="{ selected: selected?.userId === friend.userId }"
                data-testid="friend-item"
                @click="selectFriend(friend)"
              >
                <div class="friend-main">
                  <div class="friend-avatar-wrap">
                    <UserAvatar
                      :user-id="friend.userId"
                      :avatar-file-id="friend.avatarFileId"
                      :name="displayName(friend)"
                      :size="40"
                    />
                    <span :class="['status-dot friend-dot', isOnline(friend) ? 'open' : 'closed']" data-testid="friend-online-dot" />
                  </div>
                  <div class="friend-text">
                    <strong class="friend-name">{{ displayName(friend) }}</strong>
                    <div class="sub-text">{{ friend.account }}</div>
                  </div>
                </div>
                <div class="friend-actions" @click.stop>
                  <button
                    type="button"
                    class="row-action-button"
                    title="发消息"
                    aria-label="发消息"
                    data-testid="open-chat"
                    @click="openSingleChat(friend)"
                  >
                    <BaseIcon name="chat" :size="17" />
                  </button>
                  <ElDropdown trigger="click">
                    <button type="button" class="row-action-button" title="更多" aria-label="更多">
                      <BaseIcon name="more" :size="17" />
                    </button>
                    <template #dropdown>
                      <ElDropdownMenu>
                        <ElDropdownItem @click="deleteFriend(friend)">删除好友</ElDropdownItem>
                        <ElDropdownItem divided @click="blockUser(friend)">加入黑名单</ElDropdownItem>
                      </ElDropdownMenu>
                    </template>
                  </ElDropdown>
                </div>
              </div>
            </div>
            <div v-if="contact.blockedUsers.length > 0" class="social-section blocked-section">
              <h4>已拉黑用户</h4>
              <div v-for="u in contact.blockedUsers" :key="u.userId" class="friend-row" data-testid="blocked-user-item">
                <span>{{ u.nickname || u.account || `用户 ${u.userId}` }}</span>
                <ElButton size="small" @click="unblock(u.userId, u.nickname)">取消拉黑</ElButton>
              </div>
            </div>
          </ElTabPane>
          <ElTabPane label="新的朋友" name="requests">
            <div class="social-section">
              <h4 class="section-title">收到的申请</h4>
              <FriendRequestList :requests="contact.requestsReceived" mode="received" />
            </div>
            <div class="social-section" data-testid="sent-requests-section">
              <h4 class="section-title">我发出的申请</h4>
              <FriendRequestList :requests="contact.requestsSent" mode="sent" />
            </div>
          </ElTabPane>
          <ElTabPane label="搜索用户" name="search">
            <div class="social-section">
              <div class="pane-search search-field">
                <BaseIcon name="search" :size="15" />
                <ElInput
                  :model-value="searchKeyword"
                  placeholder="输入账号/昵称搜索用户"
                  clearable
                  data-testid="user-search-input"
                  @update:model-value="onSearchInput"
                />
              </div>
              <div v-if="contact.searchLoading" class="empty-hint">搜索中…</div>
              <div
                v-for="user in contact.searchResults"
                :key="user.userId"
                class="friend-row"
                data-testid="user-search-item"
              >
                <div class="friend-main">
                  <UserAvatar :user-id="user.userId" :avatar-file-id="user.avatarFileId" :name="user.nickname" :size="40" />
                  <div class="friend-text">
                    <strong>{{ user.nickname }}</strong>
                    <div class="sub-text">{{ user.account }} {{ user.signature }}</div>
                  </div>
                </div>
                <ElTag v-if="friendIds.has(user.userId)" size="small" type="success">已是好友</ElTag>
                <button v-else type="button" class="row-action-button" title="添加好友" aria-label="添加好友" data-testid="add-friend" @click="openApply(user)">
                  <BaseIcon name="user-plus" :size="18" />
                </button>
              </div>
              <div v-if="!contact.searchLoading && searchKeyword.trim() && contact.searchResults.length === 0" class="empty-hint">
                未找到用户
              </div>
            </div>
          </ElTabPane>
        </ElTabs>
      </section>

      <main class="social-main contact-detail" data-testid="contact-detail">
        <template v-if="selected">
          <div class="contact-card">
            <UserAvatar
              :user-id="selected.userId"
              :avatar-file-id="selected.avatarFileId"
              :name="displayName(selected)"
              :size="84"
            />
            <h2>{{ displayName(selected) }}</h2>
            <div class="contact-account">账号：{{ selected.account }}</div>
            <div v-if="remarkOf(selected)" class="contact-meta" data-testid="contact-remark">备注：{{ remarkOf(selected) }}</div>
            <div v-if="selectedProfile?.signature" class="contact-signature">{{ selectedProfile.signature }}</div>
            <div class="contact-status">
              <span :class="['status-dot', isOnline(selected) ? 'open' : 'closed']" />
              {{ isOnline(selected) ? "在线" : "离线" }}
            </div>
            <div class="contact-card-actions">
              <button type="button" class="primary-button" data-testid="detail-open-chat" @click="openSingleChat(selected)">
                <BaseIcon name="chat" :size="16" />
                发消息
              </button>
              <button type="button" class="ghost-button" @click="deleteFriend(selected)">删除好友</button>
              <button type="button" class="ghost-button" @click="blockUser(selected)">加入黑名单</button>
            </div>
          </div>
        </template>
        <div v-else class="empty-detail">
          <BaseIcon name="contacts" :size="42" />
          <strong>选择联系人查看资料</strong>
          <span>可以查看头像、账号、在线状态并发起聊天</span>
        </div>
      </main>
    </div>

    <ElDialog v-model="applyDialogVisible" title="添加好友" width="380px">
      <div class="dialog-profile-preview" v-if="applyTarget">
        <UserAvatar :user-id="applyTarget.userId" :avatar-file-id="applyTarget.avatarFileId" :name="applyTarget.nickname" :size="48" />
        <div>
          <strong>{{ applyTarget.nickname }}</strong>
          <div class="sub-text">账号：{{ applyTarget.account }}</div>
        </div>
      </div>
      <ElInput v-model="applyMessage" :maxlength="255" placeholder="附言（可选）" data-testid="apply-message-input" />
      <template #footer>
        <ElButton @click="applyDialogVisible = false">取消</ElButton>
        <ElButton type="primary" data-testid="confirm-apply-friend" @click="confirmApply">发送申请</ElButton>
      </template>
    </ElDialog>

    <ElDialog v-model="addDialogVisible" title="添加朋友" width="420px" class="add-friend-dialog">
      <div class="add-friend-search">
        <BaseIcon name="search" :size="15" />
        <input
          :value="addKeyword"
          type="search"
          placeholder="输入完整账号或昵称搜索"
          aria-label="搜索要添加的用户"
          data-testid="add-friend-search-input"
          @input="onAddKeyword(($event.target as HTMLInputElement).value)"
        />
      </div>
      <div class="add-friend-body" data-testid="add-friend-results">
        <div v-if="addLoading" class="empty-hint">搜索中…</div>
        <div v-else-if="!addSearched" class="empty-hint">搜索账号或昵称，添加对方为好友</div>
        <div v-else-if="addResults.length === 0" class="empty-hint">未找到用户</div>
        <div
          v-for="user in addResults"
          :key="user.userId"
          class="friend-row add-friend-row"
          :class="{ selected: applyTarget?.userId === user.userId }"
          data-testid="add-friend-item"
          @click="!friendIds.has(user.userId) && selectAddTarget(user)"
        >
          <div class="friend-main">
            <UserAvatar :user-id="user.userId" :avatar-file-id="user.avatarFileId" :name="user.nickname" :size="40" />
            <div class="friend-text">
              <strong>{{ user.nickname }}</strong>
              <div class="sub-text">{{ user.account }}</div>
            </div>
          </div>
          <span v-if="friendIds.has(user.userId)" class="add-friend-state">已是好友</span>
          <span v-else-if="sentPendingIds.has(user.userId)" class="add-friend-state pending">已申请</span>
          <BaseIcon v-else name="chevron" :size="14" />
        </div>
      </div>
      <div v-if="applyTarget" class="add-friend-apply">
        <div class="dialog-profile-preview">
          <UserAvatar :user-id="applyTarget.userId" :avatar-file-id="applyTarget.avatarFileId" :name="applyTarget.nickname" :size="40" />
          <div>
            <strong>{{ applyTarget.nickname }}</strong>
            <div class="sub-text">账号：{{ applyTarget.account }}</div>
          </div>
        </div>
        <ElInput
          v-model="applyMessage"
          :maxlength="255"
          placeholder="填写验证信息（可选）"
          data-testid="add-friend-message-input"
          @keyup.enter="sendAddRequest"
        />
      </div>
      <template #footer>
        <ElButton @click="addDialogVisible = false">关闭</ElButton>
        <ElButton type="primary" :disabled="!applyTarget" data-testid="add-friend-submit" @click="sendAddRequest">
          发送申请
        </ElButton>
      </template>
    </ElDialog>
  </div>
</template>
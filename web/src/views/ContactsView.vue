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
import FriendRequestList from "@/components/contact/FriendRequestList.vue";
import { runtime } from "@/config/runtime";
import { useAuthStore } from "@/stores/auth";
import { useContactStore } from "@/stores/contact";
import { useConversationStore } from "@/stores/conversation";
import type { FriendDTO } from "@/types/social";
import type { PublicUserDTO } from "@/types/social";
import { debounce } from "@/utils/debounce";
import { errorMessage } from "@/utils/error";

const auth = useAuthStore();
const contact = useContactStore();
const conversation = useConversationStore();
const router = useRouter();

const activeTab = ref("friends");
const searchKeyword = ref("");
const pageError = ref("");
const applyDialogVisible = ref(false);
const applyTarget = ref<PublicUserDTO | null>(null);
const applyMessage = ref("");
const profileDialogVisible = ref(false);
const profileNickname = ref("");
const profileSignature = ref("");

const friendIds = computed(() => new Set(contact.friendIds));

function reportError(err: unknown, fallback = "操作失败"): void {
  const text = errorMessage(-1, err instanceof Error ? err.message : "");
  if (text === "操作失败" && !(err instanceof Error)) ElMessage.error(fallback);
  else ElMessage.error(text);
}

function isOnline(friend: FriendDTO): boolean {
  return contact.onlineMap[friend.userId] ?? friend.online;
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
  profileNickname.value = auth.user?.nickname ?? "";
  profileSignature.value = auth.user?.signature ?? "";
  profileDialogVisible.value = true;
}

async function saveProfile(): Promise<void> {
  try {
    const updated = await userApi.updateMe({
      nickname: profileNickname.value,
      signature: profileSignature.value
    });
    auth.user = { ...(auth.user ?? { userId: updated.userId, account: updated.account, nickname: updated.nickname }), ...updated };
    profileDialogVisible.value = false;
    ElMessage.success("资料已更新");
  } catch (err) {
    reportError(err);
  }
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
  <div class="social-page" data-testid="contacts-view">
    <header class="social-header">
      <AppNav />
      <strong>联系人</strong>
      <div class="social-header-actions">
        <ElButton size="small" data-testid="edit-profile" @click="openProfileEditor">编辑资料</ElButton>
      </div>
    </header>
    <div v-if="pageError" class="login-error" data-testid="contacts-error">{{ pageError }}</div>
    <ElTabs v-model="activeTab" class="social-tabs">
      <ElTabPane label="好友" name="friends">
        <div class="social-section">
          <div v-if="contact.friends.length === 0" class="empty-hint">暂无好友，去搜索添加吧</div>
          <div v-for="friend in contact.friends" :key="friend.userId" class="friend-row" data-testid="friend-item">
            <div class="friend-main">
              <span :class="['status-dot', isOnline(friend) ? 'open' : 'closed']" data-testid="friend-online-dot" />
              <div>
                <strong>{{ friend.alias || friend.nickname || friend.account }}</strong>
                <div class="sub-text">{{ friend.account }}</div>
              </div>
            </div>
            <div class="friend-actions">
              <ElButton size="small" type="primary" data-testid="open-chat" @click="openSingleChat(friend)">聊天</ElButton>
              <ElDropdown trigger="click">
                <ElButton size="small" text>更多</ElButton>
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
          <FriendRequestList :requests="contact.requestsReceived" mode="received" />
        </div>
        <div class="social-section" data-testid="sent-requests-section">
          <h4>我发出的申请</h4>
          <FriendRequestList :requests="contact.requestsSent" mode="sent" />
        </div>
      </ElTabPane>
      <ElTabPane label="搜索用户" name="search">
        <div class="social-section">
          <ElInput
            :model-value="searchKeyword"
            placeholder="输入账号/昵称搜索用户"
            clearable
            data-testid="user-search-input"
            @update:model-value="onSearchInput"
          />
          <div v-if="contact.searchLoading" class="empty-hint">搜索中…</div>
          <div v-for="user in contact.searchResults" :key="user.userId" class="friend-row" data-testid="user-search-item">
            <div class="friend-main">
              <div>
                <strong>{{ user.nickname }}</strong>
                <div class="sub-text">{{ user.account }} {{ user.signature }}</div>
              </div>
            </div>
            <ElTag v-if="friendIds.has(user.userId)" size="small" type="success">已是好友</ElTag>
            <ElButton v-else size="small" type="primary" data-testid="add-friend" @click="openApply(user)">添加好友</ElButton>
          </div>
          <div v-if="!contact.searchLoading && searchKeyword.trim() && contact.searchResults.length === 0" class="empty-hint">
            未找到用户
          </div>
        </div>
      </ElTabPane>
    </ElTabs>

    <ElDialog v-model="applyDialogVisible" title="添加好友" width="360px">
      <div class="sub-text">发送给 {{ applyTarget?.nickname || applyTarget?.account }}</div>
      <ElInput v-model="applyMessage" :maxlength="255" placeholder="附言（可选）" data-testid="apply-message-input" />
      <template #footer>
        <ElButton @click="applyDialogVisible = false">取消</ElButton>
        <ElButton type="primary" data-testid="confirm-apply-friend" @click="confirmApply">发送申请</ElButton>
      </template>
    </ElDialog>

    <ElDialog v-model="profileDialogVisible" title="编辑资料" width="380px">
      <div class="form-row">
        <label>昵称</label>
        <ElInput v-model="profileNickname" :maxlength="64" data-testid="profile-nickname-input" />
      </div>
      <div class="form-row">
        <label>个性签名</label>
        <ElInput v-model="profileSignature" :maxlength="255" data-testid="profile-signature-input" />
      </div>
      <template #footer>
        <ElButton @click="profileDialogVisible = false">取消</ElButton>
        <ElButton type="primary" data-testid="save-profile" @click="saveProfile">保存</ElButton>
      </template>
    </ElDialog>
  </div>
</template>
<script setup lang="ts">
import { t } from "@/i18n/locales";
import { ElDialog, ElMessage } from "element-plus";
import { computed, ref, watch } from "vue";
import { useRouter } from "vue-router";

import { clearAvatarCache, invalidateAvatarUrl } from "@/avatar/avatarCache";
import { fileApi } from "@/api/file";
import { userApi } from "@/api/user";
import BaseIcon from "@/components/BaseIcon.vue";
import UserAvatar from "@/components/UserAvatar.vue";
import { useProfileDialog } from "@/composables/profileDialog";
import { validateLocalFile } from "@/media/uploader";
import { getRealtimeClient, hasRealtimeClient } from "@/realtime/instance";
import { useAuthStore } from "@/stores/auth";
import { useConnectionStore } from "@/stores/connection";
import { useContactStore } from "@/stores/contact";
import { useConversationStore } from "@/stores/conversation";
import { useGroupStore } from "@/stores/group";
import { useMessageStore } from "@/stores/message";
import { FILE_CATEGORY_IMAGE } from "@/types";
import { errorMessage } from "@/utils/error";

const auth = useAuthStore();
const connection = useConnectionStore();
const contact = useContactStore();
const conversation = useConversationStore();
const groupStore = useGroupStore();
const messageStore = useMessageStore();
const router = useRouter();
const { visible, close } = useProfileDialog();

const nickname = ref("");
const signature = ref("");
const gender = ref(0);
const saving = ref(false);
const uploading = ref(false);
const uploadProgress = ref(0);
const localPreview = ref("");
const error = ref("");
const avatarInput = ref<HTMLInputElement | null>(null);

const user = computed(() => auth.user);
const avatarName = computed(() => nickname.value || user.value?.nickname || user.value?.account || t("我"));

function syncForm(): void {
  nickname.value = auth.user?.nickname ?? "";
  signature.value = auth.user?.signature ?? "";
  gender.value = auth.user?.gender ?? 0;
  error.value = "";
}

watch(visible, (open) => {
  if (open) {
    syncForm();
    if (auth.isAuthenticated) {
      void userApi
        .me()
        .then((me) => {
          auth.setUser(me);
          syncForm();
        })
        .catch(() => undefined);
    }
  } else {
    if (localPreview.value) URL.revokeObjectURL(localPreview.value);
    localPreview.value = "";
  }
});

function pickAvatar(): void {
  error.value = "";
  avatarInput.value?.click();
}

async function onAvatarChange(event: Event): Promise<void> {
  const input = event.target as HTMLInputElement | null;
  const file = input?.files?.[0];
  if (input) input.value = "";
  if (!file || !auth.user) return;
  const invalid = validateLocalFile(file);
  if (invalid) {
    error.value = invalid;
    return;
  }
  uploading.value = true;
  uploadProgress.value = 0;
  error.value = "";
  try {
    const uploaded = await fileApi.upload(file, file.name || "avatar.png", FILE_CATEGORY_IMAGE, {
      onProgress: (percent) => {
        uploadProgress.value = percent;
      }
    });
    const updated = await userApi.updateMe({ avatarFileId: uploaded.fileId });
    auth.setUser({ ...auth.user, ...updated });
    invalidateAvatarUrl(auth.user.userId);
    if (localPreview.value) URL.revokeObjectURL(localPreview.value);
    localPreview.value = URL.createObjectURL(file);
    ElMessage.success(t("头像已更新"));
  } catch (err) {
    error.value = errorMessage(-1, err instanceof Error ? err.message : t("头像上传失败，请重试"));
  } finally {
    uploading.value = false;
  }
}

async function save(): Promise<void> {
  const nick = nickname.value.trim();
  if (!nick) {
    error.value = t("昵称不能为空");
    return;
  }
  if (!auth.user) return;
  saving.value = true;
  error.value = "";
  try {
    const updated = await userApi.updateMe({
      nickname: nick,
      signature: signature.value.trim(),
      gender: gender.value
    });
    auth.setUser({ ...auth.user, ...updated });
    ElMessage.success(t("资料已保存"));
    close();
  } catch (err) {
    error.value = errorMessage(-1, err instanceof Error ? err.message : t("保存失败"));
  } finally {
    saving.value = false;
  }
}

async function logout(): Promise<void> {
  close();
  if (hasRealtimeClient()) getRealtimeClient().disconnect();
  await auth.logout();
  messageStore.reset();
  conversation.$reset();
  contact.resetData();
  groupStore.resetData();
  connection.reset();
  clearAvatarCache();
  await router.push({ name: "login" });
}
</script>

<template>
  <ElDialog
    v-model="visible"
    width="460px"
    class="profile-dialog"
    :show-close="false"
    data-testid="profile-dialog"
  >
    <template #header>
      <div class="profile-dialog-head">
        <strong>{{ $t("个人资料") }}</strong>
        <button type="button" class="icon-button" :aria-label="$t('关闭')" @click="close">
          <BaseIcon name="close" :size="18" />
        </button>
      </div>
    </template>
    <div v-if="user" class="profile-body">
      <div class="profile-avatar-row">
        <div class="profile-avatar-wrap">
          <img v-if="localPreview" :src="localPreview" :alt="$t('头像预览')" data-testid="profile-avatar-preview" />
          <UserAvatar
            v-else
            :user-id="user.userId"
            :avatar-file-id="user.avatarFileId"
            :name="avatarName"
            :size="76"
          />
        </div>
        <div class="profile-avatar-actions">
          <button type="button" class="ghost-button" :disabled="uploading" data-testid="change-avatar" @click="pickAvatar">
            <BaseIcon name="camera" :size="16" />
            {{ uploading ? $t("上传中 {progress}%", { progress: uploadProgress }) : $t("更换头像") }}
          </button>
          <p class="profile-hint">{{ $t("支持 JPG、PNG 图片，上传后将同步到联系人与聊天") }}</p>
          <input
            ref="avatarInput"
            class="hidden-input"
            type="file"
            accept="image/*"
            data-testid="profile-avatar-input"
            @change="onAvatarChange"
          />
        </div>
      </div>
      <div class="profile-field">
        <label>{{ $t("账号") }}</label>
        <div class="profile-static" data-testid="profile-account">{{ user.account }}</div>
      </div>
      <div class="profile-field">
        <label>{{ $t("昵称") }}</label>
        <input v-model="nickname" maxlength="20" data-testid="profile-nickname-input" />
      </div>
      <div class="profile-field">
        <label>{{ $t("个性签名") }}</label>
        <input v-model="signature" maxlength="100" :placeholder="$t('写一句介绍一下自己')" data-testid="profile-signature-input" />
      </div>
      <div class="profile-field">
        <label>{{ $t("性别") }}</label>
        <select v-model.number="gender" data-testid="profile-gender-select">
          <option :value="0">{{ $t("未设置") }}</option>
          <option :value="1">{{ $t("男") }}</option>
          <option :value="2">{{ $t("女") }}</option>
        </select>
      </div>
      <div v-if="error" class="profile-error" data-testid="profile-error">{{ error }}</div>
    </div>
    <template #footer>
      <div class="profile-footer">
        <button type="button" class="danger-link" data-testid="profile-logout" @click="logout">
          <BaseIcon name="logout" :size="16" />
          {{ $t("退出登录") }}
        </button>
        <div class="profile-footer-actions">
          <button type="button" class="ghost-button" @click="close">{{ $t("取消") }}</button>
          <button type="button" class="primary-button" :disabled="saving" data-testid="save-profile" @click="save">
            {{ saving ? $t("保存中…") : $t("保存资料") }}
          </button>
        </div>
      </div>
    </template>
  </ElDialog>
</template>
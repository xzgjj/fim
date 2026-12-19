<script setup lang="ts">
import { t } from "@/i18n/locales";
import { ElMessage, ElMessageBox } from "element-plus";
import { computed, ref, watch } from "vue";
import { useRouter } from "vue-router";

import BaseIcon from "@/components/BaseIcon.vue";
import UserAvatar from "@/components/UserAvatar.vue";
import WxSwitch from "@/components/WxSwitch.vue";
import { useConversationStore } from "@/stores/conversation";
import { useMessageStore } from "@/stores/message";
import { usePreferencesStore } from "@/stores/preferences";
import { errorMessage } from "@/utils/error";

/**
 * 单聊好友详情面板（只承载好友相关能力：资料卡、语音/视频通话、备注、
 * 聊天文件、免打扰、置顶、清空记录）。群聊请使用 GroupDetailDrawer。
 */
const props = defineProps<{
  modelValue: boolean;
  conversationId: number | null;
}>();

const emit = defineEmits<{
  (e: "update:modelValue", value: boolean): void;
  (e: "call", media: "audio" | "video"): void;
  (e: "cleared", conversationId: number): void;
}>();

const conversation = useConversationStore();
const messageStore = useMessageStore();
const prefs = usePreferencesStore();
const router = useRouter();

const visible = computed({
  get: () => props.modelValue,
  set: (value: boolean) => emit("update:modelValue", value)
});

const conversationItem = computed(() =>
  conversation.list.find((item) => item.id === props.conversationId)
);
const peer = computed(() => conversationItem.value?.peer);
const peerTitle = computed(() => (conversationItem.value ? conversation.titleOf(conversationItem.value) : t("会话")));
const remark = ref("");
const editingRemark = ref(false);
const pinned = computed(() => Boolean(conversationItem.value?.pinned));
const muted = computed(() => (props.conversationId ? prefs.isMuted(props.conversationId) : false));

function reportError(err: unknown): void {
  ElMessage.error(errorMessage(-1, err instanceof Error ? err.message : ""));
}

watch(
  () => [props.modelValue, props.conversationId] as const,
  ([open, convId]) => {
    if (!open) {
      editingRemark.value = false;
      return;
    }
    remark.value = convId ? prefs.remarkOfConversation(conversationItem.value, convId) : "";
  },
  { immediate: true }
);

function openFiles(): void {
  if (!props.conversationId) return;
  visible.value = false;
  void router.push({ name: "files", query: { conversationId: String(props.conversationId) } });
}

function saveRemark(): void {
  if (!props.conversationId) return;
  prefs.setRemarkForConversation(props.conversationId, conversationItem.value, remark.value);
  editingRemark.value = false;
  ElMessage.success(t("备注已保存"));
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

async function clearHistory(): Promise<void> {
  const convId = props.conversationId;
  if (!convId) return;
  try {
    await ElMessageBox.confirm(t("清空后本机将不再显示该会话的历史消息，服务端记录不受影响。"), t("清空聊天记录"), {
      type: "warning"
    });
  } catch {
    return;
  }
  const bucket = messageStore.buckets[convId];
  const maxSeq = bucket?.maxSeq ?? conversationItem.value?.lastSeq ?? 0;
  prefs.clearConversation(convId, maxSeq);
  emit("cleared", convId);
  ElMessage.success(t("已清空本机聊天记录"));
}

function startCall(media: "audio" | "video"): void {
  visible.value = false;
  emit("call", media);
}
</script>

<template>
  <aside v-if="visible" class="chat-detail friend-detail" data-testid="chat-detail">
    <div class="detail-scroll">
      <div class="detail-profile">
        <UserAvatar
          :user-id="peer?.userId"
          :avatar-file-id="peer?.avatarFileId"
          :name="peerTitle"
          :size="64"
        />
        <strong data-testid="detail-peer-name">{{ peerTitle }}</strong>
        <span>{{ $t("账号") }}：{{ peer?.account || "—" }}</span>
        <span v-if="peer?.signature">{{ peer.signature }}</span>
      </div>

      <div class="detail-actions">
        <button type="button" class="ghost-button" data-testid="detail-call-audio" @click="startCall('audio')">
          <BaseIcon name="phone" :size="14" />{{ $t("语音通话") }}
        </button>
        <button type="button" class="ghost-button" data-testid="detail-call-video" @click="startCall('video')">
          <BaseIcon name="video" :size="14" />{{ $t("视频通话") }}
        </button>
      </div>

      <div class="detail-section">
        <div class="detail-row">
          <span class="detail-row-label">{{ $t("备注") }}</span>
          <input
            v-if="editingRemark"
            v-model="remark"
            class="detail-inline-input"
            maxlength="32"
            :placeholder="$t('仅自己可见')"
            data-testid="detail-peer-remark-input"
            @keyup.enter="saveRemark"
            @blur="saveRemark"
          />
          <button v-else type="button" class="detail-row-value" data-testid="detail-peer-remark-edit" @click="editingRemark = true">
            {{ remark || $t("仅自己可见") }}
          </button>
        </div>
        <button type="button" class="detail-row clickable" data-testid="detail-peer-files" @click="openFiles">
          <span class="detail-row-label">{{ $t("聊天文件") }}</span>
          <span class="detail-row-value">{{ $t("查看") }}<BaseIcon name="chevron" :size="12" /></span>
        </button>
      </div>

      <div class="detail-section">
        <div class="detail-row">
          <span class="detail-row-label">{{ $t("消息免打扰") }}</span>
          <WxSwitch
            :model-value="muted"
            :aria-label="$t('消息免打扰')"
            data-testid="detail-peer-switch-mute"
            @update:model-value="toggleMute"
          />
        </div>
        <div class="detail-row">
          <span class="detail-row-label">{{ $t("置顶聊天") }}</span>
          <WxSwitch
            :model-value="pinned"
            :aria-label="$t('置顶聊天')"
            data-testid="detail-peer-switch-pin"
            @update:model-value="togglePin"
          />
        </div>
      </div>
      <button type="button" class="detail-danger" data-testid="detail-peer-clear-history" @click="clearHistory">{{ $t("清空聊天记录") }}</button>
    </div>
  </aside>
</template>
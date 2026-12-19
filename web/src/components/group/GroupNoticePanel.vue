<template>
  <div class="notice-panel">
    <div class="notice-list" :data-testid="listTestId">
      <div
        v-for="notice in groupStore.notices"
        :key="notice.noticeId"
        class="notice-item"
        :data-testid="`${prefix}-item-${notice.noticeId}`"
      >
        <div class="notice-item-body">
          <div class="notice-item-content">{{ notice.content }}</div>
          <small>{{ new Date(notice.createdAt).toLocaleString() }}</small>
        </div>
        <div v-if="canManage" class="notice-item-actions">
          <button
            type="button"
            class="notice-link-button"
            :data-testid="`${prefix}-edit-${notice.noticeId}`"
            @click="startEdit(notice)"
          >
            {{ $t("编辑") }}
          </button>
          <button
            type="button"
            class="notice-link-button danger"
            :data-testid="`${prefix}-delete-${notice.noticeId}`"
            @click="removeNotice(notice)"
          >
            {{ $t("删除") }}
          </button>
        </div>
      </div>
      <div v-if="groupStore.notices.length === 0" class="empty-hint">{{ $t("暂无公告") }}</div>
    </div>

    <template v-if="canManage">
      <div v-if="editingId !== null" class="notice-editor" data-testid="notice-edit-editor">
        <textarea
          v-model="draft"
          class="detail-inline-input notice-textarea"
          rows="3"
          :maxlength="runtime.group.noticeMaxLen"
          :placeholder="$t('修改群公告内容')"
          :data-testid="inputTestId"
        />
        <div class="notice-actions">
          <button
            type="button"
            class="primary-button"
            :disabled="busy"
            :data-testid="`${prefix}-save-edit`"
            @click="saveEdit"
          >
            {{ $t("保存修改") }}
          </button>
          <button type="button" class="ghost-button" :disabled="busy" @click="cancelEdit">{{ $t("取消") }}</button>
        </div>
      </div>

      <div v-else class="notice-editor">
        <textarea
          v-model="draft"
          class="detail-inline-input notice-textarea"
          rows="3"
          :maxlength="runtime.group.noticeMaxLen"
          :placeholder="atLimit ? $t('输入新公告内容，用于替换所选旧公告') : $t('发布新的群公告')"
          :data-testid="inputTestId"
        />
        <div v-if="atLimit" class="notice-limit-box" :data-testid="`${prefix}-limit-hint`">
          <p class="notice-limit-hint">{{ $t("群公告最多保留 {count} 条，请选择一条旧公告替换，或先删除旧公告。", { count: MAX_NOTICES }) }}</p>
          <select
            v-model.number="replaceId"
            class="detail-inline-input notice-replace-select"
            :data-testid="`${prefix}-replace-select`"
          >
            <option v-for="notice in groupStore.notices" :key="notice.noticeId" :value="notice.noticeId">
              {{ noticeLabel(notice.content) }}
            </option>
          </select>
        </div>
        <div class="notice-actions">
          <button
            type="button"
            class="primary-button"
            :disabled="busy"
            :data-testid="publishTestId"
            @click="publish"
          >
            {{ atLimit ? $t("替换并发布") : $t("发布") }}
          </button>
        </div>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { t } from "@/i18n/locales";
import { ElMessage, ElMessageBox } from "element-plus";
import { computed, ref, watch } from "vue";

import { runtime } from "@/config/runtime";
import { useGroupStore } from "@/stores/group";
import type { GroupNoticeDTO } from "@/types/social";
import { errorMessage } from "@/utils/error";

const MAX_NOTICES = 2;

const props = defineProps<{
  groupId: number;
  canManage: boolean;
  prefix: string;
  listTestId: string;
  inputTestId: string;
  publishTestId: string;
}>();

const groupStore = useGroupStore();
const draft = ref("");
const editingId = ref<number | null>(null);
const replaceId = ref<number | null>(null);
const busy = ref(false);

const atLimit = computed(() => groupStore.notices.length >= MAX_NOTICES);

watch(
  () => [groupStore.notices.length, groupStore.notices.map((n) => n.noticeId).join(",")] as const,
  () => {
    if (!atLimit.value) {
      replaceId.value = null;
      return;
    }
    const exists = groupStore.notices.some((n) => n.noticeId === replaceId.value);
    if (!exists) replaceId.value = groupStore.notices[0]?.noticeId ?? null;
  },
  { immediate: true }
);

// 切换群时清空编辑态，避免把上一个群的公告写进新群。
watch(
  () => props.groupId,
  () => {
    draft.value = "";
    editingId.value = null;
    replaceId.value = null;
  }
);

function reportError(err: unknown): void {
  ElMessage.error(errorMessage(-1, err instanceof Error ? err.message : ""));
}

function noticeLabel(content: string): string {
  const chars = [...content];
  return chars.length > 16 ? `${chars.slice(0, 16).join("")}…` : content;
}

function validContent(): string | null {
  const content = draft.value.trim();
  if (!content) {
    ElMessage.error(t("公告内容不能为空"));
    return null;
  }
  if ([...content].length > runtime.group.noticeMaxLen) {
    ElMessage.error(t("公告不能超过 {max} 个字符", { max: runtime.group.noticeMaxLen }));
    return null;
  }
  return content;
}

function startEdit(notice: GroupNoticeDTO): void {
  editingId.value = notice.noticeId;
  draft.value = notice.content;
}

function cancelEdit(): void {
  editingId.value = null;
  draft.value = "";
}

async function saveEdit(): Promise<void> {
  const gid = props.groupId;
  const noticeId = editingId.value;
  if (!gid || gid <= 0 || noticeId === null || busy.value) return;
  const content = validContent();
  if (content === null) return;
  busy.value = true;
  try {
    await groupStore.updateNotice(gid, noticeId, content);
    cancelEdit();
    ElMessage.success(t("公告已更新"));
  } catch (err) {
    reportError(err);
  } finally {
    busy.value = false;
  }
}

async function publish(): Promise<void> {
  const gid = props.groupId;
  if (!gid || gid <= 0 || busy.value) return;
  const content = validContent();
  if (content === null) return;
  if (atLimit.value) {
    const target = replaceId.value;
    if (target === null || !groupStore.notices.some((n) => n.noticeId === target)) {
      ElMessage.error(t("群公告最多保留 2 条，请先选择要替换的旧公告或删除旧公告"));
      return;
    }
    busy.value = true;
    try {
      await groupStore.updateNotice(gid, target, content);
      draft.value = "";
      ElMessage.success(t("已替换旧公告"));
    } catch (err) {
      reportError(err);
    } finally {
      busy.value = false;
    }
    return;
  }
  busy.value = true;
  try {
    await groupStore.publishNotice(gid, content);
    draft.value = "";
    ElMessage.success(t("公告已发布"));
  } catch (err) {
    reportError(err);
  } finally {
    busy.value = false;
  }
}

async function removeNotice(notice: GroupNoticeDTO): Promise<void> {
  const gid = props.groupId;
  if (!gid || gid <= 0 || busy.value) return;
  try {
    await ElMessageBox.confirm(t("确定删除这条群公告吗？"), t("删除群公告"), { type: "warning" });
  } catch {
    return;
  }
  busy.value = true;
  try {
    await groupStore.deleteNotice(gid, notice.noticeId);
    if (editingId.value === notice.noticeId) cancelEdit();
    ElMessage.success(t("公告已删除"));
  } catch (err) {
    reportError(err);
  } finally {
    busy.value = false;
  }
}
</script>

<style scoped>
.notice-panel {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.notice-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
  max-height: 240px;
  overflow-y: auto;
}

.notice-item {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 8px;
  padding: 8px 10px;
  border: 1px solid var(--border);
  border-radius: 8px;
  background: var(--surface);
}

.notice-item-body {
  min-width: 0;
  flex: 1;
}

.notice-item-content {
  word-break: break-word;
}

.notice-item small {
  color: #999;
}

.notice-item-actions {
  display: flex;
  flex-shrink: 0;
  gap: 6px;
}

.notice-link-button {
  padding: 0;
  border: none;
  background: transparent;
  color: var(--primary);
  cursor: pointer;
  font-size: 12px;
}

.notice-link-button.danger {
  color: var(--danger);
}

.notice-editor {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.notice-textarea {
  width: 100%;
  height: auto;
  padding: 8px;
  resize: vertical;
  font-family: inherit;
}

.notice-limit-box {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.notice-limit-hint {
  margin: 0;
  color: #b26a00;
  font-size: 12px;
  line-height: 1.5;
}

.notice-replace-select {
  width: 100%;
}

.notice-actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}
</style>
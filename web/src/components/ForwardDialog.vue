<script setup lang="ts">
import { ElButton, ElDialog, ElInput } from "element-plus";
import { computed, ref, watch } from "vue";

interface ForwardTarget {
  id: number;
  title: string;
}

const props = defineProps<{
  modelValue: boolean;
  targets: ForwardTarget[];
  submitting?: boolean;
}>();

const emit = defineEmits<{
  (e: "update:modelValue", value: boolean): void;
  (e: "confirm", conversationId: number): void;
}>();

const keyword = ref("");
const selectedId = ref<number | null>(null);

const filtered = computed(() => {
  const key = keyword.value.trim().toLowerCase();
  if (!key) return props.targets;
  return props.targets.filter((item) => item.title.toLowerCase().includes(key));
});

watch(
  () => props.modelValue,
  (visible) => {
    if (!visible) return;
    keyword.value = "";
    selectedId.value = null;
  }
);

function close(): void {
  emit("update:modelValue", false);
}

function confirm(): void {
  if (selectedId.value === null || props.submitting) return;
  emit("confirm", selectedId.value);
}
</script>

<template>
  <ElDialog
    :model-value="modelValue"
    :title="$t('转发给')"
    width="380px"
    append-to-body
    data-testid="forward-dialog"
    @update:model-value="emit('update:modelValue', $event)"
  >
    <div class="forward-dialog">
      <ElInput v-model="keyword" :placeholder="$t('搜索会话')" clearable data-testid="forward-search" />
      <div class="forward-targets" role="listbox" :aria-label="$t('转发目标')">
        <button
          v-for="item in filtered"
          :key="item.id"
          type="button"
          role="option"
          :aria-selected="selectedId === item.id"
          :class="['forward-target', { active: selectedId === item.id }]"
          :data-testid="`forward-target-${item.id}`"
          @click="selectedId = item.id"
        >
          {{ item.title }}
        </button>
        <div v-if="filtered.length === 0" class="forward-empty">{{ $t("没有匹配的会话") }}</div>
      </div>
    </div>
    <template #footer>
      <ElButton data-testid="forward-cancel" @click="close">{{ $t("取消") }}</ElButton>
      <ElButton
        type="primary"
        :disabled="selectedId === null"
        :loading="Boolean(submitting)"
        data-testid="forward-confirm"
        @click="confirm"
      >
        {{ $t("转发") }}
      </ElButton>
    </template>
  </ElDialog>
</template>

<style scoped>
.forward-dialog {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.forward-targets {
  max-height: 280px;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.forward-target {
  display: block;
  width: 100%;
  padding: 8px 10px;
  border: 0;
  border-radius: 4px;
  background: transparent;
  text-align: left;
  font-size: 14px;
  color: #333;
  cursor: pointer;
}
.forward-target:hover {
  background: #f2f2f2;
}
.forward-target.active {
  background: #e8f3ea;
  color: var(--accent, #07c160);
  font-weight: 500;
}
.forward-empty {
  padding: 18px 0;
  text-align: center;
  color: #999;
  font-size: 13px;
}
</style>
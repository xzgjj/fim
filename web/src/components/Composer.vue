<script setup lang="ts">
import { computed, ref } from "vue";

import { runtime } from "@/config/runtime";

const props = defineProps<{
  disabled: boolean;
}>();

const emit = defineEmits<{
  (e: "send", text: string): void;
}>();

const text = ref("");
const localError = ref("");

const maxLen = computed(() => runtime.msg.textMaxLen);

function submit(): void {
  localError.value = "";
  const value = text.value;
  if (value.trim().length === 0) {
    localError.value = "消息不能为空";
    return;
  }
  if (value.length > maxLen.value) {
    localError.value = `消息不能超过 ${maxLen.value} 个字符`;
    return;
  }
  if (props.disabled) return;
  emit("send", value);
  text.value = "";
}

function onKeydown(event: KeyboardEvent): void {
  if (event.key === "Enter" && !event.shiftKey) {
    event.preventDefault();
    submit();
  }
}
</script>

<template>
  <div class="composer" data-testid="composer">
    <textarea
      v-model="text"
      data-testid="composer-input"
      :rows="2"
      :maxlength="maxLen"
      :disabled="disabled"
      placeholder="输入消息，Enter 发送，Shift+Enter 换行"
      @keydown="onKeydown"
    />
    <div class="composer-footer">
      <span :class="{ 'composer-error': localError.length > 0 }" data-testid="composer-hint">
        {{ localError || `${text.length}/${maxLen}` }}
      </span>
      <button type="button" data-testid="composer-send" :disabled="disabled" @click="submit">发送</button>
    </div>
  </div>
</template>
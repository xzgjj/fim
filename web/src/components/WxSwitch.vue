<script setup lang="ts">
/**
 * 微信风格开关：原生 button + role="switch"，避免 Element Plus 开关
 * 在详情面板和设置页出现两套视觉与两套测试选择器。
 */
withDefaults(
  defineProps<{
    modelValue: boolean;
    disabled?: boolean;
    ariaLabel?: string;
  }>(),
  { disabled: false, ariaLabel: "开关" }
);

const emit = defineEmits<{ (e: "update:modelValue", value: boolean): void }>();
</script>

<template>
  <button
    type="button"
    class="wx-switch"
    role="switch"
    :aria-checked="modelValue"
    :aria-label="ariaLabel ? $t(ariaLabel) : undefined"
    :disabled="disabled"
    @click="emit('update:modelValue', !modelValue)"
  />
</template>
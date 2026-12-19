<script setup lang="ts">
import { computed, ref, watch } from "vue";

import { resolveGroupAvatarUrl } from "@/avatar/groupAvatarCache";
import { t } from "@/i18n/locales";

const props = withDefaults(
  defineProps<{
    groupId?: number;
    avatarFileId?: number;
    name?: string;
    size?: number;
  }>(),
  { groupId: 0, avatarFileId: 0, name: "", size: 40 }
);

const url = ref("");
const failed = ref(false);
let seq = 0;

async function load(): Promise<void> {
  const current = ++seq;
  failed.value = false;
  if (!props.groupId || !props.avatarFileId) {
    url.value = "";
    return;
  }
  const resolved = await resolveGroupAvatarUrl(props.groupId, props.avatarFileId);
  if (current !== seq) return;
  url.value = resolved ?? "";
}

watch(
  () => [props.groupId, props.avatarFileId],
  () => {
    void load();
  },
  { immediate: true }
);

const initials = computed(() => {
  const label = (props.name || "").trim();
  if (!label) return t("群");
  return Array.from(label).slice(0, 2).join("");
});
</script>

<template>
  <span
    class="user-avatar"
    :class="{ round: false }"
    :style="{
      width: `${size}px`,
      height: `${size}px`,
      fontSize: `${Math.max(11, Math.round(size * 0.32))}px`,
      background: url && !failed ? '#e5e5e5' : '#07c160'
    }"
    :title="name"
    data-testid="group-avatar"
  >
    <img v-if="url && !failed" :src="url" :alt="name || 'group avatar'" data-testid="group-avatar-img" @error="failed = true; url = ''" />
    <span v-else class="avatar-initials">{{ initials }}</span>
  </span>
</template>
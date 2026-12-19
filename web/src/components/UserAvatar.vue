<script setup lang="ts">
import { computed, ref, watch } from "vue";

import { resolveAvatarUrl } from "@/avatar/avatarCache";
import { t } from "@/i18n/locales";

const props = withDefaults(
  defineProps<{
    userId?: number;
    avatarFileId?: number;
    name?: string;
    size?: number;
    group?: boolean;
  }>(),
  { userId: 0, avatarFileId: 0, name: "", size: 40, group: false }
);

const url = ref("");
const failed = ref(false);
let loadSeq = 0;

async function load(): Promise<void> {
  const seq = ++loadSeq;
  failed.value = false;
  if (props.group || !props.userId || !props.avatarFileId) {
    url.value = "";
    return;
  }
  const resolved = await resolveAvatarUrl(props.userId);
  if (seq !== loadSeq) return; // ignore stale responses after user/file changed
  url.value = resolved ?? "";
}

watch(
  () => [props.userId, props.avatarFileId, props.group],
  () => {
    void load();
  },
  { immediate: true }
);

const PALETTE = ["#5b8def", "#f2994a", "#27ae60", "#9b51e0", "#eb5757", "#2d9cdb", "#2f80ed", "#f2c94c"];

const initials = computed(() => {
  const label = (props.name || "").trim();
  if (!label) return props.group ? t("群") : "?";
  if (props.group) return t("群");
  const first = Array.from(label)[0] ?? "?";
  return first.toUpperCase();
});

const background = computed(() => {
  if (props.group) return "#07c160";
  const seed = props.userId > 0 ? props.userId : (props.name || "").charCodeAt(0) || 0;
  return PALETTE[Math.abs(Math.floor(seed)) % PALETTE.length];
});

function onError(): void {
  failed.value = true;
  url.value = "";
}
</script>

<template>
  <span
    class="user-avatar"
    :class="{ round: !group }"
    :style="{
      width: `${size}px`,
      height: `${size}px`,
      fontSize: `${Math.max(12, Math.round(size * 0.4))}px`,
      background: url && !failed ? '#e5e5e5' : background
    }"
    :title="name"
    data-testid="user-avatar"
  >
    <img v-if="url && !failed" :src="url" :alt="name || 'avatar'" data-testid="avatar-img" @error="onError" />
    <span v-else class="avatar-initials">{{ initials }}</span>
  </span>
</template>
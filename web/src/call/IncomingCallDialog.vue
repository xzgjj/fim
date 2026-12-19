<script setup lang="ts">
import { onBeforeUnmount, watch } from "vue";

import { RingtonePlayer } from "@/call/ringtone";
import BaseIcon from "@/components/BaseIcon.vue";
import type { CallMedia } from "@/types";

const props = defineProps<{
  visible: boolean;
  callerName: string;
  callerAvatarUrl?: string;
  media: CallMedia;
}>();

const emit = defineEmits<{
  (e: "accept"): void;
  (e: "reject"): void;
}>();

const ringtone = new RingtonePlayer();

watch(
  () => props.visible,
  (visible) => {
    if (visible) ringtone.start();
    else ringtone.stop();
  },
  { immediate: true }
);

onBeforeUnmount(() => ringtone.stop());
</script>

<template>
  <div v-if="visible" class="call-mask" data-testid="incoming-call-dialog" role="dialog" aria-modal="true">
    <div class="incoming-call-card">
      <div class="incoming-avatar">
        <img v-if="callerAvatarUrl" :src="callerAvatarUrl" alt="" />
        <span v-else aria-hidden="true">{{ callerName.slice(0, 1) || "?" }}</span>
      </div>
      <div class="incoming-name" data-testid="incoming-caller">{{ callerName }}</div>
      <div class="incoming-media" data-testid="incoming-media">
        {{ media === "video" ? $t("邀请你进行视频通话") : $t("邀请你进行语音通话") }}
      </div>
      <div class="incoming-actions">
        <button type="button" class="call-reject" data-testid="incoming-reject" @click="emit('reject')">
          <BaseIcon name="phone" :size="20" />
          {{ $t("拒绝") }}
        </button>
        <button type="button" class="call-accept" data-testid="incoming-accept" @click="emit('accept')">
          <BaseIcon :name="media === 'video' ? 'video-call' : 'phone'" :size="20" />
          {{ $t("接听") }}
        </button>
      </div>
    </div>
  </div>
</template>
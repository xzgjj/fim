<script setup lang="ts">
import { computed } from "vue";

import type { CallRecordContent } from "@/types";
import { callMediaText, callStatusText, formatDuration } from "@/utils/format";

const props = defineProps<{
  content: CallRecordContent;
}>();

const mediaText = computed(() => callMediaText(props.content.media));
const statusText = computed(() => callStatusText(props.content.status));
const durationText = computed(() => formatDuration(props.content.duration));
const icon = computed(() => (props.content.media === "video" ? "📹" : "📞"));
</script>

<template>
  <div class="media-call-record" data-testid="message-call-record">
    <span class="call-icon" aria-hidden="true">{{ icon }}</span>
    <div class="call-info">
      <span class="call-media" data-testid="call-media">{{ mediaText }}</span>
      <span class="call-duration" data-testid="call-duration">{{ durationText }}</span>
      <span class="call-status" data-testid="call-status">{{ statusText }}</span>
    </div>
  </div>
</template>
<script setup lang="ts">
import { computed } from "vue";

import { useConnectionStore } from "@/stores/connection";
import { t } from "@/i18n/locales";

const connection = useConnectionStore();

const extraMessage = computed(() => {
  if (connection.state === "kicked") {
    return connection.kickedMessage || t("你已被强制下线");
  }
  if (connection.authLost) return t("登录已失效，请重新登录");
  return "";
});
</script>

<template>
  <div class="status-banner" data-testid="connection-status">
    <span class="status-dot" :class="connection.state" />
    <span data-testid="connection-label">{{ connection.statusLabel }}</span>
    <span v-if="extraMessage" data-testid="connection-extra">{{ extraMessage }}</span>
  </div>
</template>
<script setup lang="ts">
import { RouterLink } from "vue-router";

import { useContactStore } from "@/stores/contact";

const contact = useContactStore();
</script>

<template>
  <nav class="app-nav" data-testid="app-nav">
    <RouterLink to="/" class="nav-link" active-class="active" data-testid="nav-chat">聊天</RouterLink>
    <RouterLink to="/contacts" class="nav-link" active-class="active" data-testid="nav-contacts">
      联系人
      <span v-if="contact.requestBadge > 0" class="nav-badge" data-testid="contact-badge">{{ contact.requestBadge }}</span>
    </RouterLink>
    <RouterLink to="/groups" class="nav-link" active-class="active" data-testid="nav-groups">群组</RouterLink>
  </nav>
</template>
<script setup lang="ts">
import { t } from "@/i18n/locales";
import { useRouter } from "vue-router";

import { useAdminStore } from "@/stores/admin";

const router = useRouter();
const admin = useAdminStore();

function logout(): void {
  admin.logout();
  void router.replace({ name: "admin-login" });
}
</script>

<template>
  <div class="admin-shell">
    <aside class="admin-nav">
      <h2>{{ t("管理后台") }}</h2>
      <nav>
        <RouterLink :to="{ name: 'admin-dashboard' }">{{ t("概览") }}</RouterLink>
        <RouterLink :to="{ name: 'admin-users' }">{{ t("用户管理") }}</RouterLink>
        <RouterLink :to="{ name: 'admin-groups' }">{{ t("群组管理") }}</RouterLink>
        <RouterLink :to="{ name: 'admin-logs' }">{{ t("日志查询") }}</RouterLink>
        <RouterLink v-if="admin.isSuper" :to="{ name: 'admin-configs' }">{{ t("系统配置") }}</RouterLink>
        <RouterLink v-if="admin.isSuper" :to="{ name: 'admin-announcements' }">{{ t("公告管理") }}</RouterLink>
        <RouterLink :to="{ name: 'admin-password' }">{{ t("修改密码") }}</RouterLink>
      </nav>
      <div class="admin-who">
        <span>{{ admin.admin?.username }}（{{ admin.admin?.role }}）</span>
        <button type="button" @click="logout">{{ t("退出登录") }}</button>
      </div>
    </aside>
    <main class="admin-main">
      <RouterView />
    </main>
  </div>
</template>

<style scoped>
.admin-shell { display: flex; min-height: 100vh; background: #f5f6f8; }
.admin-nav { width: 200px; padding: 16px; background: #1f2937; color: #fff; display: flex; flex-direction: column; gap: 16px; }
.admin-nav nav { display: flex; flex-direction: column; gap: 8px; }
.admin-nav a { color: #d1d5db; text-decoration: none; padding: 6px 8px; border-radius: 6px; }
.admin-nav a.router-link-active { background: #374151; color: #fff; }
.admin-who { margin-top: auto; display: flex; flex-direction: column; gap: 8px; font-size: 13px; }
.admin-main { flex: 1; padding: 24px; overflow: auto; }
</style>
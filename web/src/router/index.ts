import { createRouter, createWebHistory, type RouteRecordRaw } from "vue-router";

import { useAdminStore } from "@/stores/admin";
import { useAuthStore } from "@/stores/auth";
import ChatView from "@/views/ChatView.vue";
import LoginView from "@/views/LoginView.vue";

const ContactsView = () => import("@/views/ContactsView.vue");
const GroupsView = () => import("@/views/GroupsView.vue");
const FilesView = () => import("@/views/FilesView.vue");
const FavoritesView = () => import("@/views/FavoritesView.vue");
const AnnouncementsView = () => import("@/views/AnnouncementsView.vue");
const AdminLayout = () => import("@/views/admin/AdminLayout.vue");
const AdminLogin = () => import("@/views/admin/AdminLogin.vue");

const routes: RouteRecordRaw[] = [
  { path: "/login", name: "login", component: LoginView, meta: { public: true } },
  { path: "/", name: "chat", component: ChatView },
  { path: "/contacts", name: "contacts", component: ContactsView },
  { path: "/groups", name: "groups", component: GroupsView },
  { path: "/files", name: "files", component: FilesView },
  { path: "/favorites", name: "favorites", component: FavoritesView },
  { path: "/announcements", name: "announcements", component: AnnouncementsView },
  { path: "/admin/login", name: "admin-login", component: AdminLogin, meta: { public: true, admin: true } },
  {
    path: "/admin",
    component: AdminLayout,
    meta: { admin: true },
    children: [
      { path: "", redirect: { name: "admin-dashboard" } },
      { path: "dashboard", name: "admin-dashboard", component: () => import("@/views/admin/AdminDashboard.vue"), meta: { roles: ["super", "operator"] } },
      { path: "users", name: "admin-users", component: () => import("@/views/admin/AdminUsers.vue"), meta: { roles: ["super", "operator"] } },
      { path: "groups", name: "admin-groups", component: () => import("@/views/admin/AdminGroups.vue"), meta: { roles: ["super", "operator"] } },
      { path: "logs", name: "admin-logs", component: () => import("@/views/admin/AdminLogs.vue"), meta: { roles: ["super", "operator"] } },
      { path: "configs", name: "admin-configs", component: () => import("@/views/admin/AdminConfigs.vue"), meta: { roles: ["super"] } },
      { path: "announcements", name: "admin-announcements", component: () => import("@/views/admin/AdminAnnouncements.vue"), meta: { roles: ["super"] } },
      { path: "password", name: "admin-password", component: () => import("@/views/admin/AdminPassword.vue"), meta: { roles: ["super", "operator"] } }
    ]
  },
  { path: "/:pathMatch(.*)*", redirect: "/" }
];

export const router = createRouter({
  history: createWebHistory(),
  routes
});

router.beforeEach((to) => {
  const isAdmin = to.meta.admin === true || to.path === "/admin" || to.path.startsWith("/admin/");
  if (isAdmin) {
    const admin = useAdminStore();
    const mustChange = admin.admin?.mustChangePassword === true;
    if (to.name === "admin-login") {
      if (!admin.isAuthenticated) return true;
      return { name: mustChange ? "admin-password" : "admin-dashboard" };
    }
    if (!admin.isAuthenticated) return { name: "admin-login" };
    if (mustChange && to.name !== "admin-password") return { name: "admin-password" };
    const roles = to.meta.roles as string[] | undefined;
    if (roles && !roles.includes(admin.admin?.role ?? "")) return { name: "admin-dashboard" };
    return true;
  }
  const auth = useAuthStore();
  if (to.meta.public !== true && !auth.isAuthenticated) return { name: "login" };
  if (to.name === "login" && auth.isAuthenticated && to.query.add !== "1") return { name: "chat" };
  return true;
});
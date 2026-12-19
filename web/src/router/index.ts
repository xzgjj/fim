import { createRouter, createWebHistory, type RouteRecordRaw } from "vue-router";

import { useAuthStore } from "@/stores/auth";
import ChatView from "@/views/ChatView.vue";
import LoginView from "@/views/LoginView.vue";

const ContactsView = () => import("@/views/ContactsView.vue");
const GroupsView = () => import("@/views/GroupsView.vue");
const FilesView = () => import("@/views/FilesView.vue");
const FavoritesView = () => import("@/views/FavoritesView.vue");

const routes: RouteRecordRaw[] = [
  { path: "/login", name: "login", component: LoginView, meta: { public: true } },
  { path: "/", name: "chat", component: ChatView },
  { path: "/contacts", name: "contacts", component: ContactsView },
  { path: "/groups", name: "groups", component: GroupsView },
  { path: "/files", name: "files", component: FilesView },
  { path: "/favorites", name: "favorites", component: FavoritesView },
  { path: "/:pathMatch(.*)*", redirect: "/" }
];

export const router = createRouter({
  history: createWebHistory(),
  routes
});

router.beforeEach((to) => {
  const auth = useAuthStore();
  if (to.meta.public !== true && !auth.isAuthenticated) return { name: "login" };
  if (to.name === "login" && auth.isAuthenticated && to.query.add !== "1") return { name: "chat" };
  return true;
});
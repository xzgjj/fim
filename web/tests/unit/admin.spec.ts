import { createPinia, setActivePinia } from "pinia";
import { beforeEach, describe, expect, it, vi } from "vitest";

const loginMock = vi.fn();
vi.mock("@/api/admin", () => ({
  adminLogin: (...args: unknown[]) => loginMock(...args),
  setAdminToken: vi.fn()
}));

import { useAdminStore } from "@/stores/admin";

describe("admin store", () => {
  beforeEach(() => {
    localStorage.clear();
    loginMock.mockReset();
    setActivePinia(createPinia());
  });

  it("stores session on login and clears it on logout", async () => {
    loginMock.mockResolvedValue({
      token: "admin-jwt",
      expiresIn: 3600,
      admin: { adminId: 1, username: "admin", role: "super" }
    });
    const store = useAdminStore();
    expect(store.isAuthenticated).toBe(false);
    await store.login("admin", "secret");
    expect(store.isAuthenticated).toBe(true);
    expect(store.isSuper).toBe(true);
    expect(localStorage.getItem("fim.admin.session")).toContain("admin-jwt");
    store.logout();
    expect(store.isAuthenticated).toBe(false);
    expect(localStorage.getItem("fim.admin.session")).toBeNull();
  });

  it("propagates login failure without creating a session", async () => {
    loginMock.mockRejectedValue(new Error("账号或密码错误"));
    const store = useAdminStore();
    await expect(store.login("admin", "bad")).rejects.toThrow("账号或密码错误");
    expect(store.isAuthenticated).toBe(false);
  });
});
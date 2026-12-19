import { createPinia, setActivePinia } from "pinia";
import { flushPromises, mount } from "@vue/test-utils";

import { authApi } from "@/api/auth";
import { userApi } from "@/api/user";
import { clearAvatarCache, invalidateAvatarUrl, resolveAvatarUrl } from "@/avatar/avatarCache";
import UserAvatar from "@/components/UserAvatar.vue";
import { useAuthStore, describeDevice } from "@/stores/auth";

describe("auth register, avatar cache and avatar rendering", () => {
  beforeEach(() => {
    localStorage.clear();
    clearAvatarCache();
    vi.restoreAllMocks();
    setActivePinia(createPinia());
  });

  it("registers with account/password/nickname/deviceId then logs in automatically", async () => {
    const store = useAuthStore();
    const register = vi.spyOn(authApi, "register").mockResolvedValue({ userId: 9 });
    const login = vi.spyOn(authApi, "login").mockResolvedValue({
      accessToken: "a1",
      refreshToken: "r1",
      expiresIn: 3600,
      user: { userId: 9, account: "newuser01", nickname: "新用户" }
    });
    await store.register("newuser01", "Passw0rd123", "新用户");
    expect(register).toHaveBeenCalledWith("newuser01", "Passw0rd123", "新用户", store.deviceId);
    expect(login).toHaveBeenCalledWith("newuser01", "Passw0rd123", store.deviceId, expect.any(String));
    expect(store.isAuthenticated).toBe(true);
    expect(store.user?.nickname).toBe("新用户");
    expect(localStorage.getItem("fim.session")).toContain("newuser01");
  });

  it("converts raw user agents into stable device family labels", () => {
    expect(
      describeDevice("Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/120.0.0.0 Safari/537.36")
    ).toBe("Windows · Chrome");
    expect(describeDevice("Mozilla/5.0 (Macintosh; Intel Mac OS X 14.0) Firefox/121.0")).toBe("macOS · Firefox");
    expect(describeDevice("Mozilla/5.0 (iPhone; CPU iPhone OS 17_0) Mobile/15E148 Safari/604.1")).toBe("iOS · Safari");
    expect(describeDevice("")).toBe("Web · Browser");
  });

  it("persists profile updates through setUser", () => {
    const store = useAuthStore();
    store.applyLogin({
      accessToken: "a1",
      refreshToken: "r1",
      expiresIn: 3600,
      user: { userId: 9, account: "newuser01", nickname: "旧昵称" }
    });
    store.setUser({ userId: 9, account: "newuser01", nickname: "新昵称", avatarFileId: 21 });
    expect(store.user?.avatarFileId).toBe(21);
    expect(localStorage.getItem("fim.session")).toContain("新昵称");
  });

  it("single-flights avatar requests, caches signed URLs and honors invalidation", async () => {
    const avatar = vi.spyOn(userApi, "avatar").mockResolvedValue({
      fileId: 7,
      url: "https://signed/avatar?1",
      expiresAt: Date.now() + 120_000
    });
    const [a, b] = await Promise.all([resolveAvatarUrl(5), resolveAvatarUrl(5)]);
    expect(a).toBe("https://signed/avatar?1");
    expect(b).toBe(a);
    expect(avatar).toHaveBeenCalledTimes(1);
    await resolveAvatarUrl(5);
    expect(avatar).toHaveBeenCalledTimes(1);
    invalidateAvatarUrl(5);
    avatar.mockResolvedValue({ fileId: 7, url: "https://signed/avatar?2", expiresAt: Date.now() + 300_000 });
    await expect(resolveAvatarUrl(5)).resolves.toBe("https://signed/avatar?2");
    expect(avatar).toHaveBeenCalledTimes(2);
  });

  it("returns null for users without avatar and falls back to cached URL on error", async () => {
    expect(await resolveAvatarUrl(0)).toBeNull();
    vi.spyOn(userApi, "avatar").mockResolvedValue({ fileId: 0, url: "", expiresAt: 0 });
    await expect(resolveAvatarUrl(6)).resolves.toBeNull();
    await expect(resolveAvatarUrl(6)).resolves.toBeNull();
  });

  it("renders initials until a signed avatar URL loads", async () => {
    vi.spyOn(userApi, "avatar").mockResolvedValue({
      fileId: 3,
      url: "https://signed/avatar",
      expiresAt: Date.now() + 300_000
    });
    const wrapper = mount(UserAvatar, {
      props: { userId: 5, avatarFileId: 3, name: "张三", size: 44 }
    });
    expect(wrapper.find(".avatar-initials").text()).toBe("张");
    await flushPromises();
    const img = wrapper.get("img");
    expect(img.attributes("src")).toBe("https://signed/avatar");
    expect(img.attributes("alt")).toBe("张三");
  });

  it("renders a group avatar fallback without calling the user avatar API", async () => {
    const spy = vi.spyOn(userApi, "avatar");
    const wrapper = mount(UserAvatar, { props: { group: true, name: "项目群", size: 40 } });
    await flushPromises();
    expect(wrapper.find(".avatar-initials").text()).toBe("群");
    expect(wrapper.find("img").exists()).toBe(false);
    expect(spy).not.toHaveBeenCalled();
  });
});
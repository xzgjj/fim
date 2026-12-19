import { beforeEach, describe, expect, it, vi } from "vitest";

const groupAvatarApi = vi.hoisted(() => vi.fn());

vi.mock("@/api/group", () => ({ groupAvatar: groupAvatarApi }));

import { clearGroupAvatarCache, invalidateGroupAvatar, resolveGroupAvatarUrl } from "@/avatar/groupAvatarCache";

describe("groupAvatarCache", () => {
  beforeEach(() => {
    clearGroupAvatarCache();
    groupAvatarApi.mockReset();
  });

  it("非法参数不发请求", async () => {
    await expect(resolveGroupAvatarUrl(0, 10)).resolves.toBeNull();
    await expect(resolveGroupAvatarUrl(1, 0)).resolves.toBeNull();
    expect(groupAvatarApi).not.toHaveBeenCalled();
  });

  it("同一群同一头像只请求一次", async () => {
    groupAvatarApi.mockResolvedValue({ fileId: 9, url: "https://cdn/1", expiresAt: Date.now() + 60_000 });
    const [a, b] = await Promise.all([resolveGroupAvatarUrl(1, 9), resolveGroupAvatarUrl(1, 9)]);
    expect(a).toBe("https://cdn/1");
    expect(b).toBe("https://cdn/1");
    expect(groupAvatarApi).toHaveBeenCalledTimes(1);
    await resolveGroupAvatarUrl(1, 9);
    expect(groupAvatarApi).toHaveBeenCalledTimes(1);
  });

  it("换头像后 key 变化会重新请求", async () => {
    groupAvatarApi
      .mockResolvedValueOnce({ fileId: 9, url: "https://cdn/1", expiresAt: Date.now() + 60_000 })
      .mockResolvedValueOnce({ fileId: 10, url: "https://cdn/2", expiresAt: Date.now() + 60_000 });
    expect(await resolveGroupAvatarUrl(1, 9)).toBe("https://cdn/1");
    expect(await resolveGroupAvatarUrl(1, 10)).toBe("https://cdn/2");
    expect(groupAvatarApi).toHaveBeenCalledTimes(2);
  });

  it("invalidate 后强制刷新，force 参数同样绕过缓存", async () => {
    groupAvatarApi.mockResolvedValue({ fileId: 9, url: "https://cdn/1", expiresAt: Date.now() + 60_000 });
    await resolveGroupAvatarUrl(1, 9);
    invalidateGroupAvatar(1);
    await resolveGroupAvatarUrl(1, 9);
    expect(groupAvatarApi).toHaveBeenCalledTimes(2);
    await resolveGroupAvatarUrl(1, 9, true);
    expect(groupAvatarApi).toHaveBeenCalledTimes(3);
  });

  it("请求失败时返回空而不是抛错，且不缓存空结果", async () => {
    groupAvatarApi.mockRejectedValueOnce(new Error("boom"));
    await expect(resolveGroupAvatarUrl(2, 5)).resolves.toBeNull();
    groupAvatarApi.mockResolvedValueOnce({ fileId: 5, url: "https://cdn/5", expiresAt: Date.now() + 60_000 });
    expect(await resolveGroupAvatarUrl(2, 5)).toBe("https://cdn/5");
  });

  it("服务端返回空 url 时记为无头像", async () => {
    groupAvatarApi.mockResolvedValue({ fileId: 0, url: "", expiresAt: 0 });
    await expect(resolveGroupAvatarUrl(3, 4)).resolves.toBeNull();
    await resolveGroupAvatarUrl(3, 4);
    expect(groupAvatarApi).toHaveBeenCalledTimes(1);
  });
});
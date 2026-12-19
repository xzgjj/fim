import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { beforeEach, describe, expect, it, vi } from "vitest";

const router = vi.hoisted(() => ({ push: vi.fn(), replace: vi.fn() }));
const archive = vi.hoisted(() => ({
  listChatFiles: vi.fn(),
  listFavorites: vi.fn(),
  addFavorite: vi.fn(),
  removeFavorite: vi.fn()
}));

vi.mock("vue-router", () => ({
  useRouter: () => router,
  useRoute: () => ({ query: {} })
}));
vi.mock("@/api/archive", () => archive);

import FavoritesView from "@/views/FavoritesView.vue";
import FilesView from "@/views/FilesView.vue";
import { useAuthStore } from "@/stores/auth";
import { useContactStore } from "@/stores/contact";
import { useConversationStore } from "@/stores/conversation";
import { MSG_TYPE_FILE, MSG_TYPE_IMAGE, MSG_TYPE_TEXT } from "@/types";

const MediaStub = {
  props: ["fileId"],
  template: `<span class="media-stub" :data-file-id="fileId" />`
};

const stubs = {
  AppNav: true,
  MessageImage: MediaStub,
  MessageFile: MediaStub,
  MessageVoice: MediaStub,
  MessageVideo: MediaStub
};

function login(): void {
  setActivePinia(createPinia());
  useAuthStore().applyLogin({
    accessToken: "a",
    refreshToken: "r",
    expiresIn: 3600,
    user: { userId: 1, account: "alice", nickname: "Alice" }
  });
  // 页面会顺带拉会话与好友列表；这里阻断真实网络，避免 onMounted 悬挂。
  vi.spyOn(useConversationStore(), "fetchList").mockResolvedValue(undefined);
  vi.spyOn(useContactStore(), "fetchFriends").mockResolvedValue(undefined);
}

describe("FilesView", () => {
  beforeEach(() => {
    localStorage.clear();
    login();
    archive.listChatFiles.mockReset();
  });

  it("首屏按会话加载并渲染文件卡片", async () => {
    archive.listChatFiles.mockResolvedValue({
      items: [
        { messageId: 21, conversationId: 10, senderId: 2, msgType: MSG_TYPE_IMAGE, content: { fileId: 900, width: 100, height: 80 }, createdAt: 1700000000000 },
        { messageId: 20, conversationId: 10, senderId: 2, msgType: MSG_TYPE_FILE, content: { fileId: 901, name: "报价.pdf", size: 2048 }, createdAt: 1700000000000 }
      ],
      hasMore: true,
      nextCursor: 20
    });
    const wrapper = mount(FilesView, { global: { stubs } });
    await flushPromises();
    expect(archive.listChatFiles).toHaveBeenCalledWith(expect.objectContaining({ limit: expect.any(Number) }));
    expect(wrapper.findAll('[data-testid^="file-item-"]')).toHaveLength(2);
    expect(wrapper.find('[data-testid="files-load-more"]').exists()).toBe(true);
    expect(wrapper.text()).toContain("会话 10");
  });

  it("分类切换只过滤本地列表，不重新请求", async () => {
    archive.listChatFiles.mockResolvedValue({
      items: [
        { messageId: 2, conversationId: 10, senderId: 2, msgType: MSG_TYPE_IMAGE, content: { fileId: 900 }, createdAt: 1 },
        { messageId: 1, conversationId: 10, senderId: 2, msgType: MSG_TYPE_FILE, content: { fileId: 901, name: "a.txt" }, createdAt: 1 }
      ],
      hasMore: false
    });
    const wrapper = mount(FilesView, { global: { stubs } });
    await flushPromises();
    await wrapper.get('[data-testid="files-tab-image"]').trigger("click");
    expect(wrapper.findAll('[data-testid^="file-item-"]')).toHaveLength(1);
    expect(archive.listChatFiles).toHaveBeenCalledTimes(1);
  });

  it("空列表给出可读提示", async () => {
    archive.listChatFiles.mockResolvedValue({ items: [], hasMore: false });
    const wrapper = mount(FilesView, { global: { stubs } });
    await flushPromises();
    expect(wrapper.find('[data-testid="files-empty"]').exists()).toBe(true);
  });

  it("请求失败展示错误而不是崩溃", async () => {
    archive.listChatFiles.mockRejectedValue(new Error("网络异常"));
    const wrapper = mount(FilesView, { global: { stubs } });
    await flushPromises();
    expect(wrapper.get('[data-testid="files-error"]').text()).toBe("网络异常");
    // 出错时只展示错误横幅，不再同时显示「暂无聊天文件」空态。
    expect(wrapper.find('[data-testid="files-empty"]').exists()).toBe(false);
  });
});

describe("FavoritesView", () => {
  beforeEach(() => {
    localStorage.clear();
    login();
    archive.listFavorites.mockReset();
    archive.removeFavorite.mockReset();
  });

  it("渲染文本与媒体类收藏", async () => {
    archive.listFavorites.mockResolvedValue({
      items: [
        { favoriteId: 9, messageId: 31, conversationId: 10, senderId: 2, msgType: MSG_TYPE_TEXT, content: { text: "明天见" }, createdAt: 1 },
        { favoriteId: 8, messageId: 30, conversationId: 10, senderId: 2, msgType: MSG_TYPE_IMAGE, content: { fileId: 77 }, createdAt: 1 }
      ],
      hasMore: false
    });
    const wrapper = mount(FavoritesView, { global: { stubs } });
    await flushPromises();
    expect(wrapper.findAll('[data-testid^="favorite-item-"]')).toHaveLength(2);
    expect(wrapper.text()).toContain("明天见");
    expect(wrapper.findAll(".media-stub")).toHaveLength(1);
  });

  it("取消收藏后从列表移除", async () => {
    archive.listFavorites.mockResolvedValue({
      items: [
        { favoriteId: 9, messageId: 31, conversationId: 10, senderId: 2, msgType: MSG_TYPE_TEXT, content: { text: "hi" }, createdAt: 1 }
      ],
      hasMore: false
    });
    archive.removeFavorite.mockResolvedValue({ favoriteId: 9 });
    const { ElMessageBox } = await import("element-plus");
    vi.spyOn(ElMessageBox, "confirm").mockResolvedValue("confirm" as never);
    const wrapper = mount(FavoritesView, { global: { stubs } });
    await flushPromises();
    await wrapper.get('[data-testid="favorite-remove"]').trigger("click");
    await flushPromises();
    expect(archive.removeFavorite).toHaveBeenCalledWith(9);
    expect(wrapper.findAll('[data-testid^="favorite-item-"]')).toHaveLength(0);
  });

  it("自己发送的收藏显示为「我」，避免露出用户 ID", async () => {
    archive.listFavorites.mockResolvedValue({
      items: [
        { favoriteId: 7, messageId: 29, conversationId: 10, senderId: 1, msgType: MSG_TYPE_TEXT, content: { text: "我发的" }, createdAt: 1 }
      ],
      hasMore: false
    });
    const wrapper = mount(FavoritesView, { global: { stubs } });
    await flushPromises();
    expect(wrapper.get(".favorite-meta").text()).toContain("我");
    expect(wrapper.text()).not.toContain("用户 1");
  });

  it("收藏为空时提示去消息上收藏", async () => {
    archive.listFavorites.mockResolvedValue({ items: [], hasMore: false });
    const wrapper = mount(FavoritesView, { global: { stubs } });
    await flushPromises();
    expect(wrapper.find('[data-testid="favorites-empty"]').exists()).toBe(true);
  });
});
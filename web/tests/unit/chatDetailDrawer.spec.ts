import { flushPromises, mount } from "@vue/test-utils";
import { ElMessage, ElMessageBox } from "element-plus";
import { createPinia, setActivePinia } from "pinia";
import { beforeEach, describe, expect, it, vi } from "vitest";

const router = vi.hoisted(() => ({ push: vi.fn(), replace: vi.fn() }));

vi.mock("vue-router", () => ({ useRouter: () => router }));

import ChatDetailDrawer from "@/components/chat/ChatDetailDrawer.vue";
import { useAuthStore } from "@/stores/auth";
import { useConversationStore } from "@/stores/conversation";
import { useMessageStore } from "@/stores/message";
import { usePreferencesStore } from "@/stores/preferences";

function setup() {
  setActivePinia(createPinia());
  const auth = useAuthStore();
  auth.applyLogin({
    accessToken: "a",
    refreshToken: "r",
    expiresIn: 3600,
    user: { userId: 1, account: "alice", nickname: "Alice" }
  });
  const conversation = useConversationStore();
  const messageStore = useMessageStore();
  const prefs = usePreferencesStore();
  conversation.list = [
    {
      id: 20,
      type: 1,
      lastSeq: 3,
      pinned: false,
      peer: { userId: 9, account: "carol", nickname: "Carol", signature: "hello" }
    }
  ];
  messageStore.buckets = {
    20: { messages: [], byId: new Map(), byClient: new Map(), maxSeq: 3, hasMore: false, loadingMore: false, peerReadSeq: 0 }
  } as never;
  prefs.bindAccount(1);
  vi.spyOn(conversation, "pin").mockResolvedValue(undefined);
  return { auth, conversation, messageStore, prefs };
}

async function mountDrawer() {
  const stores = setup();
  const wrapper = mount(ChatDetailDrawer, {
    props: { modelValue: true, conversationId: 20 },
    global: { stubs: { ElDialog: true } }
  });
  await flushPromises();
  return { wrapper, ...stores };
}

describe("ChatDetailDrawer（单聊好友面板）", () => {
  beforeEach(() => {
    localStorage.clear();
    vi.spyOn(ElMessage, "success").mockImplementation(() => undefined as never);
    vi.spyOn(ElMessage, "error").mockImplementation(() => undefined as never);
  });

  it("只展示好友资料卡、通话、备注、聊天文件与偏好，不混入群聊能力", async () => {
    const { wrapper } = await mountDrawer();
    expect(wrapper.find('[data-testid="chat-detail"]').exists()).toBe(true);
    expect(wrapper.get('[data-testid="detail-peer-name"]').text()).toBe("Carol");
    expect(wrapper.text()).toContain("账号：carol");
    expect(wrapper.text()).toContain("hello");
    expect(wrapper.find('[data-testid="detail-call-audio"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="detail-call-video"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="detail-member-grid"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="detail-group-name"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="detail-notice-row"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="detail-peer-switch-mute"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="detail-peer-switch-pin"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="detail-peer-clear-history"]').exists()).toBe(true);
  });

  it("语音/视频通话以事件通知父组件并关闭面板", async () => {
    const { wrapper } = await mountDrawer();
    await wrapper.get('[data-testid="detail-call-audio"]').trigger("click");
    await wrapper.get('[data-testid="detail-call-video"]').trigger("click");
    expect(wrapper.emitted("call")).toEqual([["audio"], ["video"]]);
    expect(wrapper.emitted("update:modelValue")?.at(-1)).toEqual([false]);
  });

  it("备注保存到账号偏好并同步通讯录与对话标题", async () => {
    const { wrapper, prefs, conversation } = await mountDrawer();
    await wrapper.get('[data-testid="detail-peer-remark-edit"]').trigger("click");
    const input = wrapper.get('[data-testid="detail-peer-remark-input"]');
    await input.setValue("老同学");
    await input.trigger("keyup.enter");
    expect(prefs.remarkOf(20)).toBe("老同学");
    expect(prefs.remarkOfUser(9)).toBe("老同学");
    expect(conversation.titleOf(conversation.list[0]!)).toBe("老同学");
    await flushPromises();
    expect(wrapper.get('[data-testid="detail-peer-name"]').text()).toBe("老同学");
  });

  it("免打扰与置顶开关生效", async () => {
    const { wrapper, prefs, conversation } = await mountDrawer();
    const mute = wrapper.get('[data-testid="detail-peer-switch-mute"]');
    await mute.trigger("click");
    expect(prefs.isMuted(20)).toBe(true);
    const pin = wrapper.get('[data-testid="detail-peer-switch-pin"]');
    await pin.trigger("click");
    expect(conversation.pin).toHaveBeenCalledWith(20, true);
  });

  it("聊天文件入口跳到聊天文件页并关闭面板", async () => {
    const { wrapper } = await mountDrawer();
    await wrapper.get('[data-testid="detail-peer-files"]').trigger("click");
    expect(router.push).toHaveBeenCalledWith({ name: "files", query: { conversationId: "20" } });
  });

  it("清空聊天记录写入水位并通知父组件", async () => {
    const { wrapper, prefs } = await mountDrawer();
    vi.spyOn(ElMessageBox, "confirm").mockResolvedValue("confirm" as never);
    await wrapper.get('[data-testid="detail-peer-clear-history"]').trigger("click");
    await flushPromises();
    expect(prefs.clearedSeqOf(20)).toBe(3);
    expect(wrapper.emitted("cleared")).toEqual([[20]]);
  });

  it("取消确认时不改动任何状态", async () => {
    const { wrapper, prefs } = await mountDrawer();
    vi.spyOn(ElMessageBox, "confirm").mockRejectedValue(new Error("cancel"));
    await wrapper.get('[data-testid="detail-peer-clear-history"]').trigger("click");
    await flushPromises();
    expect(prefs.clearedSeqOf(20)).toBe(0);
    expect(wrapper.emitted("cleared")).toBeUndefined();
  });
});
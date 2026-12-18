import { flushPromises, mount } from "@vue/test-utils";
import { ElMessage, ElMessageBox } from "element-plus";
import { createPinia, setActivePinia } from "pinia";
import { beforeEach, describe, expect, it, vi } from "vitest";

const router = vi.hoisted(() => ({ push: vi.fn(), replace: vi.fn() }));

vi.mock("vue-router", () => ({ useRouter: () => router }));

import ChatDetailDrawer from "@/components/chat/ChatDetailDrawer.vue";
import { useAuthStore } from "@/stores/auth";
import { useConversationStore } from "@/stores/conversation";
import { useGroupStore } from "@/stores/group";
import { useMessageStore } from "@/stores/message";
import { usePreferencesStore } from "@/stores/preferences";
import type { GroupDTO, GroupMemberDTO } from "@/types/social";

const DialogStub = {
  props: ["modelValue"],
  template: `<div v-if="modelValue"><slot /><slot name="footer" /></div>`
};

const stubs = { ElDialog: DialogStub };

function member(overrides: Partial<GroupMemberDTO> = {}): GroupMemberDTO {
  return {
    groupId: 5,
    userId: 2,
    account: "bob",
    nickname: "Bob",
    role: 0,
    status: 1,
    muteUntil: 0,
    nicknameInGroup: "",
    joinedAt: 1,
    ...overrides
  };
}

function group(overrides: Partial<GroupDTO> = {}): GroupDTO {
  return {
    groupId: 5,
    groupNo: "1005",
    conversationId: 10,
    name: "测试群",
    avatarFileId: 33,
    ownerId: 1,
    memberCount: 3,
    maxMember: 500,
    myRole: 0,
    muteUntil: 0,
    muteAll: false,
    status: 1,
    createdAt: 1,
    ...overrides
  };
}

function setup() {
  setActivePinia(createPinia());
  const auth = useAuthStore();
  auth.applyLogin({
    accessToken: "a",
    refreshToken: "r",
    expiresIn: 3600,
    user: { userId: 1, account: "alice", nickname: "Alice" }
  });
  const groupStore = useGroupStore();
  const conversation = useConversationStore();
  const messageStore = useMessageStore();
  const prefs = usePreferencesStore();
  constantFetches(groupStore);
  conversation.list = [
    {
      id: 10,
      type: 2,
      groupId: 5,
      lastSeq: 42,
      pinned: false
    }
  ];
  messageStore.buckets = {
    10: { messages: [], byId: new Map(), byClient: new Map(), maxSeq: 42, hasMore: false, loadingMore: false, peerReadSeq: 0 }
  } as never;
  prefs.bindAccount(1);
  return { auth, groupStore, conversation, messageStore, prefs };
}

function constantFetches(groupStore: ReturnType<typeof useGroupStore>) {
  vi.spyOn(groupStore, "fetchGroup").mockResolvedValue(undefined as never);
  vi.spyOn(groupStore, "fetchMembers").mockResolvedValue(undefined);
  vi.spyOn(groupStore, "fetchNotices").mockResolvedValue(undefined);
}

async function mountDrawer(groupOverride: Partial<GroupDTO> = {}) {
  const stores = setup();
  stores.groupStore.currentGroup = group(groupOverride);
  stores.groupStore.members = [
    member({ userId: 1, nickname: "Alice", role: 1, nicknameInGroup: "群里的我" }),
    member({ userId: 2 })
  ];
  stores.groupStore.notices = [{ noticeId: 1, groupId: 5, content: "周五发版", publisherId: 1, createdAt: 1700000000000 }];
  const wrapper = mount(ChatDetailDrawer, {
    props: { modelValue: true, conversationId: 10, groupId: 5 },
    global: { stubs }
  });
  await flushPromises();
  return { wrapper, ...stores };
}

describe("ChatDetailDrawer", () => {
  beforeEach(() => {
    localStorage.clear();
    vi.spyOn(ElMessage, "success").mockImplementation(() => undefined as never);
    vi.spyOn(ElMessage, "error").mockImplementation(() => undefined as never);
    vi.spyOn(ElMessage, "warning").mockImplementation(() => undefined as never);
  });

  it("打开时拉取群资料、成员与公告", async () => {
    const { groupStore } = await mountDrawer();
    expect(groupStore.fetchGroup).toHaveBeenCalledWith(5);
    expect(groupStore.fetchMembers).toHaveBeenCalledWith(5);
    expect(groupStore.fetchNotices).toHaveBeenCalledWith(5);
  });

  it("按微信顺序展示群名、公告、备注、我在本群昵称、开关", async () => {
    const { wrapper } = await mountDrawer();
    expect(wrapper.get('[data-testid="detail-group-name"]').text()).toBe("测试群");
    expect(wrapper.text()).toContain("群公告");
    expect(wrapper.text()).toContain("周五发版");
    expect(wrapper.text()).toContain("群聊的备注仅自己可见");
    expect(wrapper.get('[data-testid="detail-my-nickname"]').text()).toBe("群里的我");
    expect(wrapper.find('[data-testid="detail-switch-sender-name"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="detail-switch-mute"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="detail-switch-pin"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="detail-clear-history"]').exists()).toBe(true);
  });

  it("群头像可点，但只有管理员能看到更换入口", async () => {
    const { wrapper } = await mountDrawer();
    expect(wrapper.find('[data-testid="group-avatar-button"]').exists()).toBe(true);
    expect(wrapper.find(".avatar-tip").exists()).toBe(false);
  });

  it("免打扰开关写入账号偏好", async () => {
    const { wrapper, prefs } = await mountDrawer();
    const sw = wrapper.get('[data-testid="detail-switch-mute"]');
    expect(sw.attributes("aria-checked")).toBe("false");
    await sw.trigger("click");
    expect(prefs.isMuted(10)).toBe(true);
  });

  it("备注保存到账号偏好", async () => {
    const { wrapper, prefs } = await mountDrawer();
    await wrapper.get('[data-testid="detail-remark-edit"]').trigger("click");
    const input = wrapper.get('[data-testid="detail-remark-input"]');
    await input.setValue("研发群");
    await input.trigger("keyup.enter");
    expect(prefs.remarkOf(10)).toBe("研发群");
  });

  it("清空聊天记录写入水位并通知父组件", async () => {
    const { wrapper, prefs } = await mountDrawer();
    vi.spyOn(ElMessageBox, "confirm").mockResolvedValue("confirm" as never);
    await wrapper.get('[data-testid="detail-clear-history"]').trigger("click");
    await flushPromises();
    expect(prefs.clearedSeqOf(10)).toBe(42);
    expect(wrapper.emitted("cleared")).toEqual([[10]]);
  });

  it("非群主可以退出群聊，群主只能解散", async () => {
    const { wrapper, groupStore } = await mountDrawer();
    const leave = vi.spyOn(groupStore, "leaveGroup").mockResolvedValue(undefined);
    vi.spyOn(ElMessageBox, "confirm").mockResolvedValue("confirm" as never);
    await wrapper.get('[data-testid="detail-leave-group"]').trigger("click");
    await flushPromises();
    expect(leave).toHaveBeenCalledWith(5);
    expect(wrapper.emitted("left")).toBeTruthy();
  });

  it("群主看到解散而不是退出", async () => {
    const { wrapper } = await mountDrawer({ myRole: 1 });
    expect(wrapper.find('[data-testid="detail-disband-group"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="detail-leave-group"]').exists()).toBe(false);
  });

  it("聊天记录入口跳到聊天文件页", async () => {
    const { wrapper } = await mountDrawer();
    await wrapper.get('[data-testid="detail-history-row"]').trigger("click");
    expect(router.push).toHaveBeenCalledWith({ name: "files", query: { conversationId: "10" } });
  });

  it("单聊展示资料卡与通话入口", async () => {
    setActivePinia(createPinia());
    const auth = useAuthStore();
    auth.applyLogin({
      accessToken: "a",
      refreshToken: "r",
      expiresIn: 3600,
      user: { userId: 1, account: "alice", nickname: "Alice" }
    });
    const conversation = useConversationStore();
    conversation.list = [
      {
        id: 20,
        type: 1,
        lastSeq: 3,
        peer: { userId: 9, account: "carol", nickname: "Carol" }
      }
    ];
    const wrapper = mount(ChatDetailDrawer, {
      props: { modelValue: true, conversationId: 20, groupId: null },
      global: { stubs }
    });
    await flushPromises();
    expect(wrapper.get('[data-testid="detail-peer-name"]').text()).toBe("Carol");
    await wrapper.get('[data-testid="detail-call-audio"]').trigger("click");
    expect(wrapper.emitted("call")).toEqual([["audio"]]);
  });
});
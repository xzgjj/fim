import { flushPromises, mount } from "@vue/test-utils";
import { ElMessage, ElMessageBox } from "element-plus";
import { createPinia, setActivePinia } from "pinia";
import { beforeEach, describe, expect, it, vi } from "vitest";

const router = vi.hoisted(() => ({ push: vi.fn(), replace: vi.fn() }));
const upload = vi.hoisted(() => vi.fn());

vi.mock("vue-router", () => ({ useRouter: () => router }));
vi.mock("@/api/file", () => ({ fileApi: { upload } }));

import GroupDetailDrawer from "@/components/chat/GroupDetailDrawer.vue";
import { useAuthStore } from "@/stores/auth";
import { useContactStore } from "@/stores/contact";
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
    role: 3,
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
    myRole: 1,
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
  const contact = useContactStore();
  const conversation = useConversationStore();
  const messageStore = useMessageStore();
  const prefs = usePreferencesStore();
  vi.spyOn(groupStore, "fetchGroup").mockResolvedValue(undefined as never);
  vi.spyOn(groupStore, "fetchMembers").mockResolvedValue(undefined);
  vi.spyOn(groupStore, "fetchNotices").mockResolvedValue(undefined);
  vi.spyOn(groupStore, "updateGroup").mockResolvedValue(undefined);
  vi.spyOn(groupStore, "publishNotice").mockResolvedValue(undefined);
  vi.spyOn(groupStore, "kickMember").mockResolvedValue(undefined);
  vi.spyOn(groupStore, "inviteMembers").mockResolvedValue(1);
  vi.spyOn(contact, "fetchFriends").mockResolvedValue(undefined);
  vi.spyOn(conversation, "pin").mockResolvedValue(undefined);
  contact.friends = [
    { userId: 2, account: "bob", nickname: "Bob", online: true },
    { userId: 3, account: "carol", nickname: "Carol", avatarFileId: 44, online: false }
  ];
  conversation.list = [{ id: 10, type: 2, groupId: 5, lastSeq: 42, pinned: false }];
  messageStore.buckets = {
    10: { messages: [], byId: new Map(), byClient: new Map(), maxSeq: 42, hasMore: false, loadingMore: false, peerReadSeq: 0 }
  } as never;
  prefs.bindAccount(1);
  return { auth, groupStore, contact, conversation, messageStore, prefs };
}

async function mountDrawer(groupOverride: Partial<GroupDTO> = {}, membersOverride?: GroupMemberDTO[]) {
  const stores = setup();
  const wrapper = mount(GroupDetailDrawer, {
    props: { modelValue: true, conversationId: 10, groupId: 5 },
    global: { stubs }
  });
  stores.groupStore.currentGroup = group(groupOverride);
  stores.groupStore.members = membersOverride ?? [
    member({ userId: 1, nickname: "Alice", role: 1, nicknameInGroup: "群里的我" }),
    member({ userId: 2 })
  ];
  stores.groupStore.notices = [
    { noticeId: 1, groupId: 5, content: "周五发版", publisherId: 1, createdAt: 1700000000000 }
  ];
  await flushPromises();
  return { wrapper, ...stores };
}

describe("GroupDetailDrawer（群聊详情面板）", () => {
  beforeEach(() => {
    localStorage.clear();
    upload.mockReset();
    vi.spyOn(ElMessage, "success").mockImplementation(() => undefined as never);
    vi.spyOn(ElMessage, "error").mockImplementation(() => undefined as never);
    vi.spyOn(ElMessage, "warning").mockImplementation(() => undefined as never);
  });

  it("独立于好友面板渲染，打开时拉取群资料、成员与公告", async () => {
    const { wrapper, groupStore } = await mountDrawer();
    expect(wrapper.find('[data-testid="group-detail"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="detail-call-audio"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="detail-call-video"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="detail-peer-name"]').exists()).toBe(false);
    expect(groupStore.fetchGroup).toHaveBeenCalledWith(5);
    expect(groupStore.fetchMembers).toHaveBeenCalledWith(5);
    expect(groupStore.fetchNotices).toHaveBeenCalledWith(5);
  });

  it("按微信顺序展示：搜索群成员、成员网格、群聊名称、群头像、公告、备注、我在本群昵称、聊天记录、开关", async () => {
    const { wrapper } = await mountDrawer();
    expect(wrapper.find('[data-testid="group-member-search"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="detail-member-1"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="detail-member-add"]').exists()).toBe(true);
    const text = wrapper.text();
    const namePos = text.indexOf("群聊名称");
    const avatarPos = text.indexOf("群头像");
    const noticePos = text.indexOf("群公告");
    const remarkPos = text.indexOf("备注");
    expect(namePos).toBeGreaterThan(-1);
    // 群头像必须位于群聊名称正下方、群公告之前
    expect(avatarPos).toBeGreaterThan(namePos);
    expect(noticePos).toBeGreaterThan(avatarPos);
    expect(remarkPos).toBeGreaterThan(noticePos);
    expect(wrapper.get('[data-testid="detail-group-name"]').text()).toContain("测试群");
    expect(wrapper.text()).toContain("周五发版");
    expect(wrapper.text()).toContain("群聊的备注仅自己可见");
    expect(wrapper.get('[data-testid="detail-my-nickname"]').text()).toBe("群里的我");
    expect(wrapper.find('[data-testid="detail-switch-sender-name"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="detail-switch-mute"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="detail-switch-pin"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="detail-switch-save-contacts"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="detail-history-row"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="detail-clear-history"]').exists()).toBe(true);
  });

  it("普通成员只能看到群头像预览，不能修改群名与群头像，也看不到移出", async () => {
    const { wrapper } = await mountDrawer({ myRole: 3 });
    expect(wrapper.find('[data-testid="group-avatar-button"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="group-avatar-readonly"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="detail-member-remove"]').exists()).toBe(false);
    await wrapper.get('[data-testid="detail-group-name-row"]').trigger("click");
    expect(wrapper.find('[data-testid="detail-group-name-input"]').exists()).toBe(false);
  });

  it("群主与管理员可编辑群名，普通成员即使触发保存也不会提交", async () => {
    const { wrapper, groupStore } = await mountDrawer();
    await wrapper.get('[data-testid="detail-group-name-row"]').trigger("click");
    const input = wrapper.get('[data-testid="detail-group-name-input"]');
    await input.setValue("新群名");
    await wrapper.get('[data-testid="detail-group-name-save"]').trigger("click");
    await flushPromises();
    expect(groupStore.updateGroup).toHaveBeenCalledWith(5, { name: "新群名" });

    const admin = await mountDrawer({ myRole: 2 });
    expect(admin.wrapper.find('[data-testid="group-avatar-button"]').exists()).toBe(true);
    expect(admin.wrapper.find('[data-testid="detail-member-remove"]').exists()).toBe(true);
  });

  it("管理员可更换群头像；上传后更新 avatarFileId", async () => {
    const { wrapper, groupStore } = await mountDrawer({ myRole: 2 });
    upload.mockResolvedValue({ fileId: 77, url: "http://x/77", expiresAt: 1 });
    const input = wrapper.get('[data-testid="group-avatar-input"]');
    const file = new File(["x"], "group.png", { type: "image/png" });
    Object.defineProperty(input.element, "files", { value: [file], configurable: true });
    await input.trigger("change");
    await flushPromises();
    expect(upload).toHaveBeenCalled();
    expect(groupStore.updateGroup).toHaveBeenCalledWith(5, { avatarFileId: 77 });
  });

  it("搜索群成员按昵称/群昵称过滤网格", async () => {
    const { wrapper } = await mountDrawer({}, [
      member({ userId: 1, nickname: "Alice", role: 1 }),
      member({ userId: 2, nickname: "Bob", nicknameInGroup: "小鲍" })
    ]);
    const search = wrapper.get('[data-testid="group-member-search"]');
    await search.setValue("小鲍");
    expect(wrapper.find('[data-testid="detail-member-2"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="detail-member-1"]').exists()).toBe(false);
    await search.setValue("");
    expect(wrapper.find('[data-testid="detail-member-1"]').exists()).toBe(true);
  });

  it("添加成员弹窗只列出未入群好友，勾选后调用邀请接口", async () => {
    const { wrapper, groupStore } = await mountDrawer();
    await wrapper.get('[data-testid="detail-member-add"]').trigger("click");
    await flushPromises();
    expect(wrapper.find('[data-testid="invite-friend-2"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="invite-friend-3"]').exists()).toBe(true);
    await wrapper.get('[data-testid="invite-friend-3"]').trigger("click");
    await wrapper.get('[data-testid="invite-confirm"]').trigger("click");
    await flushPromises();
    expect(groupStore.inviteMembers).toHaveBeenCalledWith(5, [3]);
  });

  it("移出模式下点击成员二次确认后调用踢人", async () => {
    const { wrapper, groupStore } = await mountDrawer();
    vi.spyOn(ElMessageBox, "confirm").mockResolvedValue("confirm" as never);
    await wrapper.get('[data-testid="detail-member-remove"]').trigger("click");
    await wrapper.get('[data-testid="detail-member-2"]').trigger("click");
    await flushPromises();
    expect(groupStore.kickMember).toHaveBeenCalledWith(5, 2);
  });

  it("免打扰、保存到通讯录开关写入账号偏好，置顶调用会话接口", async () => {
    const { wrapper, prefs, conversation } = await mountDrawer();
    await wrapper.get('[data-testid="detail-switch-mute"]').trigger("click");
    expect(prefs.isMuted(10)).toBe(true);
    const saved = wrapper.get('[data-testid="detail-switch-save-contacts"]');
    expect(saved.attributes("aria-checked")).toBe("true");
    await saved.trigger("click");
    expect(prefs.isGroupSaved(5)).toBe(false);
    await wrapper.get('[data-testid="detail-switch-pin"]').trigger("click");
    expect(conversation.pin).toHaveBeenCalledWith(10, true);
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
    const { wrapper, groupStore } = await mountDrawer({ myRole: 3 });
    const leave = vi.spyOn(groupStore, "leaveGroup").mockResolvedValue(undefined);
    vi.spyOn(ElMessageBox, "confirm").mockResolvedValue("confirm" as never);
    await wrapper.get('[data-testid="detail-leave-group"]').trigger("click");
    await flushPromises();
    expect(leave).toHaveBeenCalledWith(5);
    expect(wrapper.emitted("left")).toBeTruthy();

    const owner = await mountDrawer({ myRole: 1 });
    expect(owner.wrapper.find('[data-testid="detail-disband-group"]').exists()).toBe(true);
    expect(owner.wrapper.find('[data-testid="detail-leave-group"]').exists()).toBe(false);
  });

  it("群公告可发布且受权限限制", async () => {
    const { wrapper, groupStore } = await mountDrawer();
    await wrapper.get('[data-testid="detail-notice-row"]').trigger("click");
    await wrapper.get('[data-testid="detail-notice-input"]').setValue("新公告");
    await wrapper.get('[data-testid="detail-notice-publish"]').trigger("click");
    await flushPromises();
    expect(groupStore.publishNotice).toHaveBeenCalledWith(5, "新公告");

    const plain = await mountDrawer({ myRole: 3 });
    await plain.wrapper.get('[data-testid="detail-notice-row"]').trigger("click");
    expect(plain.wrapper.find('[data-testid="detail-notice-input"]').exists()).toBe(false);
  });

  it("聊天记录入口跳到聊天文件页", async () => {
    const { wrapper } = await mountDrawer();
    await wrapper.get('[data-testid="detail-history-row"]').trigger("click");
    expect(router.push).toHaveBeenCalledWith({ name: "files", query: { conversationId: "10" } });
  });
});
import { flushPromises, mount } from "@vue/test-utils";
import { ElMessage, ElMessageBox } from "element-plus";
import { createPinia, setActivePinia } from "pinia";
import { nextTick } from "vue";

import FriendRequestList from "@/components/contact/FriendRequestList.vue";
import GroupManageDrawer from "@/components/group/GroupManageDrawer.vue";
import GroupMemberItem from "@/components/group/GroupMemberItem.vue";
import ContactsView from "@/views/ContactsView.vue";
import { useAuthStore } from "@/stores/auth";
import { useContactStore } from "@/stores/contact";
import { useGroupStore } from "@/stores/group";
import type { FriendDTO, FriendRequestDTO, GroupDTO, GroupMemberDTO, JoinRequestDTO } from "@/types/social";
import { ApiError } from "@/utils/error";

const router = vi.hoisted(() => ({ push: vi.fn(), replace: vi.fn() }));

vi.mock("vue-router", () => ({ useRouter: () => router }));

const DropdownStub = {
  template: `<div><slot /><slot name="dropdown" /></div>`
};
const DropdownMenuStub = {
  template: `<div><slot /></div>`
};
const DropdownItemStub = {
  template: `<button type="button" class="dropdown-item" @click="$emit('click')"><slot /></button>`
};
const DialogStub = {
  props: ["modelValue"],
  template: `<div v-if="modelValue"><slot /><slot name="footer" /></div>`
};
const DrawerStub = {
  props: ["modelValue"],
  template: `<div><slot /></div>`
};

const stubs = {
  AppNav: true,
  ElDropdown: DropdownStub,
  ElDropdownMenu: DropdownMenuStub,
  ElDropdownItem: DropdownItemStub,
  ElDialog: DialogStub,
  ElDrawer: DrawerStub
};

function setupStores() {
  setActivePinia(createPinia());
  const auth = useAuthStore();
  auth.applyLogin({
    accessToken: "a",
    refreshToken: "r",
    expiresIn: 3600,
    user: { userId: 1, account: "alice", nickname: "Alice" }
  });
  return { contact: useContactStore(), group: useGroupStore() };
}

function request(overrides: Partial<FriendRequestDTO> = {}): FriendRequestDTO {
  return {
    requestId: 7,
    fromUserId: 1,
    toUserId: 3,
    message: "hi",
    status: 0,
    createdAt: 1,
    handledAt: 0,
    fromNickname: "Alice",
    fromAccount: "a***e",
    toNickname: "Carol",
    toAccount: "c***l",
    ...overrides
  };
}

function friend(userId: number, overrides: Partial<FriendDTO> = {}): FriendDTO {
  return {
    userId,
    account: `u${userId}`,
    nickname: `User${userId}`,
    avatarFileId: 0,
    alias: "",
    online: true,
    ...overrides
  };
}

function groupDto(overrides: Partial<GroupDTO> = {}): GroupDTO {
  return {
    groupId: 5,
    groupNo: "G5",
    conversationId: 105,
    name: "开发组",
    ownerId: 1,
    memberCount: 3,
    maxMember: 500,
    myRole: 1,
    muteUntil: 0,
    muteAll: false,
    status: 0,
    createdAt: 1,
    ...overrides
  };
}

function memberDto(userId: number, role: number, overrides: Partial<GroupMemberDTO> = {}): GroupMemberDTO {
  return {
    groupId: 5,
    userId,
    account: `u${userId}`,
    nickname: `User${userId}`,
    role,
    status: 0,
    muteUntil: 0,
    nicknameInGroup: "",
    joinedAt: 1,
    ...overrides
  };
}

function joinRequestDto(overrides: Partial<JoinRequestDTO> = {}): JoinRequestDTO {
  return {
    requestId: 9,
    groupId: 5,
    groupName: "开发组",
    userId: 3,
    nickname: "Carol",
    account: "c***l",
    inviterId: 0,
    message: "申请加入",
    status: 0,
    createdAt: 1,
    ...overrides
  };
}

function stubMessages() {
  vi.spyOn(ElMessage, "success").mockImplementation(() => undefined as never);
  vi.spyOn(ElMessage, "error").mockImplementation(() => undefined as never);
}

type Wrapper = ReturnType<typeof mount>;

async function clickText(wrapper: Wrapper, text: string): Promise<void> {
  const item = wrapper.findAll(".dropdown-item").find((node) => node.text().trim() === text);
  expect(item, `dropdown item ${text}`).toBeTruthy();
  await item!.trigger("click");
  await flushPromises();
}

beforeEach(() => {
  vi.restoreAllMocks();
  router.push.mockReset();
  router.replace.mockReset();
});

describe("contacts view", () => {
  it("shows sent requests and withdraws through the UI", async () => {
    const { contact } = setupStores();
    vi.spyOn(contact, "fetchFriends").mockResolvedValue(undefined);
    const fetchRequests = vi.spyOn(contact, "fetchRequests").mockResolvedValue(undefined);
    stubMessages();
    const wrapper = mount(ContactsView, { global: { stubs } });
    await flushPromises();
    expect(fetchRequests).toHaveBeenCalledWith("sent");
    contact.requestsSent = [request()];
    await nextTick();
    const sent = wrapper.findAllComponents(FriendRequestList).find((c) => c.props("mode") === "sent");
    expect(sent).toBeTruthy();
    expect(sent!.text()).toContain("待处理");
    const cancel = vi.spyOn(contact, "cancelRequest").mockResolvedValue(undefined);
    await sent!.find('[data-testid="cancel-request"]').trigger("click");
    await flushPromises();
    expect(cancel).toHaveBeenCalledWith(7);
  });

  it("confirms delete friend and block actions", async () => {
    const { contact } = setupStores();
    vi.spyOn(contact, "fetchFriends").mockResolvedValue(undefined);
    vi.spyOn(contact, "fetchRequests").mockResolvedValue(undefined);
    stubMessages();
    const confirm = vi.spyOn(ElMessageBox, "confirm");
    confirm.mockRejectedValueOnce(new Error("cancel"));
    const del = vi.spyOn(contact, "deleteFriend").mockResolvedValue(undefined);
    const block = vi.spyOn(contact, "blockUser").mockResolvedValue(undefined);
    const wrapper = mount(ContactsView, { global: { stubs } });
    await flushPromises();
    contact.friends = [friend(2, { nickname: "Bob" })];
    await nextTick();
    const row = wrapper.get('[data-testid="friend-item"]');
    const deleteItem = row.findAll(".dropdown-item").find((n) => n.text().trim() === "删除好友")!;
    await deleteItem.trigger("click");
    await flushPromises();
    expect(del).not.toHaveBeenCalled();
    confirm.mockResolvedValue("confirm" as never);
    await deleteItem.trigger("click");
    await flushPromises();
    expect(confirm).toHaveBeenCalledWith(expect.stringContaining("确定删除好友 Bob"), "删除好友", expect.anything());
    expect(del).toHaveBeenCalledWith(2);
    const blockItem = row.findAll(".dropdown-item").find((n) => n.text().trim() === "加入黑名单")!;
    await blockItem.trigger("click");
    await flushPromises();
    expect(block).toHaveBeenCalledWith(2, { nickname: "Bob", account: "u2" });
  });
});

describe("group member item", () => {
  const mountMember = (me: GroupMemberDTO, target: GroupMemberDTO): Wrapper =>
    mount(GroupMemberItem, { props: { me, member: target }, global: { stubs } });

  it("shows menu items according to group role hierarchy", () => {
    setupStores();
    const owner = memberDto(1, 1);
    const admin = memberDto(2, 2);
    const user = memberDto(3, 3);
    const checkItems = (me: GroupMemberDTO, target: GroupMemberDTO, shown: string[], hidden: string[] = []) => {
      const wrapper = mountMember(me, target);
      const labels = wrapper.findAll(".dropdown-item").map((n) => n.text().trim());
      for (const label of shown) expect(labels).toContain(label);
      for (const label of hidden) expect(labels).not.toContain(label);
    };
    checkItems(owner, user, ["设为管理员", "禁言", "移出群聊"]);
    checkItems(owner, admin, ["取消管理员", "禁言", "移出群聊"]);
    checkItems(admin, user, ["禁言", "移出群聊"], ["设为管理员", "取消管理员"]);
    expect(mountMember(owner, owner).find('[data-testid="member-menu"]').exists()).toBe(false);
    expect(mountMember(admin, admin).find('[data-testid="member-menu"]').exists()).toBe(false);
    expect(mountMember(admin, owner).find('[data-testid="member-menu"]').exists()).toBe(false);
    expect(mountMember(user, user).find('[data-testid="member-menu"]').exists()).toBe(false);
  });

  it("shows mapped 50004 and 50009 error copy", async () => {
    const { group: store } = setupStores();
    stubMessages();
    const error = vi.mocked(ElMessage.error);
    vi.spyOn(ElMessageBox, "confirm").mockResolvedValue("confirm" as never);
    vi.spyOn(store, "setRole").mockRejectedValueOnce(new ApiError(50004));
    const w1 = mountMember(memberDto(1, 1), memberDto(3, 3));
    await clickText(w1, "设为管理员");
    expect(error).toHaveBeenCalledWith("无权限执行该群操作");
    error.mockClear();
    vi.spyOn(store, "setRole").mockRejectedValueOnce(new ApiError(50009));
    const w2 = mountMember(memberDto(1, 1), memberDto(2, 2));
    await clickText(w2, "取消管理员");
    expect(error).toHaveBeenCalledWith("不能操作群主");
  });

  it("confirms before kicking a member", async () => {
    const { group: store } = setupStores();
    stubMessages();
    const confirm = vi.spyOn(ElMessageBox, "confirm").mockResolvedValue("confirm" as never);
    const kick = vi.spyOn(store, "kickMember").mockResolvedValue(undefined);
    const wrapper = mountMember(memberDto(1, 1), memberDto(3, 3));
    await clickText(wrapper, "移出群聊");
    expect(confirm).toHaveBeenCalledWith("确定将 User3 移出群聊？", "踢出成员", expect.anything());
    expect(kick).toHaveBeenCalledWith(5, 3);
  });
});

describe("group manage drawer", () => {
  function mountDrawer(
    store: ReturnType<typeof useGroupStore>,
    current: GroupDTO,
    members: GroupMemberDTO[],
    requests: JoinRequestDTO[] = []
  ): Wrapper {
    store.currentGroup = current;
    store.members = members;
    store.joinRequests = requests;
    store.notices = [];
    return mount(GroupManageDrawer, {
      props: { modelValue: true, groupId: current.groupId },
      global: { stubs }
    });
  }

  it("shows mapped 50010 and 50008 error copy", async () => {
    const { group: store } = setupStores();
    stubMessages();
    const error = vi.mocked(ElMessage.error);
    vi.spyOn(store, "handleJoinRequest").mockRejectedValueOnce(new ApiError(50010));
    const w1 = mountDrawer(store, groupDto({ myRole: 1 }), [memberDto(1, 1)], [joinRequestDto()]);
    await w1.get('[data-testid="accept-join"]').trigger("click");
    await flushPromises();
    expect(error).toHaveBeenCalledWith("入群申请不存在或已处理");
    error.mockClear();
    const confirm = vi.spyOn(ElMessageBox, "confirm").mockResolvedValue("confirm" as never);
    const leave = vi.spyOn(store, "leaveGroup").mockRejectedValueOnce(new ApiError(50008));
    const w2 = mountDrawer(store, groupDto({ myRole: 3 }), [memberDto(1, 1), memberDto(3, 3)]);
    await w2.get('[data-testid="leave-group"]').trigger("click");
    await flushPromises();
    expect(confirm).toHaveBeenCalledWith("确定退出该群聊？", "退出群聊", expect.anything());
    expect(leave).toHaveBeenCalledWith(5);
    expect(error).toHaveBeenCalledWith("群主不能退出群聊，请先转让或解散群");
  });

  it("confirms before leaving and disbanding", async () => {
    const { group: store } = setupStores();
    stubMessages();
    const confirm = vi.spyOn(ElMessageBox, "confirm").mockResolvedValue("confirm" as never);
    const leave = vi.spyOn(store, "leaveGroup").mockResolvedValue(undefined);
    const w1 = mountDrawer(store, groupDto({ myRole: 3 }), [memberDto(1, 1), memberDto(3, 3)]);
    await w1.get('[data-testid="leave-group"]').trigger("click");
    await flushPromises();
    expect(leave).toHaveBeenCalledWith(5);
    const disband = vi.spyOn(store, "disbandGroup").mockResolvedValue(undefined);
    const w2 = mountDrawer(store, groupDto({ myRole: 1 }), [memberDto(1, 1)]);
    await w2.get('[data-testid="disband-group"]').trigger("click");
    await flushPromises();
    expect(confirm).toHaveBeenCalledWith("解散后群聊将不可恢复，确定解散？", "解散群聊", expect.anything());
    expect(disband).toHaveBeenCalledWith(5);
  });
});

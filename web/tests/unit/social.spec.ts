import { createPinia, setActivePinia } from "pinia";

import { friendApi } from "@/api/friend";
import { groupApi } from "@/api/group";
import { userApi } from "@/api/user";
import { runtime } from "@/config/runtime";
import { Cmd } from "@/realtime/frames";
import type { RealtimeClient } from "@/realtime/RealtimeClient";
import { useAuthStore } from "@/stores/auth";
import { useContactStore } from "@/stores/contact";
import { useGroupStore } from "@/stores/group";
import type { FriendDTO, FriendRequestDTO, GroupDTO, GroupMemberDTO, PublicUserDTO } from "@/types/social";

type Listener = (payload: unknown) => void;

function fakeRealtime() {
  const handlers = new Map<string, Listener>();
  const client = {
    on: vi.fn((cmd: string, fn: Listener) => {
      handlers.set(cmd, fn);
    })
  };
  return {
    client: client as unknown as RealtimeClient,
    on: client.on,
    emit: (cmd: string, payload: unknown) => handlers.get(cmd)?.(payload)
  };
}

function friend(userId: number, overrides: Partial<FriendDTO> = {}): FriendDTO {
  return {
    userId,
    account: "a***e",
    nickname: `F${userId}`,
    avatarFileId: 0,
    alias: "",
    online: false,
    ...overrides
  };
}

function request(id: number, overrides: Partial<FriendRequestDTO> = {}): FriendRequestDTO {
  return {
    requestId: id,
    fromUserId: 2,
    toUserId: 1,
    message: "hi",
    status: 0,
    createdAt: 1,
    handledAt: 0,
    fromNickname: "B",
    fromAccount: "b***b",
    toNickname: "A",
    toAccount: "a***e",
    ...overrides
  };
}

function group(groupId: number, overrides: Partial<GroupDTO> = {}): GroupDTO {
  return {
    groupId,
    groupNo: `G${groupId}`,
    conversationId: 100 + groupId,
    name: `Group${groupId}`,
    avatarFileId: 0,
    ownerId: 1,
    memberCount: 3,
    maxMember: 500,
    myRole: 1,
    muteUntil: 0,
    muteAll: false,
    status: 0,
    banReason: "",
    createdAt: 1,
    ...overrides
  };
}

function member(userId: number, overrides: Partial<GroupMemberDTO> = {}): GroupMemberDTO {
  return {
    groupId: 5,
    userId,
    account: `u${userId}`,
    nickname: `U${userId}`,
    avatarFileId: 0,
    role: 3,
    status: 0,
    muteUntil: 0,
    nicknameInGroup: "",
    joinedAt: 1,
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
  return { contact: useContactStore(), group: useGroupStore() };
}

describe("contact store", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it("loads friends, requests and computes badge", async () => {
    const { contact } = setup();
    vi.spyOn(friendApi, "list").mockResolvedValue({ items: [friend(2, { online: true }), friend(3)], hasMore: false });
    vi.spyOn(friendApi, "requests").mockResolvedValue({
      items: [request(1), request(2, { status: 1 })],
      hasMore: false
    });
    await contact.fetchFriends();
    expect(contact.friends).toHaveLength(2);
    expect(contact.onlineMap[2]).toBe(true);
    expect(contact.friendIds).toEqual([2, 3]);
    await contact.fetchRequests("received");
    expect(contact.requestBadge).toBe(1);
    expect(contact.pendingReceived).toHaveLength(1);
    await contact.fetchRequests("sent");
    expect(contact.requestsSent).toHaveLength(2);
  });

  it("searches users and ignores blank keywords", async () => {
    const { contact } = setup();
    const spy = vi.spyOn(userApi, "search").mockResolvedValue({
      items: [{ userId: 2, account: "b***b", nickname: "B", avatarFileId: 0, signature: "" } as PublicUserDTO]
    });
    await contact.searchUsers("  ");
    expect(spy).not.toHaveBeenCalled();
    expect(contact.searchResults).toEqual([]);
    await contact.searchUsers(" bob ");
    expect(spy).toHaveBeenCalledWith("bob", runtime.search.maxResults);
    expect(contact.searchResults[0]!.userId).toBe(2);
    expect(contact.searchLoading).toBe(false);
  });

  it("applies, handles, cancels and deletes friend lifecycle", async () => {
    const { contact } = setup();
    const apply = vi.spyOn(friendApi, "apply").mockResolvedValue({ requestId: 9 });
    const requests = vi.spyOn(friendApi, "requests").mockResolvedValue({ items: [request(9)], hasMore: false });
    expect(await contact.applyFriend(2, "hi")).toBe(9);
    expect(apply).toHaveBeenCalledWith(2, "hi");
    expect(requests).toHaveBeenCalledWith("sent", 1, runtime.page.maxSize);

    const handle = vi.spyOn(friendApi, "handle").mockResolvedValue({ requestId: 9, status: 1 });
    vi.spyOn(friendApi, "list").mockResolvedValue({ items: [friend(2), friend(3)], hasMore: false });
    await contact.handleRequest(9, "accept");
    expect(handle).toHaveBeenCalledWith(9, "accept");
    expect(contact.friends).toHaveLength(2);

    const cancel = vi.spyOn(friendApi, "cancel").mockResolvedValue({});
    await contact.cancelRequest(9);
    expect(cancel).toHaveBeenCalledWith(9);

    const remove = vi.spyOn(friendApi, "remove").mockResolvedValue({});
    await contact.deleteFriend(2);
    expect(remove).toHaveBeenCalledWith(2);
    expect(contact.friends.map((f) => f.userId)).toEqual([3]);
    expect(contact.onlineMap[2]).toBeUndefined();
  });

  it("separates blocked friends from API flags and restores them after refresh", async () => {
    const { contact } = setup();
    vi.spyOn(friendApi, "list").mockResolvedValue({
      items: [friend(2, { nickname: "Bob", online: true, blockedByMe: true }), friend(3)],
      hasMore: false
    });
    await contact.fetchFriends();
    expect(contact.friends.map((f) => f.userId)).toEqual([3]);
    expect(contact.blockedUsers).toEqual([{ userId: 2, nickname: "Bob", account: "a***e" }]);
    expect(contact.onlineMap[2]).toBe(true);
    const unblock = vi.spyOn(friendApi, "unblock").mockResolvedValue({});
    vi.spyOn(friendApi, "list").mockResolvedValue({
      items: [friend(2, { nickname: "Bob", online: true }), friend(3)],
      hasMore: false
    });
    await contact.unblockUser(2);
    expect(unblock).toHaveBeenCalledWith(2);
    expect(contact.blockedUsers).toEqual([]);
    expect(contact.friendIds).toEqual([2, 3]);
  });

  it("blocks and unblocks users and keeps local block list", async () => {
    const { contact } = setup();
    const list = vi.spyOn(friendApi, "list").mockResolvedValue({ items: [friend(2, { nickname: "Bob", online: true })], hasMore: false });
    await contact.fetchFriends();
    const block = vi.spyOn(friendApi, "block").mockResolvedValue({});
    const unblock = vi.spyOn(friendApi, "unblock").mockResolvedValue({});
    await contact.blockUser(2);
    expect(block).toHaveBeenCalledWith(2);
    expect(contact.friends).toEqual([]);
    expect(contact.blockedUsers).toEqual([{ userId: 2, nickname: "Bob", account: "a***e" }]);
    await contact.blockUser(4, { nickname: "D", account: "d***d" });
    expect(contact.blockedUsers).toHaveLength(2);
    await contact.blockUser(2, { nickname: "Bob2" });
    expect(contact.blockedUsers.find((u) => u.userId === 2)?.nickname).toBe("Bob2");
    list.mockResolvedValue({
      items: [friend(2, { nickname: "Bob", online: true }), friend(4, { nickname: "D", account: "d***d", blockedByMe: true })],
      hasMore: false
    });
    await contact.unblockUser(2);
    expect(unblock).toHaveBeenCalledWith(2);
    expect(contact.blockedUsers.map((u) => u.userId)).toEqual([4]);
    expect(contact.friendIds).toEqual([2]);
  });

  it("binds realtime once and reacts to frames", async () => {
    const { contact } = setup();
    const rt = fakeRealtime();
    vi.spyOn(friendApi, "requests").mockResolvedValue({ items: [request(1)], hasMore: false });
    vi.spyOn(friendApi, "list").mockResolvedValue({ items: [friend(2), friend(3)], hasMore: false });
    await contact.fetchFriends();
    contact.bindRealtime(rt.client);
    contact.bindRealtime(rt.client);
    expect(rt.on).toHaveBeenCalledTimes(4);

    // Friends are in onlineMap, so presence updates apply; unknown users are ignored.
    rt.emit(Cmd.presenceUpdate, { userId: 2, online: true });
    rt.emit(Cmd.presenceUpdate, { userId: 99, online: true });
    expect(contact.onlineMap[2]).toBe(true);
    expect(contact.onlineMap[99]).toBeUndefined();

    // friend.apply increments badge and refreshes received requests.
    rt.emit(Cmd.friendApply, { toUserId: 1 });
    rt.emit(Cmd.friendApply, { toUserId: 0 });
    await Promise.resolve();
    expect(contact.requestBadge).toBe(1);

    // friend.delete computes the peer from operatorId.
    rt.emit(Cmd.friendDelete, { operatorId: 1, friendId: 3 });
    expect(contact.friends.map((f) => f.userId)).toEqual([2]);

    // Reset clears all state.
    contact.resetData();
    expect(contact.friends).toEqual([]);
    expect(contact.requestBadge).toBe(0);
    expect(contact.blockedUsers).toEqual([]);
  });
});

describe("group store", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it("lists, searches and creates groups", async () => {
    const { group: store } = setup();
    const mine = vi.spyOn(groupApi, "mine").mockResolvedValue({ items: [group(5)], hasMore: false });
    const search = vi.spyOn(groupApi, "search").mockResolvedValue({ items: [group(6)] });
    vi.spyOn(groupApi, "create").mockResolvedValue({ group: group(7) });
    await store.fetchMine("created");
    expect(mine).toHaveBeenCalledWith("created", 1, runtime.page.maxSize);
    expect(store.createdLoaded).toBe(true);
    expect(store.mineCreated).toHaveLength(1);
    await store.searchGroups("   ");
    expect(search).not.toHaveBeenCalled();
    expect(store.searchResults).toEqual([]);
    await store.searchGroups(" dev ");
    expect(search).toHaveBeenCalledWith("dev", runtime.search.maxResults);
    expect(store.searchResults).toHaveLength(1);
    const created = await store.createGroup("new", [2, 3]);
    expect(created?.groupId).toBe(7);
    expect(store.mineCreated).toHaveLength(1);
  });

  it("manages current group, members, notices and join requests", async () => {
    const { group: store } = setup();
    vi.spyOn(groupApi, "get").mockResolvedValue({ group: group(5, { myRole: 1 }) });
    vi.spyOn(groupApi, "members").mockResolvedValue({ items: [member(1, { role: 1 }), member(2)], hasMore: false });
    vi.spyOn(groupApi, "notices").mockResolvedValue({ items: [], hasMore: false });
    vi.spyOn(groupApi, "joinRequests").mockResolvedValue({ items: [], hasMore: false });
    await store.fetchGroup(5);
    expect(store.currentGroup?.groupId).toBe(5);
    expect(store.myRoleInCurrent).toBe(1);
    expect(store.canManageCurrent).toBe(true);
    expect(store.canSetRoleCurrent).toBe(true);

    await store.refreshCurrentGroup();
    expect(store.members).toHaveLength(2);
    // Normal member cannot manage.
    vi.spyOn(groupApi, "get").mockResolvedValue({ group: group(5, { myRole: 3 }) });
    await store.fetchGroup(5);
    expect(store.canManageCurrent).toBe(false);
    expect(store.canSetRoleCurrent).toBe(false);
    await store.refreshCurrentGroup();

    vi.spyOn(groupApi, "update").mockResolvedValue({ group: group(5, { name: "renamed" }) });
    await store.updateGroup(5, { name: "renamed" });
    expect(store.currentGroup?.name).toBe("renamed");

    const invite = vi.spyOn(groupApi, "invite").mockResolvedValue({ added: 2 });
    expect(await store.inviteMembers(5, [3, 4])).toBe(2);
    expect(invite).toHaveBeenCalledWith(5, [3, 4]);

    vi.spyOn(groupApi, "publishNotice").mockResolvedValue({
      notice: { noticeId: 1, groupId: 5, publisherId: 1, content: "hi", createdAt: 1 }
    });
    await store.publishNotice(5, "hi");
    vi.spyOn(groupApi, "applyJoin").mockResolvedValue({ requestId: 11 });
    expect(await store.applyJoin(5, "please")).toBe(11);
    vi.spyOn(groupApi, "handleJoinRequest").mockResolvedValue({ requestId: 11, status: 1 });
    await store.handleJoinRequest(11, "accept");
    vi.spyOn(groupApi, "kick").mockResolvedValue({});
    await store.kickMember(5, 2);
    vi.spyOn(groupApi, "setRole").mockResolvedValue({});
    await store.setRole(5, 2, 2);
    vi.spyOn(groupApi, "muteMember").mockResolvedValue({});
    await store.muteMember(5, 2, true, 10);
    vi.spyOn(groupApi, "muteAll").mockResolvedValue({});
    await store.setMuteAll(5, true);
  });

  it("leaves and disbands the current group", async () => {
    const { group: store } = setup();
    vi.spyOn(groupApi, "get").mockResolvedValue({ group: group(5) });
    await store.fetchGroup(5);
    vi.spyOn(groupApi, "leave").mockResolvedValue({});
    await store.leaveGroup(5);
    expect(store.currentGroup).toBeNull();
    expect(store.members).toEqual([]);

    await store.fetchGroup(5);
    vi.spyOn(groupApi, "disband").mockResolvedValue({});
    await store.disbandGroup(5);
    expect(store.currentGroup).toBeNull();
  });

  it("handles group.notify realtime frames including disband", async () => {
    const { group: store } = setup();
    const rt = fakeRealtime();
    vi.spyOn(groupApi, "get").mockResolvedValue({ group: group(5) });
    vi.spyOn(groupApi, "members").mockResolvedValue({ items: [member(1)], hasMore: false });
    vi.spyOn(groupApi, "notices").mockResolvedValue({ items: [], hasMore: false });
    vi.spyOn(groupApi, "joinRequests").mockResolvedValue({ items: [], hasMore: false });
    await store.fetchGroup(5);
    store.mineCreated = [group(5), group(6)];
    store.bindRealtime(rt.client);
    store.bindRealtime(rt.client);
    expect(rt.on).toHaveBeenCalledTimes(1);

    // Non-disband notify on current group triggers refresh.
    rt.emit(Cmd.groupNotify, { groupId: 5, eventType: "group.member.joined" });
    expect(store.currentGroup?.groupId).toBe(5);
    // Notify for another group does not clear current.
    rt.emit(Cmd.groupNotify, { groupId: 6, eventType: "group.member.left" });
    expect(store.currentGroup?.groupId).toBe(5);
    // Disband clears state and removes from cached lists.
    rt.emit(Cmd.groupNotify, { groupId: 5, eventType: "group.disbanded" });
    expect(store.lastDisbandedGroupId).toBe(5);
    expect(store.currentGroup).toBeNull();
    expect(store.mineCreated.map((g) => g.groupId)).toEqual([6]);
    // Invalid payload is ignored.
    rt.emit(Cmd.groupNotify, { groupId: 0, eventType: "group.disbanded" });
    expect(store.lastDisbandedGroupId).toBe(5);
    store.resetData();
    expect(store.lastDisbandedGroupId).toBeNull();
  });
});
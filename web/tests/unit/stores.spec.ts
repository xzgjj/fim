import { createPinia, setActivePinia } from "pinia";

import { authApi } from "@/api/auth";
import { conversationApi } from "@/api/conversation";
import { fileApi } from "@/api/file";
import { runtime } from "@/config/runtime";
import { RealtimeRequestError, type RealtimeClient } from "@/realtime/RealtimeClient";
import { Cmd } from "@/realtime/frames";
import { setRealtimeClient } from "@/realtime/instance";
import { useAuthStore } from "@/stores/auth";
import { useConversationStore } from "@/stores/conversation";
import { useMessageStore } from "@/stores/message";
import { usePreferencesStore } from "@/stores/preferences";
import type { ConversationDTO, Frame, MessageDTO, UploadResult } from "@/types";
import { ApiError, ErrorCode } from "@/utils/error";

function setup() {
  const pinia = createPinia();
  setActivePinia(pinia);
  const auth = useAuthStore();
  auth.applyLogin({
    accessToken: "access",
    refreshToken: "refresh",
    expiresIn: 3600,
    user: { userId: 1, account: "alice", nickname: "Alice" }
  });
  const conv = useConversationStore();
  const messages = useMessageStore();
  const prefs = usePreferencesStore();
  return { auth, conv, messages, prefs };
}

function stubRealtime() {
  const request = vi.fn();
  const send = vi.fn();
  setRealtimeClient({ request, send } as unknown as RealtimeClient);
  return { request, send };
}

function msg(id: number, seq: number, overrides: Partial<MessageDTO> = {}): MessageDTO {
  return {
    id,
    conversationId: 10,
    seq,
    senderId: 2,
    msgType: 1,
    content: { text: `m${seq}` },
    clientMsgId: `c${id}`,
    replyToId: 0,
    status: 0,
    createdAt: 1000 + seq,
    ...overrides
  };
}

function convDto(id: number, overrides: Partial<ConversationDTO> = {}): ConversationDTO {
  return { id, type: 1, lastSeq: 0, ...overrides };
}

describe("auth store", () => {
  beforeEach(() => {
    localStorage.clear();
    setActivePinia(createPinia());
  });

  it("logs in, persists session and keeps device id", async () => {
    const store = useAuthStore();
    const spy = vi.spyOn(authApi, "login").mockResolvedValue({
      accessToken: "a1",
      refreshToken: "r1",
      expiresIn: 3600,
      user: { userId: 7, account: "u", nickname: "U" }
    });
    await store.login("u", "pw");
    expect(spy).toHaveBeenCalledWith("u", "pw", store.deviceId, expect.any(String));
    expect(store.isAuthenticated).toBe(true);
    expect(store.userId).toBe(7);
    expect(localStorage.getItem("fim.session")).toContain("a1");
    expect(localStorage.getItem("fim.deviceId")).toBe(store.deviceId);
  });

  it("single-flights refresh (single-flight) and updates tokens", async () => {
    const store = useAuthStore();
    store.applyLogin({ accessToken: "a1", refreshToken: "r1", expiresIn: 1, user: undefined });
    let resolve!: (v: { accessToken: string; refreshToken: string; expiresIn: number }) => void;
    const spy = vi.spyOn(authApi, "refresh").mockImplementation(
      () => new Promise((r) => (resolve = r))
    );
    const first = store.refreshSession();
    const second = store.refreshSession();
    expect(spy).toHaveBeenCalledTimes(1);
    resolve({ accessToken: "a2", refreshToken: "r2", expiresIn: 1 });
    await expect(Promise.all([first, second])).resolves.toEqual([true, true]);
    expect(store.accessToken).toBe("a2");
    expect(store.refreshToken).toBe("r2");
    expect(localStorage.getItem("fim.session")).toContain("a2");
  });

  it("does not poison the refresh lock when called without a refresh token", async () => {
    const store = useAuthStore();
    const spy = vi.spyOn(authApi, "refresh").mockResolvedValue({
      accessToken: "a-new",
      refreshToken: "r-new",
      expiresIn: 1
    });
    await expect(store.refreshSession()).resolves.toBe(false);
    expect(spy).not.toHaveBeenCalled();
    store.applyLogin({ accessToken: "a1", refreshToken: "r1", expiresIn: 1, user: undefined });
    await expect(store.refreshSession()).resolves.toBe(true);
    expect(spy).toHaveBeenCalledTimes(1);
    expect(store.accessToken).toBe("a-new");
  });

  it("ignores a stale refresh result after a newer login replaced the session", async () => {
    const store = useAuthStore();
    store.applyLogin({ accessToken: "a1", refreshToken: "r1", expiresIn: 1, user: undefined });
    let resolve!: (v: { accessToken: string; refreshToken: string; expiresIn: number }) => void;
    vi.spyOn(authApi, "refresh").mockImplementation(() => new Promise((r) => (resolve = r)));
    const pending = store.refreshSession();
    store.applyLogin({ accessToken: "a2", refreshToken: "r2", expiresIn: 1, user: undefined });
    resolve({ accessToken: "stale", refreshToken: "stale-r", expiresIn: 1 });
    await expect(pending).resolves.toBe(false);
    expect(store.accessToken).toBe("a2");
    expect(store.refreshToken).toBe("r2");
  });

  it("clears session when refresh returns 20002", async () => {
    const store = useAuthStore();
    store.applyLogin({ accessToken: "a1", refreshToken: "r1", expiresIn: 1, user: undefined });
    vi.spyOn(authApi, "refresh").mockRejectedValue(new ApiError(ErrorCode.SESSION_REVOKED));
    await expect(store.refreshSession()).resolves.toBe(false);
    expect(store.isAuthenticated).toBe(false);
    expect(localStorage.getItem("fim.session")).toBeNull();
  });

  it("clears local session on logout even when API fails", async () => {
    const store = useAuthStore();
    store.applyLogin({ accessToken: "a1", refreshToken: "r1", expiresIn: 1, user: undefined });
    vi.spyOn(authApi, "logout").mockRejectedValue(new Error("offline"));
    await store.logout();
    expect(store.isAuthenticated).toBe(false);
  });

  it("requests a ws ticket through auth api", async () => {
    const store = useAuthStore();
    const spy = vi.spyOn(authApi, "wsTicket").mockResolvedValue({ ticket: "tk", expiresIn: 5 });
    await expect(store.wsTicket()).resolves.toEqual({ ticket: "tk", expiresIn: 5 });
    expect(spy).toHaveBeenCalledTimes(1);
  });
});

describe("conversation store", () => {
  beforeEach(() => {
    localStorage.clear();
    setActivePinia(createPinia());
  });

  it("loads conversations sorted by pinned then lastMessageAt", async () => {
    const { conv } = setup();
    vi.spyOn(conversationApi, "listConversations").mockResolvedValue({
      items: [
        convDto(1, { lastMessageAt: 100 }),
        convDto(2, { lastMessageAt: 50, pinned: true, pinnedAt: 10 }),
        convDto(3, { lastMessageAt: 200, pinned: true, pinnedAt: 20 })
      ],
      hasMore: true,
      nextCursor: "next"
    });
    await conv.fetchList(true);
    expect(conv.list.map((c) => c.id)).toEqual([3, 2, 1]);
    expect(conv.hasMore).toBe(true);
    expect(conv.nextCursor).toBe("next");
  });

  it("pins a conversation through REST and merges the response", async () => {
    const { conv } = setup();
    conv.upsertConversation({ id: 5, type: 1, lastSeq: 1, peer: { userId: 2, account: "b", nickname: "Bob" } });
    vi.spyOn(conversationApi, "pin").mockResolvedValue({ conversationId: 5, pinned: true, pinnedAt: 999 });
    await conv.pin(5, true);
    expect(conv.list[0]).toMatchObject({ id: 5, pinned: true, pinnedAt: 999 });
    expect(conv.list[0]?.peer?.nickname).toBe("Bob");
  });

  it("tracks unread counts only for non-active conversations and other senders", () => {
    const { conv } = setup();
    conv.upsertConversation({ id: 10, type: 1, lastSeq: 0, unreadCount: 0 });
    conv.upsertConversation({ id: 11, type: 1, lastSeq: 0, unreadCount: 0 });
    conv.select(10);
    conv.applyMessage(10, msg(1, 1), true, 1);
    expect(conv.list.find((c) => c.id === 10)?.unreadCount).toBe(0);
    conv.applyMessage(11, msg(2, 1), false, 1);
    expect(conv.list.find((c) => c.id === 11)?.unreadCount).toBe(1);
    conv.applyMessage(11, msg(3, 2, { senderId: 1, clientMsgId: "own" }), false, 1);
    expect(conv.list.find((c) => c.id === 11)?.unreadCount).toBe(1);
    expect(conv.list.find((c) => c.id === 11)?.lastSeq).toBe(2);
  });

  it("merges partial conv.update and presence.update payloads", () => {
    const { conv } = setup();
    conv.upsertConversation({ id: 10, type: 1, peer: { userId: 2, account: "b", nickname: "Bob" }, lastSeq: 4 });
    conv.applyConversationUpdate({ id: 10, pinned: true, pinnedAt: 77 });
    const item = conv.list.find((c) => c.id === 10);
    expect(item?.pinned).toBe(true);
    expect(item?.peer?.nickname).toBe("Bob");
    expect(item?.lastSeq).toBe(4);
    conv.applyConversationUpdate({ pinned: true } as never);
    conv.applyPresence({ userId: 2, online: true, lastActiveAt: 123 });
    expect(conv.presenceByUser[2]).toEqual({ userId: 2, online: true, lastActiveAt: 123 });
  });

  it("keeps groupId and group projection when a conv.update patch omits or zeroes them", () => {
    const { conv } = setup();
    conv.upsertConversation({
      id: 20,
      type: 2,
      groupId: 88,
      group: { id: 88, name: "测试群", avatarFileId: 0, memberCount: 2 },
      lastSeq: 1
    });
    conv.applyConversationUpdate({ id: 20, type: 2, groupId: 0, lastSeq: 2, lastMessageId: 99 });
    const item = conv.list.find((c) => c.id === 20);
    expect(item?.groupId).toBe(88);
    expect(item?.group?.name).toBe("测试群");
    expect(item?.type).toBe(2);
    expect(item?.lastSeq).toBe(2);
    conv.applyConversationUpdate({ id: 20, lastSeq: 3 });
    expect(conv.list.find((c) => c.id === 20)?.groupId).toBe(88);
  });

  it("conversation.titleOf 实时反映备注，清除备注后恢复原名", () => {
    const { conv, prefs } = setup();
    prefs.bindAccount(1);
    conv.upsertConversation({
      id: 10,
      type: 1,
      peer: { userId: 2, account: "bob", nickname: "Bob", avatarFileId: 0 }
    });
    const item = conv.list[0]!;
    expect(conv.titleOf(item)).toBe("Bob");
    prefs.setRemarkForConversation(10, item, "老同学");
    expect(conv.titleOf(item)).toBe("老同学");
    prefs.setRemarkForConversation(10, item, "");
    expect(conv.titleOf(item)).toBe("Bob");
  });
});

describe("message store reliability", () => {
  beforeEach(() => {
    localStorage.clear();
    setActivePinia(createPinia());
  });

  it("dedupes by messageId and keeps seq ascending regardless of arrival order", () => {
    const { conv, messages } = setup();
    conv.upsertConversation({ id: 10, type: 1, lastSeq: 0 });
    messages.receiveMessage(10, msg(2, 2));
    messages.receiveMessage(10, msg(1, 1));
    messages.handleFrame({ cmd: Cmd.msgPush, ts: 1, data: { message: msg(2, 2) } } as Frame);
    expect(messages.sortedMessages(10).map((m) => m.seq)).toEqual([1, 2]);
  });

  it("shows optimistic bubble then reconciles ack and dedupes own echo by senderId+clientMsgId", async () => {
    const { conv, messages } = setup();
    conv.upsertConversation({ id: 10, type: 1, lastSeq: 0 });
    const rt = stubRealtime();
    let resolveAck!: (f: Frame) => void;
    rt.request.mockImplementation(() => new Promise<Frame>((resolve) => (resolveAck = resolve)));
    const sending = messages.sendText(10, "hello");
    const payload = rt.request.mock.calls[0]![1] as { clientMsgId: string };
    expect(payload.clientMsgId).toBeTruthy();
    expect(messages.sortedMessages(10)).toHaveLength(1);
    expect(messages.sortedMessages(10)[0]?.sending).toBe(true);
    // Own echo arrives before ACK: must reconcile, not duplicate.
    messages.receiveMessage(10, msg(50, 1, { senderId: 1, clientMsgId: payload.clientMsgId, content: { text: "hello" } }));
    expect(messages.sortedMessages(10)).toHaveLength(1);
    resolveAck({
      cmd: Cmd.msgAck,
      ts: 1,
      data: { messageId: 50, seq: 1, createdAt: 2000, clientMsgId: payload.clientMsgId }
    });
    await sending;
    const list = messages.sortedMessages(10);
    expect(list).toHaveLength(1);
    expect(list[0]).toMatchObject({ id: 50, seq: 1, sending: false, failed: false });
    expect(conv.list.find((c) => c.id === 10)?.lastSeq).toBe(1);
  });

  it("falls back to REST with the same clientMsgId when WS send fails", async () => {
    const { conv, messages } = setup();
    conv.upsertConversation({ id: 10, type: 1, lastSeq: 0 });
    const rt = stubRealtime();
    rt.request.mockRejectedValue(new Error("WS_TIMEOUT"));
    let restPayload: { clientMsgId: string } | undefined;
    vi.spyOn(conversationApi, "sendMessage").mockImplementation(async (_id, payload) => {
      restPayload = payload;
      return msg(60, 1, { id: 60, senderId: 1, clientMsgId: payload.clientMsgId, content: payload.content });
    });
    await messages.sendText(10, "fallback");
    const wsPayload = rt.request.mock.calls[0]![1] as { clientMsgId: string };
    expect(restPayload?.clientMsgId).toBe(wsPayload.clientMsgId);
    const local = messages.sortedMessages(10)[0];
    expect(local).toMatchObject({ id: 60, seq: 1, sending: false, failed: false });
  });

  it("marks failed and retries with the same clientMsgId", async () => {
    const { conv, messages } = setup();
    conv.upsertConversation({ id: 10, type: 1, lastSeq: 0 });
    const rt = stubRealtime();
    rt.request.mockRejectedValue(new Error("WS_TIMEOUT"));
    const sendSpy = vi.spyOn(conversationApi, "sendMessage").mockRejectedValue(new Error("REST down"));
    await messages.sendText(10, "retry me");
    const failed = messages.sortedMessages(10)[0]!;
    expect(failed.failed).toBe(true);
    expect(failed.sending).toBe(false);
    const clientMsgId = failed.clientMsgId!;
    sendSpy.mockImplementation(async (_id, payload) =>
      msg(70, 1, { id: 70, senderId: 1, clientMsgId: payload.clientMsgId, content: payload.content })
    );
    await messages.retryMessage(10, clientMsgId);
    expect(sendSpy.mock.calls[0]![1]!.clientMsgId).toBe(clientMsgId);
    expect(sendSpy.mock.calls[1]![1]!.clientMsgId).toBe(clientMsgId);
    const local = messages.sortedMessages(10)[0]!;
    expect(local).toMatchObject({ id: 70, seq: 1, failed: false, sending: false });
    expect(messages.sortedMessages(10)).toHaveLength(1);
  });

  it("enqueues uploading bubbles immediately and sends only whitelisted media fields", async () => {
    const { conv, messages } = setup();
    conv.upsertConversation(convDto(10));
    const rt = stubRealtime();
    rt.request.mockImplementation(async (_cmd, payload) => ({
      cmd: Cmd.msgAck,
      ts: 1,
      data: {
        messageId: 80,
        seq: 1,
        createdAt: 2000,
        clientMsgId: (payload as { clientMsgId: string }).clientMsgId
      }
    }));
    let finishUpload!: (result: UploadResult) => void;
    const uploadSpy = vi
      .spyOn(fileApi, "upload")
      .mockImplementationOnce(() => new Promise<UploadResult>((resolve) => (finishUpload = resolve)));
    const input = {
      msgType: 3 as const,
      file: new Blob(["pdf"], { type: "application/pdf" }),
      filename: "report.pdf",
      category: 2 as const
    };
    const firstId = messages.enqueueMedia(10, input);
    const secondId = messages.enqueueMedia(10, { ...input, filename: "second.pdf" });
    expect(messages.sortedMessages(10)).toHaveLength(2);
    expect(messages.sortedMessages(10).every((item) => item.uploading)).toBe(true);
    expect(messages.sortedMessages(10).map((item) => item.uploadName)).toEqual(["report.pdf", "second.pdf"]);

    const processing = messages.processMedia(10, firstId);
    finishUpload({ fileId: 99, name: "report.pdf", size: 3, mime: "application/pdf", category: 2 });
    await processing;
    expect(uploadSpy).toHaveBeenCalledTimes(1);
    expect(rt.request).toHaveBeenCalledTimes(1);
    const sendFrame = rt.request.mock.calls[0]!;
    expect(sendFrame[0]).toBe(Cmd.msgSend);
    expect((sendFrame[1] as { content: unknown }).content).toEqual({ fileId: 99 });
    const sent = messages.sortedMessages(10).find((item) => item.clientMsgId === firstId)!;
    expect(sent).toMatchObject({ uploading: false, failed: false, id: 80, seq: 1 });
    expect(sent.content).toEqual({ fileId: 99, name: "report.pdf", size: 3, mime: "application/pdf" });
    const pending = messages.sortedMessages(10).find((item) => item.clientMsgId === secondId)!;
    expect(pending.uploading).toBe(true);

    messages.cancelUpload(10, secondId);
    expect(messages.sortedMessages(10).some((item) => item.clientMsgId === secondId)).toBe(false);
  });

  it("keeps a failed upload bubble and retries without reselecting the file", async () => {
    const { conv, messages } = setup();
    conv.upsertConversation(convDto(10));
    const rt = stubRealtime();
    rt.request.mockImplementation(async (_cmd, payload) => ({
      cmd: Cmd.msgAck,
      ts: 1,
      data: { messageId: 90, seq: 1, createdAt: 2000, clientMsgId: (payload as { clientMsgId: string }).clientMsgId }
    }));
    const uploadSpy = vi
      .spyOn(fileApi, "upload")
      .mockRejectedValueOnce(new Error("network"))
      .mockResolvedValueOnce({ fileId: 101, name: "report.pdf", size: 3, mime: "application/pdf", category: 2 });
    await messages.sendMedia(10, {
      msgType: 3,
      file: new Blob(["pdf"], { type: "application/pdf" }),
      filename: "report.pdf",
      category: 2
    });
    let bubble = messages.sortedMessages(10)[0]!;
    expect(bubble).toMatchObject({
      uploading: false,
      sending: false,
      failed: true,
      uploadError: "上传失败，请重试",
      uploadName: "report.pdf"
    });
    expect(messages.sortedMessages(10)).toHaveLength(1);

    await messages.retryMessage(10, bubble.clientMsgId!);
    expect(uploadSpy).toHaveBeenCalledTimes(2);
    expect(rt.request).toHaveBeenCalledTimes(1);
    bubble = messages.sortedMessages(10)[0]!;
    expect(bubble).toMatchObject({ uploading: false, failed: false, uploadError: "" });
    expect(bubble.content).toMatchObject({ fileId: 101, name: "report.pdf" });
  });

  it("cancels an in-flight upload and removes the uploading bubble", async () => {
    const { conv, messages } = setup();
    conv.upsertConversation(convDto(10));
    stubRealtime();
    let rejectUpload!: (err: Error) => void;
    vi.spyOn(fileApi, "upload").mockImplementation(
      () =>
        new Promise<UploadResult>((_resolve, reject) => {
          rejectUpload = reject;
        })
    );
    const sending = messages.sendMedia(10, {
      msgType: 3,
      file: new Blob(["pdf"]),
      filename: "report.pdf",
      category: 2
    });
    const bubble = messages.sortedMessages(10)[0]!;
    expect(bubble.uploading).toBe(true);
    await Promise.resolve();
    messages.cancelUpload(10, bubble.clientMsgId!);
    expect(messages.sortedMessages(10)).toHaveLength(0);
    rejectUpload(new Error("canceled"));
    await sending;
    expect(messages.sortedMessages(10)).toHaveLength(0);
  });

  it("detects seq holes, sends msg.sync and clears hole after backfill", async () => {
    const { conv, messages } = setup();
    conv.upsertConversation({ id: 10, type: 1, lastSeq: 1 });
    vi.spyOn(conversationApi, "listMessages").mockResolvedValue({ items: [msg(1, 1)], hasMore: false });
    const rt = stubRealtime();
    await messages.loadHistory(10);
    messages.receiveMessage(10, msg(3, 3));
    expect(rt.send).toHaveBeenCalledWith(Cmd.msgSync, {
      conversationId: 10,
      afterSeq: 1,
      limit: runtime.conv.syncMaxPerConv
    });
    expect(messages.buckets[10]?.hole).toBe(true);
    messages.receiveMessage(10, msg(2, 2));
    expect(messages.buckets[10]?.hole).toBe(false);
    expect(messages.sortedMessages(10).map((m) => m.seq)).toEqual([1, 2, 3]);
  });

  it("detects a seq jump even before history is loaded", () => {
    const { conv, messages } = setup();
    conv.upsertConversation({ id: 10, type: 1, lastSeq: 0 });
    const rt = stubRealtime();
    messages.receiveMessage(10, msg(3, 3));
    expect(messages.buckets[10]?.hole).toBe(true);
    expect(rt.send).toHaveBeenCalledWith(Cmd.msgSync, {
      conversationId: 10,
      afterSeq: 0,
      limit: runtime.conv.syncMaxPerConv
    });
    messages.receiveMessage(10, msg(2, 2));
    expect(rt.send).toHaveBeenCalledTimes(1);
    messages.receiveMessage(10, msg(1, 1));
    expect(messages.buckets[10]?.hole).toBe(false);
  });

  it("loads history cursor pages and merges older messages", async () => {
    const { conv, messages } = setup();
    conv.upsertConversation({ id: 10, type: 1, lastSeq: 4 });
    const listSpy = vi.spyOn(conversationApi, "listMessages");
    listSpy.mockResolvedValueOnce({ items: [msg(4, 4), msg(3, 3)], hasMore: true, nextCursor: 3 });
    listSpy.mockResolvedValueOnce({ items: [msg(2, 2), msg(1, 1)], hasMore: false, nextCursor: 1 });
    await messages.loadHistory(10);
    expect(messages.buckets[10]?.hasMore).toBe(true);
    await messages.loadMore(10);
    expect(listSpy).toHaveBeenLastCalledWith(10, 3, runtime.conv.historyPageSize);
    expect(messages.sortedMessages(10).map((m) => m.seq)).toEqual([1, 2, 3, 4]);
    expect(messages.buckets[10]?.hasMore).toBe(false);
  });

  it("does not double count unread for duplicate pushes in an inactive conversation", () => {
    const { conv, messages } = setup();
    conv.upsertConversation({ id: 10, type: 1, lastSeq: 0, unreadCount: 0 });
    messages.receiveMessage(10, msg(1, 1));
    messages.receiveMessage(10, msg(1, 1));
    const item = conv.list.find((c) => c.id === 10);
    expect(item?.unreadCount).toBe(1);
    expect(item?.lastSeq).toBe(1);
  });

  it("recalling an older message keeps the conversation last message preview intact", () => {
    const { conv, messages } = setup();
    conv.upsertConversation({ id: 10, type: 1, lastSeq: 0 });
    messages.receiveMessage(10, msg(1, 1));
    messages.receiveMessage(10, msg(2, 2));
    messages.handleFrame({ cmd: Cmd.msgRecall, ts: 1, data: { conversationId: 10, messageId: 1, operatorId: 2 } });
    const item = conv.list.find((c) => c.id === 10);
    expect(item?.lastMessageId).toBe(2);
    expect(item?.lastMessage).toMatchObject({ id: 2, status: 0 });
    messages.handleFrame({ cmd: Cmd.msgRecall, ts: 1, data: { conversationId: 10, messageId: 2, operatorId: 2 } });
    expect(conv.list.find((c) => c.id === 10)?.lastMessage?.status).toBe(1);
  });

  it("does not loop forever when sync reports hasMore without advancing lastSeq", async () => {
    const { conv, messages } = setup();
    conv.upsertConversation({ id: 10, type: 1, lastSeq: 0 });
    const syncSpy = vi.spyOn(conversationApi, "sync").mockResolvedValue({
      items: [{ conversationId: 10, lastSeq: 0, messages: [], hasMore: true }]
    });
    await messages.resyncAll();
    expect(syncSpy).toHaveBeenCalledTimes(1);
  });

  it("batches resyncAll by syncMaxConvs and follows hasMore", async () => {
    const { conv, messages } = setup();
    const total = runtime.conv.syncMaxConvs + 1;
    for (let i = 1; i <= total; i += 1) conv.upsertConversation({ id: i, type: 1, lastSeq: 0 });
    const syncSpy = vi.spyOn(conversationApi, "sync").mockImplementation(async (items) => ({
      items: items.map((it) => ({ conversationId: it.conversationId, lastSeq: 2, messages: [], hasMore: false }))
    }));
    await messages.resyncAll();
    expect(syncSpy).toHaveBeenCalledTimes(2);
    expect(syncSpy.mock.calls[0]![0]).toHaveLength(runtime.conv.syncMaxConvs);
    expect(syncSpy.mock.calls[1]![0]).toHaveLength(1);
  });

  it("follows hasMore during resync and updates conversation lastSeq", async () => {
    const { conv, messages } = setup();
    conv.upsertConversation({ id: 10, type: 1, lastSeq: 0 });
    const syncSpy = vi
      .spyOn(conversationApi, "sync")
      .mockResolvedValueOnce({
        items: [{ conversationId: 10, lastSeq: 3, messages: [msg(3, 3)], hasMore: true }]
      })
      .mockResolvedValueOnce({
        items: [{ conversationId: 10, lastSeq: 4, messages: [msg(4, 4)], hasMore: false }]
      });
    await messages.resyncAll();
    expect(syncSpy).toHaveBeenCalledTimes(2);
    expect(syncSpy.mock.calls[1]![0]![0]?.afterSeq).toBe(3);
    expect(messages.sortedMessages(10).map((m) => m.seq)).toEqual([3, 4]);
    expect(conv.list.find((c) => c.id === 10)?.lastSeq).toBe(4);
  });

  it("applies recall, read, conv.update and presence.update frames", () => {
    const { conv, messages } = setup();
    conv.upsertConversation({ id: 10, type: 1, lastSeq: 0 });
    messages.receiveMessage(10, msg(1, 1));
    messages.receiveMessage(10, msg(2, 2));
    expect(conv.list.find((c) => c.id === 10)?.lastMessage?.id).toBe(2);
    messages.handleFrame({ cmd: Cmd.msgRecall, ts: 1, data: { conversationId: 10, messageId: 2, operatorId: 2 } });
    expect(conv.list.find((c) => c.id === 10)?.lastMessage?.status).toBe(1);
    messages.handleFrame({ cmd: Cmd.msgRecall, ts: 1, data: { conversationId: 10, messageId: 1, operatorId: 2 } });
    expect(messages.buckets[10]?.byId.get(1)?.status).toBe(1);
    messages.handleFrame({ cmd: Cmd.msgRead, ts: 1, data: { conversationId: 10, userId: 2, readSeq: 2 } });
    expect(messages.buckets[10]?.peerReadSeq).toBe(2);
    messages.handleFrame({ cmd: Cmd.msgRead, ts: 1, data: { conversationId: 10, userId: 1, readSeq: 2 } });
    expect(messages.buckets[10]?.readSeq).toBe(2);
    messages.handleFrame({
      cmd: Cmd.convUpdate,
      ts: 1,
      data: { conversation: { id: 10, pinned: true, pinnedAt: 8 } }
    });
    expect(conv.list.find((c) => c.id === 10)?.pinned).toBe(true);
    messages.handleFrame({ cmd: Cmd.presenceUpdate, ts: 1, data: { userId: 2, online: true } });
    expect(conv.presenceByUser[2]?.online).toBe(true);
    messages.handleFrame({ cmd: Cmd.msgPush, ts: 1, data: { message: "broken" } });
    messages.handleFrame({ cmd: Cmd.msgRecall, ts: 1, data: { conversationId: 99, messageId: 1 } });
  });

  it("marks read once and recalls own message", async () => {
    const { conv, messages } = setup();
    conv.upsertConversation({ id: 10, type: 1, lastSeq: 2, unreadCount: 5 });
    messages.receiveMessage(10, msg(1, 1));
    messages.receiveMessage(10, msg(2, 2));
    const readSpy = vi.spyOn(conversationApi, "markRead").mockResolvedValue({ readSeq: 2 });
    await messages.markRead(10);
    expect(readSpy).toHaveBeenCalledWith(10, 2);
    expect(messages.buckets[10]?.readSeq).toBe(2);
    expect(conv.list.find((c) => c.id === 10)?.unreadCount).toBe(0);
    await messages.markRead(10);
    expect(readSpy).toHaveBeenCalledTimes(1);
    const rt = stubRealtime();
    rt.request.mockResolvedValue({ cmd: Cmd.msgRecall, ts: 1 });
    await messages.recall(10, 1);
    expect(messages.buckets[10]?.byId.get(1)?.status).toBe(1);
  });

  it("falls back to REST recall when WS recall fails", async () => {
    const { conv, messages } = setup();
    conv.upsertConversation({ id: 10, type: 1, lastSeq: 1 });
    messages.receiveMessage(10, msg(1, 1));
    const rt = stubRealtime();
    rt.request.mockRejectedValue(new Error("WS down"));
    const rest = vi.spyOn(conversationApi, "recall").mockResolvedValue({ messageId: 1, recalledAt: 1 });
    await messages.recall(10, 1);
    expect(rest).toHaveBeenCalledWith(1);
    expect(messages.buckets[10]?.byId.get(1)?.status).toBe(1);
  });

  it("shows the 24h recall rejection from WS without falling back to REST", async () => {
    const { conv, messages } = setup();
    conv.upsertConversation({ id: 10, type: 1, lastSeq: 1 });
    messages.receiveMessage(10, msg(1, 1));
    const rt = stubRealtime();
    rt.request.mockRejectedValue(new RealtimeRequestError(ErrorCode.RECALL_EXPIRED, "超过24小时不可撤回"));
    const rest = vi.spyOn(conversationApi, "recall").mockResolvedValue({ messageId: 1, recalledAt: 1 });
    await expect(messages.recall(10, 1)).rejects.toThrow("超过24小时不可撤回");
    expect(rest).not.toHaveBeenCalled();
    expect(messages.buckets[10]?.byId.get(1)?.status).toBe(0);
  });

  it("rejects empty and overlong text before optimistic insertion", async () => {
    const { conv, messages } = setup();
    conv.upsertConversation({ id: 10, type: 1, lastSeq: 0 });
    await expect(messages.sendText(10, "")).rejects.toThrow("消息不能为空");
    await expect(messages.sendText(10, "x".repeat(runtime.msg.textMaxLen + 1))).rejects.toThrow("消息内容过长");
    expect(messages.sortedMessages(10)).toHaveLength(0);
  });

  it("edits text via WS and refreshes message plus conversation preview", async () => {
    const { conv, messages } = setup();
    const original = msg(1, 1, { senderId: 1, content: { text: "before" } });
    conv.upsertConversation({ id: 10, type: 1, lastSeq: 1, lastMessageId: 1, lastMessage: original });
    messages.receiveMessage(10, original);
    const rt = stubRealtime();
    const edited = { ...original, content: { text: "after" }, editedAt: 1234 };
    rt.request.mockResolvedValue({ cmd: Cmd.msgEdit, data: { message: edited } } as Frame);
    await messages.editText(10, 1, "after");
    expect(rt.request).toHaveBeenCalledWith(Cmd.msgEdit, { messageId: 1, content: { text: "after" } });
    expect(messages.buckets[10]?.byId.get(1)?.content).toEqual({ text: "after" });
    expect(messages.buckets[10]?.byId.get(1)?.editedAt).toBe(1234);
    expect(conv.list[0]?.lastMessage?.content).toEqual({ text: "after" });
    expect(conv.list[0]?.lastMessage?.editedAt).toBe(1234);
  });

  it("shows the 24h edit rejection from WS without falling back to REST", async () => {
    const { conv, messages } = setup();
    conv.upsertConversation({ id: 10, type: 1, lastSeq: 1 });
    messages.receiveMessage(10, msg(1, 1, { senderId: 1, content: { text: "before" } }));
    const rt = stubRealtime();
    rt.request.mockRejectedValue(new RealtimeRequestError(ErrorCode.EDIT_EXPIRED, "超过24小时不可编辑"));
    const rest = vi.spyOn(conversationApi, "editMessage");
    await expect(messages.editText(10, 1, "late")).rejects.toThrow("超过24小时不可编辑");
    expect(rest).not.toHaveBeenCalled();
    expect(messages.buckets[10]?.byId.get(1)?.content).toEqual({ text: "before" });
    expect(messages.buckets[10]?.byId.get(1)?.editedAt).toBeUndefined();
  });

  it("falls back to REST edit when WS edit fails and validates local input", async () => {
    const { conv, messages } = setup();
    conv.upsertConversation({ id: 10, type: 1, lastSeq: 1 });
    const original = msg(1, 1, { senderId: 1, content: { text: "before" } });
    messages.receiveMessage(10, original);
    const rt = stubRealtime();
    rt.request.mockRejectedValue(new Error("WS down"));
    const rest = vi.spyOn(conversationApi, "editMessage").mockResolvedValue({
      ...original, content: { text: "fallback" }, editedAt: 5678
    });
    await messages.editText(10, 1, "fallback");
    expect(rest).toHaveBeenCalledWith(1, { text: "fallback" });
    expect(messages.buckets[10]?.byId.get(1)?.editedAt).toBe(5678);
    await expect(messages.editText(10, 1, "   ")).rejects.toThrow("消息不能为空");
    await expect(messages.editText(10, 1, "x".repeat(runtime.msg.textMaxLen + 1))).rejects.toThrow("消息内容过长");
  });
});
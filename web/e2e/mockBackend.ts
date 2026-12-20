import type { BrowserContext, Route, WebSocketRoute } from "@playwright/test";

import { runtime } from "../src/config/runtime";
import type { ConversationDTO, MessageDTO, UserDTO } from "../src/types";

interface StoredUser extends UserDTO {
  password: string;
}

interface StoredMessage extends MessageDTO {
  content: unknown;
}

interface StoredConversation {
  id: number;
  type: number;
  members: number[];
  lastSeq: number;
  pinned: boolean;
  pinnedAt: number;
  messages: StoredMessage[];
  memberReadSeq: Record<number, number>;
}

interface TokenRecord {
  userId: number;
  deviceId: string;
}

interface Conn {
  userId: number;
  route: WebSocketRoute;
  alive: boolean;
}

interface StoredFile {
  fileId: number;
  uploaderId: number;
  name: string;
  size: number;
  mime: string;
  category: number;
  bytes?: Buffer;
}

interface StoredCall {
  callId: string;
  callerId: number;
  calleeId: number;
  media: "audio" | "video";
  sdp: string;
  state: "ringing" | "connected";
  acceptedAt: number;
}

interface StoredFavorite {
  favoriteId: number;
  userId: number;
  messageId: number;
  conversationId: number;
  senderId: number;
  msgType: number;
  content: unknown;
  createdAt: number;
}

interface ParsedUpload {
  fields: Record<string, string>;
  file?: { filename: string; mime: string; size: number; bytes: Buffer };
}

function parseMultipart(buffer: Buffer, contentType: string): ParsedUpload {
  const fields: Record<string, string> = {};
  const boundaryMatch = /boundary=(?:"([^"]+)"|([^;]+))/i.exec(contentType);
  const boundary = boundaryMatch ? `--${(boundaryMatch[1] ?? boundaryMatch[2] ?? "").trim()}` : "";
  if (!boundary) return { fields };
  const raw = buffer.toString("latin1");
  let parsed: ParsedUpload = { fields };
  for (const part of raw.split(boundary)) {
    if (!part.includes("Content-Disposition")) continue;
    const headerEnd = part.indexOf("\r\n\r\n");
    if (headerEnd < 0) continue;
    const headers = part.slice(0, headerEnd);
    let body = part.slice(headerEnd + 4);
    if (body.endsWith("\r\n")) body = body.slice(0, -2);
    const nameMatch = /name="([^"]*)"/.exec(headers);
    if (!nameMatch) continue;
    const fileNameMatch = /filename="([^"]*)"/.exec(headers);
    if (fileNameMatch) {
      const mimeMatch = /content-type:\s*([^\r\n]+)/i.exec(headers);
      const bytes = Buffer.from(body, "latin1");
      parsed.file = {
        // FormData writes raw UTF-8 bytes into the header; parseMultipart reads
        // headers as latin1, so decode the filename back as UTF-8.
        filename: Buffer.from(fileNameMatch[1] ?? "file", "latin1").toString("utf8"),
        mime: (mimeMatch?.[1] ?? "application/octet-stream").trim(),
        size: bytes.length,
        bytes
      };
    } else {
      fields[nameMatch[1]!] = body;
    }
  }
  return parsed;
}

function silentWavDataUrl(): string {
  const sampleRate = 8000;
  const dataSize = sampleRate; // one second of 8-bit mono silence
  const header = Buffer.alloc(44);
  header.write("RIFF", 0, "ascii");
  header.writeUInt32LE(36 + dataSize, 4);
  header.write("WAVEfmt ", 8, "ascii");
  header.writeUInt32LE(16, 16);
  header.writeUInt16LE(1, 20);
  header.writeUInt16LE(1, 22);
  header.writeUInt32LE(sampleRate, 24);
  header.writeUInt32LE(sampleRate, 28);
  header.writeUInt16LE(1, 32);
  header.writeUInt16LE(8, 34);
  header.write("data", 36, "ascii");
  header.writeUInt32LE(dataSize, 40);
  const pcm = Buffer.alloc(dataSize, 128);
  return `data:audio/wav;base64,${Buffer.concat([header, pcm]).toString("base64")}`;
}

const MOCK_IMAGE_URL = `data:image/svg+xml;charset=utf-8,${encodeURIComponent(
  '<svg xmlns="http://www.w3.org/2000/svg" width="80" height="60"><rect width="80" height="60" fill="#4e8df5"/></svg>'
)}`;

export interface ReceivedFrame {
  userId: number;
  cmd: string;
  reqId?: string;
  data?: Record<string, unknown>;
}

type Json = Record<string, unknown>;

const DEFAULT_PAGE_SIZE = runtime.conv.historyPageSize;

function nowMs(): number {
  return Date.now();
}

function isRecord(value: unknown): value is Json {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function envelopeOk(data: unknown): { status: number; body: string } {
  return { status: 200, body: JSON.stringify({ code: 0, message: "ok", data, traceId: "e2e" }) };
}

function envelopeErr(code: number, message: string): { status: number; body: string } {
  return { status: 200, body: JSON.stringify({ code, message, data: null, traceId: "e2e" }) };
}

/** In-process fake backend shared by every browser context of an E2E test. */
export class MockBackend {
  readonly users: StoredUser[] = [
    { userId: 1, account: "alice", password: "pw123456", nickname: "Alice", avatarFileId: 0, signature: "", gender: 0 },
    { userId: 2, account: "bob", password: "pw123456", nickname: "Bob", avatarFileId: 0, signature: "", gender: 0 },
    { userId: 3, account: "carol", password: "pw123456", nickname: "Carol", avatarFileId: 0, signature: "", gender: 0 }
  ];
  readonly conversations: StoredConversation[] = [
    { id: 100, type: 1, members: [1, 2], lastSeq: 0, pinned: false, pinnedAt: 0, messages: [], memberReadSeq: {} }
  ];
  readonly receivedFrames: ReceivedFrame[] = [];
  readonly ticketRequests: Record<number, number> = {};
  readonly wsConnectCount: Record<number, number> = {};
  readonly sendAttempts: Record<string, number> = {};
  readonly blockedTicketUsers = new Set<number>();
  readonly friendPairs: Array<{ userId: number; friendId: number }> = [
    { userId: 1, friendId: 2 },
    { userId: 2, friendId: 1 }
  ];
  readonly friendRequests: Array<{
    requestId: number;
    fromUserId: number;
    toUserId: number;
    message: string;
    status: number;
    createdAt: number;
  }> = [];
  readonly blockedUsers = new Set<string>();
  readonly files: StoredFile[] = [];
  readonly calls = new Map<string, StoredCall>();
  private fileSeq = 0;
  readonly groups: Array<Record<string, unknown> & { groupId: number; ownerId: number; memberIds: number[] }> = [];
  readonly groupNotices: Array<{ noticeId: number; groupId: number; publisherId: number; content: string; createdAt: number }> = [];
  readonly joinRequests: Array<{ requestId: number; groupId: number; userId: number; message: string; status: number; createdAt: number }> = [];
  readonly favorites: StoredFavorite[] = [];
  readonly recallExpiredIds = new Set<number>();
  readonly editExpiredIds = new Set<number>();
  private friendSeq = 0;
  private groupSeq = 0;
  private noticeSeq = 0;
  private joinSeq = 0;
  private favoriteSeq = 0;
  private convSeq = 300;
  private groupMutes = new Map<string, number>();
  refreshCalls = 0;
  rejectRefresh = false;
  dropNextSendAck = false;

  private accessTokens = new Map<string, TokenRecord>();
  private refreshTokens = new Map<string, TokenRecord>();
  /** 同账号同设备活跃会话（userId:deviceId），对齐后端 30009 拦截。 */
  private activeDeviceSessions = new Set<string>();
  private tickets = new Map<string, number>();
  private conns = new Set<Conn>();
  private tokenSeq = 0;
  private ticketSeq = 0;
  private messageId = 1000;
  private createdAt = 1_700_000_000_000;

  userByAccount(account: string): StoredUser | undefined {
    return this.users.find((u) => u.account === account);
  }

  publicUser(userId: number): UserDTO | undefined {
    const user = this.users.find((u) => u.userId === userId);
    if (!user) return undefined;
    const { password: _password, ...dto } = user;
    return dto;
  }

  isOnline(userId: number): boolean {
    for (const conn of this.conns) {
      if (conn.userId === userId && conn.alive) return true;
    }
    return false;
  }

  allMessages(conversationId = 100): StoredMessage[] {
    return this.conversations.find((c) => c.id === conversationId)?.messages ?? [];
  }

  async install(context: BrowserContext): Promise<void> {
    await context.route("**/api/v1/**", (route) => this.handleRest(route));
    await context.routeWebSocket(/\/ws/, (route) => this.attachSocket(route));
  }

  /** Marks the latest message with matching text as older than the 24h edit window. */
  expireEditByText(text: string): number {
    const messageId = this.findLatestTextMessageId(text);
    if (messageId > 0) this.editExpiredIds.add(messageId);
    return messageId;
  }

  private findLatestTextMessageId(text: string): number {
    for (const conv of this.conversations) {
      for (let i = conv.messages.length - 1; i >= 0; i -= 1) {
        const message = conv.messages[i]!;
        const content = message.content as Record<string, unknown> | undefined;
        if (message.msgType === 1 && content && typeof content === "object" && content.text === text) return message.id;
      }
    }
    return 0;
  }

  /** Marks the latest message with matching text as older than the 24h recall window. */
  expireRecallByText(text: string): number {
    const messageId = this.findLatestTextMessageId(text);
    if (messageId > 0) this.recallExpiredIds.add(messageId);
    return messageId;
  }

  duplicateLastPush(conversationId = 100): void {
    const conv = this.findConversation(conversationId);
    const last = conv?.messages[conv.messages.length - 1];
    if (!conv || !last) return;
    this.broadcastToMembers(conv.id, { cmd: "msg.push", ts: nowMs(), data: { message: last } });
  }

  kickUser(userId: number, message = "账号已被封禁"): void {
    for (const conn of [...this.conns]) {
      if (conn.userId !== userId) continue;
      this.sendToConn(conn, { cmd: "kick", ts: nowMs(), data: { reason: "banned", message } });
      this.closeConn(conn);
    }
  }

  expireAuth(userId: number): void {
    this.sendToUser(userId, { cmd: "auth.expired", ts: nowMs(), data: { reason: "expired" } });
  }

  sendServerReconnect(userId: number, afterMs: number): void {
    this.sendToUser(userId, { cmd: "server.reconnect", ts: nowMs(), data: { afterMs } });
  }

  dropUserConnections(userId: number): void {
    for (const conn of [...this.conns]) {
      if (conn.userId === userId) this.closeConn(conn);
    }
  }

  appendMessageSilently(conversationId: number, senderId: number, text: string): void {
    const conv = this.findConversation(conversationId);
    if (!conv) return;
    this.findOrCreateMessage(conv, senderId, {
      clientMsgId: `silent-${++this.messageId}`,
      msgType: 1,
      content: { text },
      replyToId: 0
    });
  }

  private closeConn(conn: Conn): void {
    conn.alive = false;
    this.conns.delete(conn);
    void conn.route.close().catch(() => undefined);
  }

  private findConversation(id: number): StoredConversation | undefined {
    return this.conversations.find((c) => c.id === id);
  }

  private isMember(conv: StoredConversation, userId: number): boolean {
    return conv.members.includes(userId);
  }

  private nextTokens(userId: number, deviceId: string): { accessToken: string; refreshToken: string; expiresIn: number } {
    const n = ++this.tokenSeq;
    const accessToken = `access-${userId}-${n}`;
    const refreshToken = `refresh-${userId}-${n}`;
    this.accessTokens.set(accessToken, { userId, deviceId });
    this.refreshTokens.set(refreshToken, { userId, deviceId });
    return { accessToken, refreshToken, expiresIn: 3600 };
  }

  private messageDto(message: StoredMessage): MessageDTO {
    return { ...message };
  }

  private conversationDto(conv: StoredConversation, userId: number): ConversationDTO {
    const peerId = conv.members.find((id) => id !== userId) ?? userId;
    const last = conv.messages[conv.messages.length - 1];
    const result: ConversationDTO = {
      id: conv.id,
      type: conv.type,
      lastSeq: conv.lastSeq,
      pinned: conv.pinned,
      pinnedAt: conv.pinnedAt,
      unreadCount: 0
    };
    if (conv.type === 2) {
      const group = this.groups.find((g) => Number(g.conversationId) === conv.id);
      if (group) {
        result.groupId = group.groupId;
        result.group = this.groupView(group, userId) as unknown as ConversationDTO["group"];
      }
    } else {
      result.peer = this.publicUser(peerId);
    }
    if (last) {
      result.lastMessageId = last.id;
      result.lastMessageAt = last.createdAt;
      result.lastMessage = this.messageDto(last);
    }
    return result;
  }

  private broadcastConvUpdate(conv: StoredConversation): void {
    for (const memberId of conv.members) {
      this.sendToUser(memberId, {
        cmd: "conv.update",
        ts: nowMs(),
        data: { conversation: this.conversationDto(conv, memberId) }
      });
    }
  }

  private broadcastToMembers(conversationId: number, frame: Json): void {
    const conv = this.findConversation(conversationId);
    if (!conv) return;
    for (const memberId of conv.members) this.sendToUser(memberId, frame);
  }

  private sendToUser(userId: number, frame: Json): void {
    for (const conn of this.conns) {
      if (conn.userId === userId && conn.alive) this.sendToConn(conn, frame);
    }
  }

  private sendToConn(conn: Conn, frame: Json): void {
    try {
      conn.route.send(JSON.stringify(frame));
    } catch {
      // Connection may be closing; nothing to do in the mock.
    }
  }

  private findOrCreateMessage(conv: StoredConversation, senderId: number, payload: Json): StoredMessage {
    const clientMsgId = typeof payload.clientMsgId === "string" ? payload.clientMsgId : "";
    if (clientMsgId) {
      const existing = conv.messages.find((m) => m.senderId === senderId && m.clientMsgId === clientMsgId);
      if (existing) return existing;
    }
    const message: StoredMessage = {
      id: ++this.messageId,
      conversationId: conv.id,
      seq: ++conv.lastSeq,
      senderId,
      msgType: typeof payload.msgType === "number" ? payload.msgType : 1,
      content: payload.content,
      clientMsgId,
      replyToId: typeof payload.replyToId === "number" ? payload.replyToId : 0,
      status: 0,
      createdAt: ++this.createdAt
    };
    conv.messages.push(message);
    return message;
  }

  private publishMessage(conv: StoredConversation, message: StoredMessage): void {
    this.broadcastToMembers(conv.id, {
      cmd: "msg.push",
      ts: nowMs(),
      data: { message: this.messageDto(message) }
    });
    this.broadcastConvUpdate(conv);
  }

  private attachSocket(route: WebSocketRoute): void {
    const url = new URL(route.url(), "http://localhost");
    const ticket = url.searchParams.get("ticket") ?? "";
    const userId = this.tickets.get(ticket);
    this.tickets.delete(ticket);
    if (!userId) {
      route.onMessage(() => undefined);
      void route.close({ code: 20004, reason: "invalid ticket" }).catch(() => undefined);
      return;
    }
    const conn: Conn = { userId, route, alive: true };
    this.conns.add(conn);
    this.wsConnectCount[userId] = (this.wsConnectCount[userId] ?? 0) + 1;
    route.onMessage((raw) => this.handleClientFrame(conn, typeof raw === "string" ? raw : raw.toString()));
    route.onClose(() => {
      if (!conn.alive) return;
      conn.alive = false;
      this.conns.delete(conn);
      this.broadcastPresence(userId, false);
    });
    this.broadcastPresence(userId, true);
  }

  private broadcastPresence(_userId: number, _online: boolean): void {
    // 在线状态已隐藏：不再向其他用户广播 presence.update。
  }

  private handleClientFrame(conn: Conn, raw: string): void {
    let frame: Json;
    try {
      const parsed: unknown = JSON.parse(raw);
      if (!isRecord(parsed) || typeof parsed.cmd !== "string") return;
      frame = parsed;
    } catch {
      return;
    }
    const cmd = frame.cmd as string;
    const data = isRecord(frame.data) ? frame.data : {};
    const reqId = typeof frame.reqId === "string" ? frame.reqId : undefined;
    this.receivedFrames.push({ userId: conn.userId, cmd, reqId, data });
    if (cmd === "ping") {
      this.sendToConn(conn, { cmd: "pong", reqId, ts: nowMs(), data: {} });
      return;
    }
    if (cmd === "msg.send") this.handleWsSend(conn, reqId, data);
    else if (cmd === "msg.recall") this.handleWsRecall(conn, reqId, data);
    else if (cmd === "msg.edit") this.handleWsEdit(conn, reqId, data);
    else if (cmd === "msg.read") this.handleWsRead(conn, reqId, data);
    else if (cmd === "conv.pin") this.handleWsPin(conn, reqId, data);
    else if (cmd === "msg.sync") this.handleWsSync(conn, reqId, data);
    else if (cmd.startsWith("call.")) this.handleCallFrame(conn, cmd, data);
    else {
      this.sendToConn(conn, {
        cmd: "error",
        reqId,
        ts: nowMs(),
        data: { code: 10001, message: "未知命令" }
      });
    }
  }

  private handleWsSend(conn: Conn, reqId: string | undefined, data: Json): void {
    const conv = this.findConversation(Number(data.conversationId ?? 100));
    if (!conv || !this.isMember(conv, conn.userId)) return;
    const clientMsgId = typeof data.clientMsgId === "string" ? data.clientMsgId : "";
    const msgType = Number(data.msgType ?? 1);
    let payload: Json | null = data;
    if (msgType >= 2 && msgType <= 5) {
      payload = this.rewriteRichContent(conn, reqId, msgType, data);
      if (!payload) return;
    } else if (msgType >= 6 && msgType <= 8) {
      this.sendError(conn, reqId, 10001, "不支持客户端直接发送该类型消息");
      return;
    }
    if (!payload) return;
    const attemptKey = `${conn.userId}:${clientMsgId}`;
    this.sendAttempts[attemptKey] = (this.sendAttempts[attemptKey] ?? 0) + 1;
    const message = this.findOrCreateMessage(conv, conn.userId, payload);
    this.publishMessage(conv, message);
    if (this.dropNextSendAck) {
      this.dropNextSendAck = false;
      return;
    }
    this.sendToConn(conn, {
      cmd: "msg.ack",
      reqId,
      ts: nowMs(),
      data: {
        messageId: message.id,
        clientMsgId,
        conversationId: conv.id,
        seq: message.seq,
        createdAt: message.createdAt
      }
    });
  }

  private sendError(conn: Conn, reqId: string | undefined, code: number, message: string): void {
    this.sendToConn(conn, { cmd: "error", reqId, ts: nowMs(), data: { code, message } });
  }

  private rewriteRichContent(
    conn: Conn,
    reqId: string | undefined,
    msgType: number,
    data: Json
  ): Json | null {
    const content = isRecord(data.content) ? data.content : {};
    const categoryForType: Record<number, number> = { 2: 1, 3: 2, 4: 3, 5: 4 };
    const file = this.files.find((f) => f.fileId === Number(content.fileId ?? 0));
    if (!file || file.category !== categoryForType[msgType]) {
      this.sendError(conn, reqId, 10001, "文件参数错误");
      return null;
    }
    if (file.uploaderId !== conn.userId) {
      this.sendError(conn, reqId, 20003, "无权使用该文件");
      return null;
    }
    const rewritten: Json = { fileId: file.fileId, name: file.name, size: file.size, mime: file.mime };
    if (msgType === 2) {
      if (typeof content.width === "number") rewritten.width = content.width;
      if (typeof content.height === "number") rewritten.height = content.height;
    } else if (msgType === 4) {
      const duration = Number(content.duration ?? 0);
      if (!(duration > 0) || duration > runtime.voice.maxDuration) {
        this.sendError(conn, reqId, 10001, "语音时长不合法");
        return null;
      }
      rewritten.duration = duration;
    } else if (msgType === 5) {
      const duration = Number(content.duration ?? 0);
      if (!(duration > 0)) {
        this.sendError(conn, reqId, 10001, "视频时长不合法");
        return null;
      }
      rewritten.duration = duration;
      if (typeof content.width === "number") rewritten.width = content.width;
      if (typeof content.height === "number") rewritten.height = content.height;
      if (content.posterFileId !== undefined && content.posterFileId !== 0) {
        const poster = this.files.find((f) => f.fileId === Number(content.posterFileId));
        if (!poster || poster.category !== 1 || poster.uploaderId !== conn.userId) {
          this.sendError(conn, reqId, 10001, "封面参数错误");
          return null;
        }
        rewritten.posterFileId = poster.fileId;
      }
    }
    return { ...data, content: rewritten };
  }

  private handleCallFrame(conn: Conn, cmd: string, data: Json): void {
    const callId = typeof data.callId === "string" ? data.callId : "";
    if (!callId) return;
    if (cmd === "call.invite") {
      const toUserId = Number(data.toUserId ?? 0);
      const media = data.media === "video" ? "video" : "audio";
      const sdp = typeof data.sdp === "string" ? data.sdp : "";
      if (!toUserId || !sdp) return;
      if (!this.isOnline(toUserId)) {
        this.sendToConn(conn, { cmd: "call.offline", ts: nowMs(), data: { callId, toUserId, reason: "offline" } });
        return;
      }
      if (this.isUserBusy(conn.userId) || this.isUserBusy(toUserId)) {
        this.sendToConn(conn, { cmd: "call.busy", ts: nowMs(), data: { callId, toUserId, reason: "busy" } });
        return;
      }
      this.calls.set(callId, {
        callId,
        callerId: conn.userId,
        calleeId: toUserId,
        media,
        sdp,
        state: "ringing",
        acceptedAt: 0
      });
      this.sendToUser(toUserId, {
        cmd: "call.invite",
        ts: nowMs(),
        data: { callId, fromUserId: conn.userId, media, sdp }
      });
      return;
    }
    const call = this.calls.get(callId);
    if (!call) return;
    if (cmd === "call.accept" && call.calleeId === conn.userId && call.state === "ringing") {
      call.state = "connected";
      call.acceptedAt = nowMs();
      this.sendToUser(call.callerId, {
        cmd: "call.answer",
        ts: nowMs(),
        data: { callId, fromUserId: conn.userId, sdp: typeof data.sdp === "string" ? data.sdp : "", media: call.media }
      });
      return;
    }
    if (cmd === "call.reject" && call.calleeId === conn.userId) {
      this.calls.delete(callId);
      this.sendToUser(call.callerId, {
        cmd: "call.reject",
        ts: nowMs(),
        data: { callId, fromUserId: conn.userId, reason: "rejected" }
      });
      return;
    }
    if (cmd === "call.candidate") {
      const peerId = conn.userId === call.callerId ? call.calleeId : call.callerId;
      this.sendToUser(peerId, {
        cmd: "call.candidate",
        ts: nowMs(),
        data: { callId, fromUserId: conn.userId, candidate: data.candidate }
      });
      return;
    }
    if (cmd === "call.hangup") {
      if (conn.userId !== call.callerId && conn.userId !== call.calleeId) return;
      this.calls.delete(callId);
      const peerId = conn.userId === call.callerId ? call.calleeId : call.callerId;
      this.sendToUser(peerId, {
        cmd: "call.hangup",
        ts: nowMs(),
        data: { callId, fromUserId: conn.userId, reason: "hangup" }
      });
      if (call.state === "connected") {
        const duration = Math.max(0, Math.floor((nowMs() - call.acceptedAt) / 1000));
        this.appendCallRecord(call, duration);
      }
    }
  }

  private isUserBusy(userId: number): boolean {
    for (const call of this.calls.values()) {
      if (call.callerId === userId || call.calleeId === userId) return true;
    }
    return false;
  }

  private appendCallRecord(call: StoredCall, duration: number): void {
    const conv = this.conversations.find(
      (c) => c.type === 1 && c.members.includes(call.callerId) && c.members.includes(call.calleeId)
    );
    if (!conv) return;
    const message: StoredMessage = {
      id: ++this.messageId,
      conversationId: conv.id,
      seq: ++conv.lastSeq,
      senderId: call.callerId,
      msgType: 8,
      content: { callId: call.callId, media: call.media, duration, status: 1 },
      clientMsgId: `call:${call.callId}`,
      replyToId: 0,
      status: 0,
      createdAt: ++this.createdAt
    };
    conv.messages.push(message);
    this.publishMessage(conv, message);
  }

  private fileUrl(file: StoredFile): string {
    if (file.category === 1) {
      if (file.bytes && file.bytes.length > 0) {
        return `data:${file.mime || "image/png"};base64,${file.bytes.toString("base64")}`;
      }
      return MOCK_IMAGE_URL;
    }
    if (file.category === 2) {
      const bytes = file.bytes ?? Buffer.from("mock-file");
      const mime = file.mime || "application/octet-stream";
      return `data:${mime};base64,${bytes.toString("base64")}`;
    }
    if (file.category === 3) return silentWavDataUrl();
    return `data:video/mp4;base64,${Buffer.from("mock-video").toString("base64")}`;
  }

  private handleWsRecall(conn: Conn, reqId: string | undefined, data: Json): void {
    const messageId = Number(data.messageId);
    const found = this.findMessage(messageId);
    if (!found) {
      this.sendToConn(conn, { cmd: "error", reqId, ts: nowMs(), data: { code: 40003, message: "消息不存在" } });
      return;
    }
    const { conv, message } = found;
    if (!this.isMember(conv, conn.userId)) return;
    if (this.recallExpiredIds.has(messageId)) {
      this.sendToConn(conn, { cmd: "error", reqId, ts: nowMs(), data: { code: 40004, message: "超过24小时不可撤回" } });
      return;
    }
    message.status = 1;
    const payload = { conversationId: conv.id, messageId, operatorId: conn.userId, recalledAt: nowMs() };
    this.sendToConn(conn, { cmd: "msg.recall", reqId, ts: nowMs(), data: payload });
    for (const memberId of conv.members) {
      if (memberId === conn.userId) continue;
      this.sendToUser(memberId, { cmd: "msg.recall", ts: nowMs(), data: payload });
    }
    this.broadcastConvUpdate(conv);
  }

  private applyMockEdit(
    conv: StoredConversation,
    message: StoredMessage,
    userId: number,
    rawContent: unknown
  ): { error?: { code: number; message: string }; payload?: Json; message?: StoredMessage } {
    if (message.senderId !== userId) return { error: { code: 40008, message: "仅本人消息可编辑" } };
    if (message.status === 1) return { error: { code: 40008, message: "已撤回消息不可编辑" } };
    if (message.msgType !== 1) return { error: { code: 40008, message: "仅文本消息可编辑" } };
    if (this.editExpiredIds.has(message.id)) return { error: { code: 40007, message: "超过24小时不可编辑" } };
    const content = isRecord(rawContent) ? rawContent : {};
    const text = typeof content.text === "string" ? content.text : "";
    if (!text.trim()) return { error: { code: 10001, message: "消息内容不能为空" } };
    if (text.length > runtime.msg.textMaxLen) return { error: { code: 10001, message: "消息文本超长" } };
    const editedAt = nowMs();
    message.content = { text };
    message.editedAt = editedAt;
    return {
      message,
      payload: {
        conversationId: conv.id,
        messageId: message.id,
        operatorId: userId,
        editedAt,
        message: this.messageDto(message)
      }
    };
  }

  private handleWsEdit(conn: Conn, reqId: string | undefined, data: Json): void {
    const messageId = Number(data.messageId);
    const found = this.findMessage(messageId);
    if (!found) {
      this.sendToConn(conn, { cmd: "error", reqId, ts: nowMs(), data: { code: 40003, message: "消息不存在" } });
      return;
    }
    const { conv, message } = found;
    if (!this.isMember(conv, conn.userId)) return;
    const result = this.applyMockEdit(conv, message, conn.userId, data.content);
    if (result.error) {
      this.sendToConn(conn, { cmd: "error", reqId, ts: nowMs(), data: result.error });
      return;
    }
    const payload = result.payload!;
    this.sendToConn(conn, { cmd: "msg.edit", reqId, ts: nowMs(), data: payload });
    for (const memberId of conv.members) {
      if (memberId === conn.userId) continue;
      this.sendToUser(memberId, { cmd: "msg.edit", ts: nowMs(), data: payload });
    }
    this.broadcastConvUpdate(conv);
  }

  private handleWsRead(conn: Conn, reqId: string | undefined, data: Json): void {
    const conv = this.findConversation(Number(data.conversationId ?? 100));
    const readSeq = Number(data.readSeq ?? 0);
    if (!conv || !this.isMember(conv, conn.userId)) return;
    conv.memberReadSeq[conn.userId] = readSeq;
    const payload = { conversationId: conv.id, userId: conn.userId, readSeq };
    this.sendToConn(conn, { cmd: "msg.read", reqId, ts: nowMs(), data: payload });
    for (const memberId of conv.members) {
      if (memberId !== conn.userId) this.sendToUser(memberId, { cmd: "msg.read", ts: nowMs(), data: payload });
    }
  }

  private handleWsPin(conn: Conn, reqId: string | undefined, data: Json): void {
    const conv = this.findConversation(Number(data.conversationId ?? 100));
    if (!conv || !this.isMember(conv, conn.userId)) return;
    conv.pinned = Boolean(data.pinned);
    conv.pinnedAt = conv.pinned ? nowMs() : 0;
    const payload = { conversationId: conv.id, pinned: conv.pinned, pinnedAt: conv.pinnedAt };
    this.sendToConn(conn, { cmd: "conv.update", reqId, ts: nowMs(), data: { conversation: { id: conv.id, ...payload } } });
    this.broadcastConvUpdate(conv);
  }

  private handleWsSync(conn: Conn, reqId: string | undefined, data: Json): void {
    const conv = this.findConversation(Number(data.conversationId ?? 100));
    if (!conv || !this.isMember(conv, conn.userId)) return;
    const afterSeq = Number(data.afterSeq ?? 0);
    const limit = Number(data.limit ?? runtime.conv.syncMaxPerConv);
    const chunk = conv.messages
      .filter((m) => m.seq > afterSeq)
      .sort((a, b) => a.seq - b.seq)
      .slice(0, limit);
    for (const message of chunk) {
      this.sendToConn(conn, {
        cmd: "msg.push",
        reqId,
        ts: nowMs(),
        data: { message: this.messageDto(message) }
      });
    }
  }

  private findMessage(messageId: number): { conv: StoredConversation; message: StoredMessage } | undefined {
    for (const conv of this.conversations) {
      const message = conv.messages.find((m) => m.id === messageId);
      if (message) return { conv, message };
    }
    return undefined;
  }

  private authUser(route: Route): number | undefined {
    const header = route.request().headers()["authorization"] ?? "";
    const token = header.replace(/^Bearer\s+/i, "");
    return this.accessTokens.get(token)?.userId;
  }

  private restUploadFile(
    userId: number,
    category: number,
    body: Json,
    upload?: ParsedUpload
  ): { status: number; body: string } {
    if (!upload?.file) return envelopeErr(10001, "缺少文件");
    if (![1, 2, 3, 4].includes(category)) return envelopeErr(10001, "文件分类不合法");
    if (upload.file.size > (category === 4 ? runtime.file.videoMaxSize : runtime.file.maxSize)) {
      return envelopeErr(60001, "文件过大");
    }
    const file: StoredFile = {
      fileId: ++this.fileSeq,
      uploaderId: userId,
      name: upload.file.filename,
      size: upload.file.size,
      mime: upload.file.mime,
      category,
      bytes: upload.file.bytes
    };
    this.files.push(file);
    return envelopeOk({
      fileId: file.fileId,
      name: file.name,
      size: file.size,
      mime: file.mime,
      category: file.category,
      url: this.fileUrl(file),
      expiresAt: nowMs() + 3600_000
    });
  }

  private restFileRoute(
    method: string,
    fileId: number,
    userId: number,
    download = false
  ): { status: number; body: string } {
    const file = this.files.find((f) => f.fileId === fileId);
    if (!file) return envelopeErr(60003, "文件不存在");
    if (method === "GET") {
      return envelopeOk({
        fileId: file.fileId,
        uploaderId: file.uploaderId,
        name: file.name,
        size: file.size,
        mime: file.mime,
        url: this.fileUrl(file),
        expiresAt: nowMs() + 3600_000,
        download
      });
    }
    if (method === "DELETE") {
      if (file.uploaderId !== userId) return envelopeErr(60003, "文件不存在");
      this.files.splice(this.files.indexOf(file), 1);
      return envelopeOk({ fileId });
    }
    return envelopeErr(10001, "不支持的请求");
  }

  private async handleRest(route: Route): Promise<void> {
    const request = route.request();
    const url = new URL(request.url());
    const path = url.pathname.replace(/^\/api\/v1/, "");
    const method = request.method();
    const downloadMatch = /^\/files\/(\d+)\/download$/.exec(path);
    if (method === "GET" && downloadMatch) {
      await this.restDownloadFile(route, Number(downloadMatch[1]!));
      return;
    }
    let body: Json = {};
    let upload: ParsedUpload | undefined;
    const contentType = request.headers()["content-type"] ?? "";
    if (contentType.includes("multipart/form-data")) {
      upload = parseMultipart(request.postDataBuffer() ?? Buffer.alloc(0), contentType);
      body = { ...upload.fields };
      if (upload.file) {
        body.size = upload.file.size;
        body.mime = upload.file.mime;
        body.name = upload.file.filename;
      }
    } else {
      try {
        const raw = request.postData();
        if (raw) {
          const parsed: unknown = JSON.parse(raw);
          if (isRecord(parsed)) body = parsed;
        }
      } catch {
        body = {};
      }
    }
    const result = this.dispatchRest({ method, path, query: url.searchParams, body, upload, route });
    await route.fulfill({ status: result.status, contentType: "application/json", body: result.body });
    return;
  }

  private async restDownloadFile(route: Route, fileId: number): Promise<void> {
    if (this.authUser(route) === undefined) {
      const result = envelopeErr(20001, "未登录");
      await route.fulfill({ status: result.status, contentType: "application/json", body: result.body });
      return;
    }
    const file = this.files.find((f) => f.fileId === fileId);
    if (!file) {
      const result = envelopeErr(60003, "文件不存在");
      await route.fulfill({ status: result.status, contentType: "application/json", body: result.body });
      return;
    }
    const bytes = file.bytes ?? Buffer.from("mock-file");
    const fallbackName = file.name.replace(/[^\x20-\x7e]/g, "_").replace(/["\\]/g, "_");
    await route.fulfill({
      status: 200,
      headers: {
        "Content-Type": file.mime || "application/octet-stream",
        "Content-Disposition": `attachment; filename="${fallbackName}"; filename*=UTF-8''${encodeURIComponent(file.name)}`
      },
      body: bytes
    });
  }

  private dispatchRest(req: {
    method: string;
    path: string;
    query: URLSearchParams;
    body: Json;
    upload?: ParsedUpload;
    route: Route;
  }): { status: number; body: string } {
    const { method, path, body, route } = req;
    if (method === "POST" && path === "/auth/register") return this.restRegister(body);
    if (method === "POST" && path === "/auth/login") return this.restLogin(body, route);
    if (method === "POST" && path === "/auth/refresh") return this.restRefresh(body);
    if (method === "POST" && path === "/auth/logout") return this.restLogout(body, route);
    const userId = this.authUser(route);
    if (userId === undefined) return envelopeErr(20001, "未登录");
    if (method === "POST" && path === "/auth/ws-ticket") return this.restWsTicket(userId);
    if (method === "GET" && path === "/conversations") return this.restListConversations(userId);
    if (method === "POST" && path === "/conversations/single") return this.restCreateSingle(body, userId);
    if (method === "POST" && path === "/conversations/sync") return this.restSync(body, userId);
    const convMatch = /^\/conversations\/(\d+)(?:\/(messages|read|pin))?$/.exec(path);
    if (convMatch) {
      const conversationId = Number(convMatch[1]!);
      return this.restConversationRoute(req, conversationId, convMatch[2], userId);
    }
    const msgMatch = /^\/messages\/(\d+)(\/(recall|forward))?$/.exec(path);
    if (msgMatch) {
      return this.restMessageRoute(method, Number(msgMatch[1]!), msgMatch[3] ?? "", userId, body);
    }
    if (method === "POST" && path === "/files/upload") {
      return this.restUploadFile(userId, Number(req.query.get("category") ?? body.category ?? 0), body, req.upload);
    }
    if (method === "GET" && path === "/call/ice") {
      return envelopeOk({
        urls: ["stun:stun.mock.test:3478"],
        username: `${Math.floor(Date.now() / 1000) + 600}:${userId}`,
        credential: "mock-credential",
        ttl: 600
      });
    }
    const fileMatch = /^\/files\/(\d+)$/.exec(path);
    if (fileMatch) {
      return this.restFileRoute(method, Number(fileMatch[1]!), userId, req.query.get("download") === "1");
    }
    if (method === "GET" && path === "/users/me") return envelopeOk(this.publicUser(userId));
    if (method === "GET" && path === "/announcements/active") return envelopeOk({ items: [] });
    if (method === "PUT" && path === "/users/me") return this.restUpdateMe(body, userId);
    if (method === "GET" && path === "/users/search") return this.restSearchUsers(req.query, userId);
    const avatarMatch = /^\/users\/(\d+)\/avatar$/.exec(path);
    if (method === "GET" && avatarMatch) return this.restUserAvatar(Number(avatarMatch[1]!), userId);
    const blockMatch = /^\/users\/(\d+)\/block$/.exec(path);
    if (blockMatch) return this.restBlock(method, Number(blockMatch[1]!), userId);
    if (method === "GET" && path === "/friends") return this.restListFriends(req.query, userId);
    if (method === "GET" && path === "/friends/requests") return this.restListFriendRequests(req.query, userId);
    if (method === "POST" && path === "/friends/apply") return this.restApplyFriend(body, userId);
    const friendReqMatch = /^\/friends\/requests\/(\d+)\/(handle|cancel)$/.exec(path);
    if (method === "POST" && friendReqMatch) {
      return this.restHandleFriendRequest(Number(friendReqMatch[1]!), friendReqMatch[2]!, body, userId);
    }
    const friendMatch = /^\/friends\/(\d+)$/.exec(path);
    if (method === "DELETE" && friendMatch) return this.restDeleteFriend(Number(friendMatch[1]!), userId);
    if (method === "GET" && path === "/chat-files") return this.restListChatFiles(req.query, userId);
    if (method === "GET" && path === "/favorites") return this.restListFavorites(req.query, userId);
    if (method === "POST" && path === "/favorites") return this.restAddFavorite(body, userId);
    const favoriteMatch = /^\/favorites\/(\d+)$/.exec(path);
    if (method === "DELETE" && favoriteMatch) return this.restDeleteFavorite(Number(favoriteMatch[1]!), userId);
    if (path.startsWith("/groups")) return this.restGroups(req, userId);
    const presenceMatch = /^\/users\/(\d+)\/presence$/.exec(path);
    if (method === "GET" && presenceMatch) {
      const target = Number(presenceMatch[1]!);
      if (target !== userId) return envelopeOk({ userId: target, online: false, lastActiveAt: 0, hidden: true });
      return envelopeOk({ userId: target, online: this.isOnline(target), lastActiveAt: nowMs() });
    }
    return envelopeErr(10001, "未知接口");
  }

  private publicView(user: StoredUser): Json {
    return {
      userId: user.userId,
      account: `${user.account.slice(0, 1)}***${user.account.slice(-1)}`,
      nickname: user.nickname,
      avatarFileId: user.avatarFileId,
      signature: user.signature
    };
  }

  private friendViews(userId: number): Json[] {
    return this.friendPairs
      .filter((p) => p.userId === userId)
      .flatMap((p) => {
        const u = this.users.find((x) => x.userId === p.friendId);
        if (!u) return [];
        return [{
          ...this.publicView(u),
          alias: "",
          online: false,
          blockedByMe: this.blockedUsers.has(`${userId}:${p.friendId}`)
        }];
      });
  }

  private restUpdateMe(body: Json, userId: number): { status: number; body: string } {
    const user = this.users.find((u) => u.userId === userId);
    if (!user) return envelopeErr(30001, "用户不存在");
    if (typeof body.nickname === "string") user.nickname = body.nickname.trim();
    if (typeof body.signature === "string") user.signature = body.signature;
    if (typeof body.avatarFileId === "number") user.avatarFileId = body.avatarFileId;
    if (typeof body.gender === "number") user.gender = body.gender;
    return envelopeOk(this.publicView(user));
  }

  private restRegister(body: Json): { status: number; body: string } {
    const account = String(body.account ?? "").trim();
    const password = String(body.password ?? "");
    const nickname = String(body.nickname ?? "").trim();
    if (account.length < 6 || account.length > 32 || !/^[A-Za-z0-9_.%@-]+$/.test(account)) {
      return envelopeErr(10001, "账号需为 6-32 位字母数字");
    }
    if (password.length < 8 || password.length > 64) return envelopeErr(10001, "密码需为 8-64 位");
    if (nickname.length < 1 || nickname.length > 32) return envelopeErr(10001, "昵称需为 1-32 个字符");
    if (this.userByAccount(account)) return envelopeErr(30003, "账号已存在");
    const userId = Math.max(...this.users.map((u) => u.userId)) + 1;
    this.users.push({ userId, account, password, nickname, avatarFileId: 0, signature: "", gender: 0 });
    return envelopeOk({ userId });
  }

  private restUserAvatar(targetId: number, viewerId: number): { status: number; body: string } {
    const target = this.users.find((u) => u.userId === targetId);
    if (!target) return envelopeErr(30001, "用户不存在");
    if (targetId !== viewerId && !this.friendPairs.some((p) => p.userId === viewerId && p.friendId === targetId)) {
      return envelopeErr(30008, "无权限查看");
    }
    if (!target.avatarFileId) return envelopeOk({ fileId: 0, url: "", expiresAt: 0 });
    return envelopeOk({ fileId: target.avatarFileId, url: MOCK_IMAGE_URL, expiresAt: nowMs() + 300_000 });
  }

  private restSearchUsers(query: URLSearchParams, userId: number): { status: number; body: string } {
    const keyword = (query.get("keyword") ?? "").trim().toLowerCase();
    const items = this.users
      .filter((u) => u.userId !== userId && (u.account.toLowerCase().includes(keyword) || u.nickname.toLowerCase().includes(keyword)))
      .filter((u) => !this.blockedUsers.has(`${userId}:${u.userId}`) && !this.blockedUsers.has(`${u.userId}:${userId}`))
      .map((u) => this.publicView(u));
    return envelopeOk({ items });
  }

  private restBlock(method: string, targetId: number, userId: number): { status: number; body: string } {
    const key = `${userId}:${targetId}`;
    if (method === "POST") {
      this.blockedUsers.add(key);
      return envelopeOk({});
    }
    this.blockedUsers.delete(key);
    return envelopeOk({});
  }

  private restListFriends(query: URLSearchParams, userId: number): { status: number; body: string } {
    const page = Number(query.get("page") ?? 1);
    const size = Number(query.get("pageSize") ?? 50);
    const all = this.friendViews(userId);
    return envelopeOk({ items: all.slice((page - 1) * size, page * size), hasMore: page * size < all.length });
  }

  private requestViews(userId: number, incoming: boolean): Json[] {
    return this.friendRequests
      .filter((r) => (incoming ? r.toUserId === userId : r.fromUserId === userId))
      .map((r) => {
        const from = this.users.find((u) => u.userId === r.fromUserId);
        const to = this.users.find((u) => u.userId === r.toUserId);
        return {
          ...r,
          handledAt: 0,
          fromNickname: from?.nickname ?? "",
          fromAccount: from ? `${from.account[0]}***${from.account.at(-1)}` : "",
          toNickname: to?.nickname ?? "",
          toAccount: to ? `${to.account[0]}***${to.account.at(-1)}` : ""
        };
      })
      .sort((a, b) => (b.requestId as number) - (a.requestId as number));
  }

  private restListFriendRequests(query: URLSearchParams, userId: number): { status: number; body: string } {
    const incoming = (query.get("type") ?? "received") !== "sent";
    const all = this.requestViews(userId, incoming);
    return envelopeOk({ items: all, hasMore: false });
  }

  private restApplyFriend(body: Json, userId: number): { status: number; body: string } {
    const toUserId = Number(body.toUserId ?? 0);
    if (toUserId === userId) return envelopeErr(30005, "不能添加自己为好友");
    if (!this.users.some((u) => u.userId === toUserId)) return envelopeErr(30001, "用户不存在");
    if (this.friendPairs.some((p) => p.userId === userId && p.friendId === toUserId)) return envelopeErr(30006, "已是好友");
    const existing = this.friendRequests.find((r) => r.fromUserId === userId && r.toUserId === toUserId && r.status === 0);
    if (existing) return envelopeOk({ requestId: existing.requestId });
    const req = {
      requestId: ++this.friendSeq,
      fromUserId: userId,
      toUserId,
      message: String(body.message ?? ""),
      status: 0,
      createdAt: nowMs()
    };
    this.friendRequests.push(req);
    this.sendToUser(toUserId, {
      cmd: "friend.apply",
      ts: nowMs(),
      data: { requestId: req.requestId, fromUserId: userId, toUserId, message: req.message }
    });
    return envelopeOk({ requestId: req.requestId });
  }

  private restHandleFriendRequest(id: number, actionName: string, body: Json, userId: number): { status: number; body: string } {
    const req = this.friendRequests.find((r) => r.requestId === id);
    if (!req || req.status !== 0) return envelopeErr(30007, "好友申请不存在");
    if (actionName === "cancel") {
      if (req.fromUserId !== userId) return envelopeErr(30007, "好友申请不存在");
      req.status = 3;
      return envelopeOk({});
    }
    if (req.toUserId !== userId) return envelopeErr(30007, "好友申请不存在");
    const accept = body.action === "accept";
    req.status = accept ? 1 : 2;
    if (accept) {
      if (!this.friendPairs.some((p) => p.userId === req.fromUserId && p.friendId === req.toUserId)) {
        this.friendPairs.push({ userId: req.fromUserId, friendId: req.toUserId }, { userId: req.toUserId, friendId: req.fromUserId });
      }
    }
    this.sendToUser(req.fromUserId, {
      cmd: "friend.accept",
      ts: nowMs(),
      data: { requestId: id, fromUserId: req.fromUserId, toUserId: req.toUserId, result: accept ? "accept" : "reject" }
    });
    return envelopeOk({ requestId: id, status: req.status });
  }

  private restDeleteFriend(friendId: number, userId: number): { status: number; body: string } {
    for (let i = this.friendPairs.length - 1; i >= 0; i -= 1) {
      const p = this.friendPairs[i]!;
      if ((p.userId === userId && p.friendId === friendId) || (p.userId === friendId && p.friendId === userId)) {
        this.friendPairs.splice(i, 1);
      }
    }
    this.sendToUser(friendId, { cmd: "friend.delete", ts: nowMs(), data: { operatorId: userId, friendId } });
    return envelopeOk({});
  }

  private groupView(group: Record<string, unknown> & { groupId: number; ownerId: number; memberIds: number[] }, userId: number): Json {
    const myRole = group.ownerId === userId ? 1 : 3;
    return { ...group, myRole, memberCount: group.memberIds.length, muteUntil: 0, muteAll: Boolean(group.muteAll), status: 0, banReason: "", maxMember: 500 };
  }

  private findGroup(id: number) {
    return this.groups.find((g) => g.groupId === id);
  }

  private syncGroupConversation(group: { groupId: number; memberIds: number[]; conversationId?: unknown }): void {
    const conv = this.findConversation(Number(group.conversationId ?? 0));
    if (conv) conv.members = [...group.memberIds];
  }

  private memberView(groupId: number, userId: number): Json {
    const user = this.users.find((u) => u.userId === userId);
    const group = this.findGroup(groupId);
    return {
      groupId,
      userId,
      account: user?.account ?? `u${userId}`,
      nickname: user?.nickname ?? `用户${userId}`,
      avatarFileId: 0,
      role: group?.ownerId === userId ? 1 : 3,
      status: 0,
      muteUntil: this.groupMutes.get(`${groupId}:${userId}`) ?? 0,
      nicknameInGroup: "",
      joinedAt: nowMs()
    };
  }

  private restGroups(
    req: { method: string; path: string; query: URLSearchParams; body: Json },
    userId: number
  ): { status: number; body: string } {
    const { method, path, query, body } = req;
    if (method === "POST" && path === "/groups") {
      const id = ++this.groupSeq;
      const name = String(body.name ?? "").trim();
      if (!name) return envelopeErr(10001, "群名称不能为空");
      const memberIds = Array.isArray(body.memberIds) ? body.memberIds.map(Number).filter((x) => Number.isFinite(x) && x !== userId) : [];
      const convId = 200 + id;
      const group = {
        groupId: id,
        groupNo: `G${1000 + id}`,
        conversationId: convId,
        name,
        avatarFileId: 0,
        ownerId: userId,
        memberIds: [userId, ...memberIds],
        createdAt: nowMs()
      };
      this.groups.push(group);
      this.conversations.push({
        id: convId,
        type: 2,
        members: group.memberIds,
        lastSeq: 0,
        pinned: false,
        pinnedAt: 0,
        messages: [],
        memberReadSeq: {}
      });
      return envelopeOk({ group: this.groupView(group, userId) });
    }
    if (method === "GET" && path === "/groups/mine") {
      const type = query.get("type") === "joined" ? "joined" : "created";
      const items = this.groups
        .filter((g) => (type === "created" ? g.ownerId === userId : g.ownerId !== userId && g.memberIds.includes(userId)))
        .map((g) => this.groupView(g, userId));
      return envelopeOk({ items, hasMore: false });
    }
    if (method === "GET" && path === "/groups/search") {
      const keyword = query.get("keyword") ?? "";
      const items = this.groups
        .filter((g) => String(g.name).includes(keyword) || String(g.groupNo).includes(keyword))
        .map((g) => this.groupView(g, userId));
      return envelopeOk({ items });
    }
    if (method === "GET" && path === "/groups/join-requests") {
      const incoming = (query.get("type") ?? "received") !== "sent";
      const items = this.joinRequests
        .filter((r) => {
          const g = this.findGroup(r.groupId);
          if (incoming) return Boolean(g && g.ownerId === userId && r.status === 0);
          return r.userId === userId;
        })
        .map((r) => {
          const g = this.findGroup(r.groupId);
          const u = this.users.find((x) => x.userId === r.userId);
          return {
            ...r,
            groupName: g?.name ?? "",
            nickname: u?.nickname ?? "",
            account: u?.account ?? "",
            inviterId: 0,
            handledAt: 0
          };
        });
      return envelopeOk({ items, hasMore: false });
    }
    const handleJoin = /^\/groups\/join-requests\/(\d+)\/handle$/.exec(path);
    if (method === "POST" && handleJoin) {
      const r = this.joinRequests.find((x) => x.requestId === Number(handleJoin[1]));
      if (!r) return envelopeErr(50010, "入群申请不存在");
      r.status = body.action === "accept" ? 1 : 2;
      if (r.status === 1) {
        const g = this.findGroup(r.groupId);
        if (g && !g.memberIds.includes(r.userId)) {
          g.memberIds.push(r.userId);
          this.syncGroupConversation(g);
        }
      }
      return envelopeOk({ requestId: r.requestId, status: r.status });
    }
    const base = /^\/groups\/(\d+)(\/.*)?$/.exec(path);
    if (!base) return envelopeErr(10001, "未知接口");
    const group = this.findGroup(Number(base[1]));
    if (!group) return envelopeErr(50001, "群组不存在");
    const tail = base[2] ?? "";
    const isOwner = group.ownerId === userId;
    const isMember = group.memberIds.includes(userId);
    if (method === "GET" && tail === "") return envelopeOk({ group: this.groupView(group, userId) });
    if (method === "GET" && tail === "/avatar") {
      if (!isMember) return envelopeErr(50002, "非群成员");
      const avatarFileId = Number(group.avatarFileId ?? 0);
      if (!avatarFileId) return envelopeOk({ fileId: 0, url: "", expiresAt: 0 });
      return envelopeOk({ fileId: avatarFileId, url: MOCK_IMAGE_URL, expiresAt: nowMs() + 300_000 });
    }
    if (method === "PUT" && tail === "") {
      if (!isOwner) return envelopeErr(50004, "无操作权限");
      if (typeof body.name === "string") group.name = body.name.trim();
      if (typeof body.avatarFileId === "number") group.avatarFileId = body.avatarFileId;
      return envelopeOk({ group: this.groupView(group, userId) });
    }
    if (method === "DELETE" && tail === "") {
      if (!isOwner) return envelopeErr(50004, "无操作权限");
      const idx = this.groups.indexOf(group);
      if (idx >= 0) this.groups.splice(idx, 1);
      const convIdx = this.conversations.findIndex((c) => c.id === Number(group.conversationId));
      if (convIdx >= 0) this.conversations.splice(convIdx, 1);
      return envelopeOk({});
    }
    if (path.endsWith("/members") && method === "GET") {
      if (!isMember) return envelopeErr(50002, "非群成员");
      const keyword = (query.get("keyword") ?? "").trim();
      let items = group.memberIds.map((id) => this.memberView(group.groupId, id));
      if (keyword) items = items.filter((m) => String(m.nickname).includes(keyword) || String(m.account).includes(keyword));
      return envelopeOk({ items, hasMore: false });
    }
    if (path.endsWith("/members") && method === "POST") {
      if (!isMember) return envelopeErr(50002, "非群成员");
      const ids = Array.isArray(body.userIds) ? body.userIds.map(Number) : [];
      let added = 0;
      for (const id of ids) {
        if (Number.isFinite(id) && !group.memberIds.includes(id)) {
          group.memberIds.push(id);
          added += 1;
        }
      }
      this.syncGroupConversation(group);
      return envelopeOk({ added });
    }
    if (method === "POST" && tail === "/leave") {
      if (isOwner) return envelopeErr(50008, "群主不能退群");
      const i = group.memberIds.indexOf(userId);
      if (i >= 0) group.memberIds.splice(i, 1);
      this.syncGroupConversation(group);
      return envelopeOk({});
    }
    if (method === "PUT" && tail === "/mute-all") {
      if (!isOwner) return envelopeErr(50004, "无操作权限");
      group.muteAll = Boolean(body.enabled);
      return envelopeOk({});
    }
    if (path.endsWith("/notices") && method === "GET") {
      if (!isMember) return envelopeErr(50002, "非群成员");
      return envelopeOk({ items: this.groupNotices.filter((n) => n.groupId === group.groupId), hasMore: false });
    }
    if (path.endsWith("/notices") && method === "POST") {
      if (!isOwner) return envelopeErr(50004, "无操作权限");
      const content = String(body.content ?? "").trim();
      if (!content) return envelopeErr(10001, "公告不能为空");
      if (this.groupNotices.filter((n) => n.groupId === group.groupId).length >= 2) {
        return envelopeErr(50011, "群公告最多保留 2 条，请编辑或删除旧公告");
      }
      const notice = { noticeId: ++this.noticeSeq, groupId: group.groupId, publisherId: userId, content, createdAt: nowMs() };
      this.groupNotices.unshift(notice);
      return envelopeOk({ notice });
    }
    const noticeMatch = /^\/groups\/\d+\/notices\/(\d+)$/.exec(path);
    if (noticeMatch) {
      if (!isOwner) return envelopeErr(50004, "无操作权限");
      const noticeId = Number(noticeMatch[1]);
      const index = this.groupNotices.findIndex((n) => n.noticeId === noticeId && n.groupId === group.groupId);
      if (index < 0) return envelopeErr(50012, "群公告不存在或已删除");
      if (method === "PUT") {
        const content = String(body.content ?? "").trim();
        if (!content) return envelopeErr(10001, "公告不能为空");
        this.groupNotices[index]!.content = content;
        return envelopeOk({ notice: this.groupNotices[index] });
      }
      if (method === "DELETE") {
        this.groupNotices.splice(index, 1);
        return envelopeOk({});
      }
    }
    if (path.endsWith("/join-requests") && method === "POST") {
      const existing = this.joinRequests.find((r) => r.groupId === group.groupId && r.userId === userId && r.status === 0);
      if (existing) return envelopeOk({ requestId: existing.requestId });
      if (group.memberIds.includes(userId)) return envelopeErr(10001, "已是群成员");
      const row = { requestId: ++this.joinSeq, groupId: group.groupId, userId, message: String(body.message ?? ""), status: 0, createdAt: nowMs() };
      this.joinRequests.push(row);
      return envelopeOk({ requestId: row.requestId });
    }
    const memberMatch = /^\/groups\/\d+\/members\/(\d+)(?:\/(role|mute))?$/.exec(path);
    if (memberMatch) {
      if (!isOwner) return envelopeErr(50004, "无操作权限");
      const targetId = Number(memberMatch[1]);
      if (targetId === group.ownerId) return envelopeErr(50009, "不能操作群主");
      const action = memberMatch[2];
      if (method === "DELETE" && !action) {
        const i = group.memberIds.indexOf(targetId);
        if (i >= 0) group.memberIds.splice(i, 1);
        this.syncGroupConversation(group);
        return envelopeOk({});
      }
      if (method === "PUT" && action === "mute") {
        const key = `${group.groupId}:${targetId}`;
        if (body.muted) {
          const minutes = Number(body.minutes ?? 0);
          if (!Number.isFinite(minutes) || minutes <= 0) return envelopeErr(10001, "禁言时长无效");
          this.groupMutes.set(key, nowMs() + minutes * 60_000);
        } else {
          this.groupMutes.delete(key);
        }
        return envelopeOk({});
      }
      return envelopeOk({});
    }
    return envelopeErr(10001, "未知接口");
  }

  private restLogin(body: Json, route: Route): { status: number; body: string } {
    // register is public; login also public below
    const deviceId = typeof body.deviceId === "string" ? body.deviceId : "";
    const headerDevice = route.request().headers()["x-device-id"] ?? "";
    if (!deviceId || deviceId !== headerDevice) return envelopeErr(10001, "设备标识不一致");
    const user = this.userByAccount(String(body.account ?? ""));
    if (!user || user.password !== String(body.password ?? "")) return envelopeErr(30002, "账号或密码错误");
    const deviceKey = `${user.userId}:${deviceId}`;
    if (this.activeDeviceSessions.has(deviceKey)) {
      return envelopeErr(30009, "该账号已在本设备登录，请先退出登录");
    }
    this.activeDeviceSessions.add(deviceKey);
    const tokens = this.nextTokens(user.userId, deviceId);
    return envelopeOk({ ...tokens, user: this.publicUser(user.userId) });
  }

  private restRefresh(body: Json): { status: number; body: string } {
    this.refreshCalls += 1;
    if (this.rejectRefresh) return envelopeErr(20002, "会话已失效");
    const refreshToken = String(body.refreshToken ?? "");
    const deviceId = String(body.deviceId ?? "");
    const record = this.refreshTokens.get(refreshToken);
    if (!record || record.deviceId !== deviceId) return envelopeErr(20002, "会话已失效");
    for (const [token, rec] of this.accessTokens) {
      if (rec.userId === record.userId) this.accessTokens.delete(token);
    }
    this.refreshTokens.delete(refreshToken);
    return envelopeOk(this.nextTokens(record.userId, deviceId));
  }

  private restLogout(body: Json, route: Route): { status: number; body: string } {
    void body;
    const userId = this.authUser(route);
    if (userId !== undefined) {
      const deviceIds = new Set<string>();
      for (const [token, rec] of this.accessTokens) {
        if (rec.userId === userId) {
          deviceIds.add(rec.deviceId);
          this.accessTokens.delete(token);
        }
      }
      if (deviceIds.size === 0 && typeof body.deviceId === "string" && body.deviceId) {
        deviceIds.add(body.deviceId);
      }
      for (const deviceId of deviceIds) this.activeDeviceSessions.delete(`${userId}:${deviceId}`);
    }
    return envelopeOk({});
  }

  private restWsTicket(userId: number): { status: number; body: string } {
    if (this.blockedTicketUsers.has(userId)) return envelopeErr(80001, "服务暂不可用");
    this.ticketRequests[userId] = (this.ticketRequests[userId] ?? 0) + 1;
    const ticket = `ticket-${++this.ticketSeq}`;
    this.tickets.set(ticket, userId);
    return envelopeOk({ ticket, expiresIn: 60 });
  }

  private restCreateSingle(body: Json, userId: number): { status: number; body: string } {
    const peerId = Number(body.peerUserId ?? 0);
    if (peerId === userId) return envelopeErr(10001, "不能与自己创建会话");
    if (!this.users.some((u) => u.userId === peerId)) return envelopeErr(30001, "用户不存在");
    const existing = this.conversations.find(
      (c) => c.type === 1 && c.members.includes(userId) && c.members.includes(peerId)
    );
    if (existing) return envelopeOk({ conversationId: existing.id });
    const conv: StoredConversation = {
      id: ++this.convSeq,
      type: 1,
      members: [userId, peerId],
      lastSeq: 0,
      pinned: false,
      pinnedAt: 0,
      messages: [],
      memberReadSeq: {}
    };
    this.conversations.push(conv);
    return envelopeOk({ conversationId: conv.id });
  }

  /** 聊天文件：仅图片/文件/语音/视频，按消息 id 倒序分页。 */
  private restListChatFiles(query: URLSearchParams, userId: number): { status: number; body: string } {
    const conversationId = Number(query.get("conversationId") ?? 0) || 0;
    const keyword = (query.get("keyword") ?? "").trim().toLowerCase();
    const beforeId = Number(query.get("beforeId") ?? 0) || 0;
    const limitRaw = Number(query.get("limit") ?? 0);
    const limit = Number.isFinite(limitRaw) && limitRaw > 0 ? Math.min(limitRaw, 50) : DEFAULT_PAGE_SIZE;
    if (conversationId > 0) {
      const conv = this.findConversation(conversationId);
      if (!conv || !this.isMember(conv, userId)) return envelopeErr(40002, "你不在该会话中");
    }
    const rows = this.conversations
      .filter((c) => this.isMember(c, userId) && (conversationId === 0 || c.id === conversationId))
      .flatMap((c) => c.messages)
      .filter((m) => [2, 3, 4, 5].includes(m.msgType) && m.status !== 1)
      .filter((m) => beforeId === 0 || m.id < beforeId)
      .filter((m) => {
        if (!keyword) return true;
        const content = isRecord(m.content) ? m.content : {};
        return String(content.name ?? "").toLowerCase().includes(keyword);
      })
      .sort((a, b) => b.id - a.id);
    const slice = rows.slice(0, limit);
    const items = slice.map((m) => ({
      messageId: m.id,
      conversationId: m.conversationId,
      senderId: m.senderId,
      msgType: m.msgType,
      content: m.content,
      createdAt: m.createdAt
    }));
    return envelopeOk({
      items,
      hasMore: rows.length > slice.length,
      nextCursor: slice.length > 0 ? slice[slice.length - 1]!.id : 0
    });
  }

  /** 收藏列表：按 favoriteId 倒序，cursor 为上一页最后一条 id。 */
  private restListFavorites(query: URLSearchParams, userId: number): { status: number; body: string } {
    const cursor = Number(query.get("cursor") ?? 0) || 0;
    const limitRaw = Number(query.get("limit") ?? 0);
    const limit = Number.isFinite(limitRaw) && limitRaw > 0 ? Math.min(limitRaw, 50) : DEFAULT_PAGE_SIZE;
    const rows = this.favorites
      .filter((f) => f.userId === userId && (cursor === 0 || f.favoriteId < cursor))
      .sort((a, b) => b.favoriteId - a.favoriteId);
    const slice = rows.slice(0, limit);
    const items = slice.map((f) => ({
      favoriteId: f.favoriteId,
      messageId: f.messageId,
      conversationId: f.conversationId,
      senderId: f.senderId,
      msgType: f.msgType,
      content: f.content,
      createdAt: f.createdAt
    }));
    return envelopeOk({
      items,
      hasMore: rows.length > slice.length,
      nextCursor: slice.length > 0 ? slice[slice.length - 1]!.favoriteId : 0
    });
  }

  /** 收藏消息（幂等）：快照写入收藏表，重复收藏返回同一条记录。 */
  private restAddFavorite(body: Json, userId: number): { status: number; body: string } {
    const messageId = Number(body.messageId ?? 0);
    if (!Number.isFinite(messageId) || messageId <= 0) return envelopeErr(10001, "收藏参数无效");
    const found = this.findMessage(messageId);
    if (!found) return envelopeErr(40003, "消息不存在");
    if (!this.isMember(found.conv, userId)) return envelopeErr(40002, "你不在该会话中");
    const existing = this.favorites.find((f) => f.userId === userId && f.messageId === messageId);
    if (existing) return envelopeOk({ favorite: existing });
    const favorite: StoredFavorite = {
      favoriteId: ++this.favoriteSeq,
      userId,
      messageId,
      conversationId: found.conv.id,
      senderId: found.message.senderId,
      msgType: found.message.msgType,
      content: found.message.content,
      createdAt: nowMs()
    };
    this.favorites.push(favorite);
    return envelopeOk({ favorite });
  }

  private restDeleteFavorite(favoriteId: number, userId: number): { status: number; body: string } {
    const index = this.favorites.findIndex((f) => f.favoriteId === favoriteId && f.userId === userId);
    if (index < 0) return envelopeErr(40006, "收藏不存在");
    this.favorites.splice(index, 1);
    return envelopeOk({ favoriteId });
  }

  private restListConversations(userId: number): { status: number; body: string } {
    const items = this.conversations.filter((c) => this.isMember(c, userId)).map((c) => this.conversationDto(c, userId));
    return envelopeOk({ items, hasMore: false, nextCursor: "" });
  }

  private restSync(body: Json, userId: number): { status: number; body: string } {
    const items = Array.isArray(body.items) ? body.items : [];
    const results: unknown[] = [];
    for (const rawItem of items) {
      if (!isRecord(rawItem)) continue;
      const conv = this.findConversation(Number(rawItem.conversationId ?? 0));
      if (!conv || !this.isMember(conv, userId)) continue;
      const afterSeq = Number(rawItem.afterSeq ?? 0);
      const limit = Number(rawItem.limit ?? runtime.conv.syncMaxPerConv);
      const filtered = conv.messages.filter((m) => m.seq > afterSeq).sort((a, b) => a.seq - b.seq);
      const chunk = filtered.slice(0, limit);
      results.push({
        conversationId: conv.id,
        lastSeq: chunk.length > 0 ? chunk[chunk.length - 1]!.seq : afterSeq,
        messages: chunk.map((m) => this.messageDto(m)),
        hasMore: filtered.length > chunk.length
      });
    }
    return envelopeOk({ items: results });
  }

  private restConversationRoute(
    req: { method: string; query: URLSearchParams; body: Json },
    conversationId: number,
    tail: string | undefined,
    userId: number
  ): { status: number; body: string } {
    const conv = this.findConversation(conversationId);
    if (!conv) return envelopeErr(40001, "会话不存在");
    if (!this.isMember(conv, userId)) return envelopeErr(40002, "你不在该会话中");
    if (req.method === "GET" && tail === "messages") return this.restListMessages(conv, req.query);
    if (req.method === "POST" && tail === "messages") return this.restSendMessage(conv, req.body, userId);
    if (req.method === "POST" && tail === "read") return this.restRead(conv, req.body, userId);
    if (req.method === "PUT" && tail === "pin") return this.restPin(conv, req.body);
    return envelopeErr(10001, "未知接口");
  }

  private restListMessages(conv: StoredConversation, query: URLSearchParams): { status: number; body: string } {
    const beforeRaw = query.get("beforeSeq");
    const beforeSeq = beforeRaw !== null && beforeRaw.length > 0 ? Number(beforeRaw) : undefined;
    const limitRaw = query.get("limit");
    const limit = limitRaw ? Number(limitRaw) : DEFAULT_PAGE_SIZE;
    const filtered = conv.messages
      .filter((m) => beforeSeq === undefined || m.seq < beforeSeq)
      .sort((a, b) => a.seq - b.seq);
    const slice = filtered.slice(-limit);
    const items = slice.reverse().map((m) => this.messageDto(m));
    const hasMore = filtered.length > slice.length;
    const oldest = slice.length > 0 ? slice[slice.length - 1]!.seq : undefined;
    return envelopeOk({ items, hasMore, ...(oldest === undefined ? {} : { nextCursor: oldest }) });
  }

  private restSendMessage(conv: StoredConversation, body: Json, userId: number): { status: number; body: string } {
    const message = this.findOrCreateMessage(conv, userId, body);
    this.publishMessage(conv, message);
    return envelopeOk(this.messageDto(message));
  }

  private restRead(conv: StoredConversation, body: Json, userId: number): { status: number; body: string } {
    const readSeq = Number(body.readSeq ?? 0);
    conv.memberReadSeq[userId] = readSeq;
    const payload = { conversationId: conv.id, userId, readSeq };
    for (const memberId of conv.members) {
      this.sendToUser(memberId, { cmd: "msg.read", ts: nowMs(), data: payload });
    }
    return envelopeOk({ readSeq });
  }

  private restPin(conv: StoredConversation, body: Json): { status: number; body: string } {
    const pinned = Boolean(body.pinned);
    conv.pinned = pinned;
    conv.pinnedAt = pinned ? nowMs() : 0;
    const payload = { conversationId: conv.id, pinned: conv.pinned, pinnedAt: conv.pinnedAt };
    for (const memberId of conv.members) {
      this.sendToUser(memberId, {
        cmd: "conv.update",
        ts: nowMs(),
        data: { conversation: this.conversationDto(conv, memberId) }
      });
    }
    return envelopeOk(payload);
  }

  private restMessageRoute(
    method: string,
    messageId: number,
    action: string,
    userId: number,
    body: Json
  ): { status: number; body: string } {
    const found = this.findMessage(messageId);
    if (!found) return envelopeErr(40003, "消息不存在");
    if (!this.isMember(found.conv, userId)) return envelopeErr(40002, "你不在该会话中");
    if (method === "GET" && !action) return envelopeOk(this.messageDto(found.message));
    if (method === "POST" && action === "recall") {
      if (this.recallExpiredIds.has(messageId)) return envelopeErr(40004, "超过24小时不可撤回");
      found.message.status = 1;
      const payload = { conversationId: found.conv.id, messageId, operatorId: userId, recalledAt: nowMs() };
      for (const memberId of found.conv.members) {
        this.sendToUser(memberId, { cmd: "msg.recall", ts: nowMs(), data: payload });
      }
      this.broadcastConvUpdate(found.conv);
      return envelopeOk({ messageId, recalledAt: payload.recalledAt });
    }
    if (method === "POST" && action === "edit") {
      const result = this.applyMockEdit(found.conv, found.message, userId, body.content);
      if (result.error) return envelopeErr(result.error.code, result.error.message);
      for (const memberId of found.conv.members) {
        if (memberId === userId) continue;
        this.sendToUser(memberId, { cmd: "msg.edit", ts: nowMs(), data: result.payload });
      }
      this.broadcastConvUpdate(found.conv);
      return envelopeOk(this.messageDto(found.message));
    }
    if (method === "POST" && action === "forward") {
      const source = found.message;
      if (source.status !== 0 || source.msgType < 1 || source.msgType > 5) {
        return envelopeErr(10001, "该消息不支持转发");
      }
      const targetId = Number(body.conversationId ?? 0);
      const target = this.findConversation(targetId);
      if (!target) return envelopeErr(10001, "目标会话无效");
      if (!this.isMember(target, userId)) return envelopeErr(40002, "你不在目标会话中");
      const clientMsgId = typeof body.clientMsgId === "string" ? body.clientMsgId.trim() : "";
      if (!clientMsgId || clientMsgId.length > 64) return envelopeErr(10001, "clientMsgId 缺失或超长");
      const content: Json = JSON.parse(JSON.stringify(source.content ?? {}));
      const message = this.findOrCreateMessage(target, userId, {
        clientMsgId,
        msgType: source.msgType,
        content,
        replyToId: 0
      });
      this.publishMessage(target, message);
      return envelopeOk(this.messageDto(message));
    }
    return envelopeErr(10001, "未知接口");
  }
}

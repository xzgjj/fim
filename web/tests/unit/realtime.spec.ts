import { runtime } from "@/config/runtime";
import { Cmd } from "@/realtime/frames";
import { AckTimeoutError, DisconnectedError, RealtimeRequestError } from "@/realtime/RealtimeClient";
import { flushTimers, frame, lastFrame, makeClient } from "./helpers";

describe("RealtimeClient connection lifecycle", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it("requests a fresh ticket on each connect and wires open callbacks", async () => {
    const fx = makeClient();
    const connecting = fx.client.connect();
    await flushTimers();
    await connecting;
    expect(fx.ticket).toHaveBeenCalledTimes(1);
    expect(fx.client.state).toBe("connecting");
    fx.socket().open();
    expect(fx.client.state).toBe("open");
    expect(fx.onOpen).toHaveBeenCalledTimes(1);
    expect(fx.onState).toHaveBeenLastCalledWith("open");
    fx.socket().serverClose();
    expect(fx.client.state).toBe("reconnecting");
    await vi.advanceTimersByTimeAsync(runtime.ws.reconnectBase);
    await flushTimers();
    expect(fx.ticket).toHaveBeenCalledTimes(2);
    fx.socket().open();
    expect(fx.client.state).toBe("open");
  });

  it("sends heartbeat pings and accepts pong without changing state", async () => {
    const fx = makeClient();
    void fx.client.connect();
    await flushTimers();
    const socket = fx.socket();
    socket.open();
    await vi.advanceTimersByTimeAsync(runtime.ws.heartbeatInterval);
    expect(lastFrame(socket).cmd).toBe(Cmd.ping);
    socket.serverSend({ cmd: Cmd.pong, ts: 1, data: { serverTs: 2 } });
    expect(fx.client.state).toBe("open");
    expect(fx.onFrame).toHaveBeenCalledWith(expect.objectContaining({ cmd: Cmd.pong }));
  });

  it("reconnects with exponential backoff plus jitter capped at reconnectMax", async () => {
    const fx = makeClient({ random: () => 0.5 });
    void fx.client.connect();
    await flushTimers();
    const delays: number[] = [];
    for (let attempt = 0; attempt < 7; attempt += 1) {
      const socket = fx.socket();
      socket.serverClose();
      const base = Math.min(runtime.ws.reconnectBase * 2 ** attempt, runtime.ws.reconnectMax);
      const delay = base + 0.5 * runtime.ws.reconnectJitter;
      delays.push(delay);
      const callsBefore = fx.ticket.mock.calls.length;
      await vi.advanceTimersByTimeAsync(delay - 0.01);
      expect(fx.ticket).toHaveBeenCalledTimes(callsBefore);
      await vi.advanceTimersByTimeAsync(0.01);
      await flushTimers();
      expect(fx.ticket).toHaveBeenCalledTimes(callsBefore + 1);
      expect(fx.sockets).toHaveLength(attempt + 2);
      // Leave the new socket unopened so the next close keeps the attempt counter growing.
    }
    expect(delays[delays.length - 1]).toBe(runtime.ws.reconnectMax + 0.5 * runtime.ws.reconnectJitter);
  });

  it("honours server.reconnect delay and refetches a ticket", async () => {
    const fx = makeClient();
    void fx.client.connect();
    await flushTimers();
    const socket = fx.socket();
    socket.open();
    const afterMs = runtime.ws.reconnectBase;
    socket.serverSend({ cmd: Cmd.serverReconnect, ts: 1, data: { afterMs } });
    expect(fx.client.state).toBe("reconnecting");
    expect(socket.closed).toBe(true);
    await vi.advanceTimersByTimeAsync(afterMs - 1);
    expect(fx.ticket).toHaveBeenCalledTimes(1);
    await vi.advanceTimersByTimeAsync(1);
    await flushTimers();
    expect(fx.ticket).toHaveBeenCalledTimes(2);
    expect(fx.sockets).toHaveLength(2);
  });

  it("never reconnects after kick and clears pending requests", async () => {
    const fx = makeClient();
    void fx.client.connect();
    await flushTimers();
    const socket = fx.socket();
    socket.open();
    const pending = fx.client.request(Cmd.msgSend, { clientMsgId: "c1" });
    socket.serverSend({ cmd: Cmd.kick, ts: 1, data: { reason: "banned", message: "账号已被封禁" } });
    await expect(pending).rejects.toBeInstanceOf(Error);
    expect(fx.client.kicked).toBe(true);
    expect(fx.client.state).toBe("kicked");
    expect(fx.onKicked).toHaveBeenCalledWith("banned", "账号已被封禁");
    await vi.advanceTimersByTimeAsync(runtime.ws.reconnectMax * 4);
    await flushTimers();
    expect(fx.ticket).toHaveBeenCalledTimes(1);
    expect(fx.sockets).toHaveLength(1);
  });

  it("disconnects without auto reconnect after manual disconnect", async () => {
    const fx = makeClient();
    void fx.client.connect();
    await flushTimers();
    const socket = fx.socket();
    socket.open();
    const pending = fx.client.request(Cmd.msgSend, { clientMsgId: "c1" });
    fx.client.disconnect();
    await expect(pending).rejects.toBeInstanceOf(DisconnectedError);
    expect(fx.client.state).toBe("closed");
    expect(socket.closed).toBe(true);
    await vi.advanceTimersByTimeAsync(runtime.ws.reconnectMax * 4);
    expect(fx.ticket).toHaveBeenCalledTimes(1);
  });

  it("drops malformed frames without crashing", async () => {
    const fx = makeClient();
    void fx.client.connect();
    await flushTimers();
    const socket = fx.socket();
    socket.open();
    socket.serverSend("{");
    socket.serverSend({ cmd: "msg.ack", ts: 1, reqId: "unknown" });
    expect(fx.client.state).toBe("open");
    expect(fx.onFrame).not.toHaveBeenCalled();
  });
});

describe("RealtimeClient token refresh", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it("uses single-flight refresh for concurrent auth.expired and reconnects", async () => {
    let resolveRefresh!: (value: boolean) => void;
    const refresh = vi.fn(() => new Promise<boolean>((resolve) => (resolveRefresh = resolve)));
    const fx = makeClient({ refresh });
    void fx.client.connect();
    await flushTimers();
    const socket = fx.socket();
    socket.open();
    socket.serverSend({ cmd: Cmd.authExpired, ts: 1, data: { reason: "expired" } });
    socket.serverSend({ cmd: Cmd.authExpired, ts: 2, data: { reason: "expired" } });
    expect(refresh).toHaveBeenCalledTimes(1);
    resolveRefresh(true);
    await flushTimers();
    await flushTimers();
    expect(fx.ticket).toHaveBeenCalledTimes(2);
    expect(fx.sockets).toHaveLength(2);
    expect(fx.client.state).toBe("connecting");
    fx.socket().open();
    expect(fx.client.state).toBe("open");
  });

  it("logs out and stops reconnecting when refresh fails", async () => {
    const fx = makeClient({ refresh: vi.fn(async () => false) });
    void fx.client.connect();
    await flushTimers();
    const socket = fx.socket();
    socket.open();
    socket.serverSend({ cmd: Cmd.authExpired, ts: 1, data: {} });
    await flushTimers();
    expect(fx.onAuthLost).toHaveBeenCalledTimes(1);
    expect(fx.client.state).toBe("closed");
    await vi.advanceTimersByTimeAsync(runtime.ws.reconnectMax * 4);
    expect(fx.ticket).toHaveBeenCalledTimes(1);
  });
});

describe("RealtimeClient ACK reliability", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  async function openClient() {
    const fx = makeClient();
    void fx.client.connect();
    await flushTimers();
    const socket = fx.socket();
    socket.open();
    return { fx, socket };
  }

  it("resolves msg.send on matching msg.ack and ignores unrelated response frames", async () => {
    const { fx, socket } = await openClient();
    const pending = fx.client.request(Cmd.msgSend, { clientMsgId: "c1", conversationId: 1, msgType: 1, content: { text: "hi" } });
    const sent = lastFrame(socket);
    expect(sent.cmd).toBe(Cmd.msgSend);
    expect(sent.data?.clientMsgId).toBe("c1");
    socket.serverSend(frame(sent.reqId!, Cmd.msgPush, { message: { id: 1 } }));
    await flushTimers();
    expect(fx.onFrame).toHaveBeenCalledWith(expect.objectContaining({ cmd: Cmd.msgPush }));
    socket.serverSend(frame(sent.reqId!, Cmd.msgAck, { messageId: 9, seq: 2, clientMsgId: "c1", createdAt: 1 }));
    await expect(pending).resolves.toMatchObject({ cmd: Cmd.msgAck });
  });

  it("resends the identical frame on ACK timeout and rejects after retry limit", async () => {
    const { fx, socket } = await openClient();
    const pending = fx.client.request(Cmd.msgSend, { clientMsgId: "c1", conversationId: 1, msgType: 1, content: { text: "hi" } });
    const rejection = expect(pending).rejects.toBeInstanceOf(AckTimeoutError);
    const firstRaw = socket.sent[0];
    expect(socket.sent).toHaveLength(1);
    for (let i = 1; i <= runtime.ws.ackRetryMax; i += 1) {
      await vi.advanceTimersByTimeAsync(runtime.ws.ackTimeout);
      expect(socket.sent).toHaveLength(i + 1);
      expect(socket.sent[i]).toBe(firstRaw);
    }
    await vi.advanceTimersByTimeAsync(runtime.ws.ackTimeout);
    await rejection;
    expect(socket.sent).toHaveLength(runtime.ws.ackRetryMax + 1);
  });

  it("accepts a late ACK after one retry", async () => {
    const { fx, socket } = await openClient();
    const pending = fx.client.request(Cmd.msgSend, { clientMsgId: "c1" });
    await vi.advanceTimersByTimeAsync(runtime.ws.ackTimeout);
    expect(socket.sent).toHaveLength(2);
    const sent = lastFrame(socket);
    socket.serverSend(frame(sent.reqId!, Cmd.msgAck, { messageId: 3, seq: 1, clientMsgId: "c1" }));
    await expect(pending).resolves.toMatchObject({ cmd: Cmd.msgAck });
  });

  it("rejects pending request with business error code", async () => {
    const { fx, socket } = await openClient();
    const pending = fx.client.request(Cmd.msgSend, { clientMsgId: "c1" });
    const sent = lastFrame(socket);
    socket.serverSend(frame(sent.reqId!, Cmd.error, { code: 90001, message: "too many" }));
    await expect(pending).rejects.toMatchObject({ name: "RealtimeRequestError", message: "操作过于频繁" });
    await expect(pending).rejects.toBeInstanceOf(RealtimeRequestError);
    expect(fx.onFrame).toHaveBeenCalledWith(expect.objectContaining({ cmd: Cmd.error }));
  });

  it("resolves recall, read and pin on their distinct response commands", async () => {
    const { fx, socket } = await openClient();
    const recall = fx.client.request(Cmd.msgRecall, { messageId: 1 });
    const read = fx.client.request(Cmd.msgRead, { conversationId: 1, readSeq: 2 });
    const pin = fx.client.request(Cmd.convPin, { conversationId: 1, pinned: true });
    const frames = socket.sent.map((raw) => JSON.parse(raw) as { cmd: string; reqId: string });
    socket.serverSend(frame(frames[0]!.reqId, Cmd.msgRecall, { messageId: 1 }));
    socket.serverSend(frame(frames[1]!.reqId, Cmd.msgRead, { readSeq: 2 }));
    socket.serverSend(frame(frames[2]!.reqId, Cmd.convUpdate, { conversation: { id: 1, pinned: true } }));
    await expect(recall).resolves.toMatchObject({ cmd: Cmd.msgRecall });
    await expect(read).resolves.toMatchObject({ cmd: Cmd.msgRead });
    await expect(pin).resolves.toMatchObject({ cmd: Cmd.convUpdate });
  });

  it("sends fire-and-forget frames such as msg.sync", async () => {
    const { fx, socket } = await openClient();
    fx.client.send(Cmd.msgSync, { conversationId: 1, afterSeq: 2, limit: runtime.conv.syncMaxPerConv });
    const sent = lastFrame(socket);
    expect(sent.cmd).toBe(Cmd.msgSync);
    expect(sent.data).toEqual({ conversationId: 1, afterSeq: 2, limit: runtime.conv.syncMaxPerConv });
  });
});
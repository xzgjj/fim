import type { RealtimeClient, RealtimeDeps, SocketLike } from "@/realtime/RealtimeClient";
import { RealtimeClient as Client } from "@/realtime/RealtimeClient";

export class MockSocket implements SocketLike {
  readyState = 0;
  sent: string[] = [];
  closed = false;
  private listeners = new Map<string, Array<(event: unknown) => void>>();

  send(data: string): void {
    if (this.readyState !== 1) throw new Error("socket not open");
    this.sent.push(data);
  }

  close(): void {
    this.closed = true;
    this.readyState = 3;
    this.emit("close", {});
  }

  addEventListener(type: "open" | "close" | "message", listener: (event: unknown) => void): void {
    const list = this.listeners.get(type) ?? [];
    list.push(listener);
    this.listeners.set(type, list);
  }

  private emit(type: string, event: unknown): void {
    for (const listener of this.listeners.get(type) ?? []) listener(event);
  }

  open(): void {
    this.readyState = 1;
    this.emit("open", {});
  }

  serverSend(frame: unknown): void {
    this.emit("message", { data: typeof frame === "string" ? frame : JSON.stringify(frame) });
  }

  serverClose(): void {
    this.readyState = 3;
    this.emit("close", {});
  }
}

export interface ClientFixture {
  client: RealtimeClient;
  sockets: MockSocket[];
  socket: () => MockSocket;
  ticket: ReturnType<typeof vi.fn>;
  refresh: ReturnType<typeof vi.fn>;
  onFrame: ReturnType<typeof vi.fn>;
  onState: ReturnType<typeof vi.fn>;
  onOpen: ReturnType<typeof vi.fn>;
  onKicked: ReturnType<typeof vi.fn>;
  onAuthLost: ReturnType<typeof vi.fn>;
}

export function makeClient(overrides: Partial<RealtimeDeps> = {}): ClientFixture {
  const sockets: MockSocket[] = [];
  let seq = 0;
  const ticket = vi.fn(async () => ({ ticket: "ticket-1", expiresIn: 60 }));
  const refresh = vi.fn(async () => true);
  const onFrame = vi.fn();
  const onState = vi.fn();
  const onOpen = vi.fn();
  const onKicked = vi.fn();
  const onAuthLost = vi.fn();
  const createSocket = vi.fn(() => {
    const s = new MockSocket();
    sockets.push(s);
    return s;
  });
  const client = new Client({
    ticket,
    refresh,
    createSocket,
    newId: () => `req-${++seq}`,
    now: () => 1700000000000,
    random: () => 0,
    onFrame,
    onState,
    onOpen,
    onKicked,
    onAuthLost,
    logger: { warn: vi.fn() },
    ...overrides
  });
  return {
    client,
    sockets,
    socket: () => sockets[sockets.length - 1]!,
    ticket,
    refresh,
    onFrame,
    onState,
    onOpen,
    onKicked,
    onAuthLost
  };
}

export async function flushTimers(): Promise<void> {
  await vi.advanceTimersByTimeAsync(0);
}

export function lastFrame(socket: MockSocket): { cmd: string; reqId?: string; data?: Record<string, unknown> } {
  const raw = socket.sent[socket.sent.length - 1] ?? "";
  return JSON.parse(raw) as { cmd: string; reqId?: string; data?: Record<string, unknown> };
}

export function frame(reqId: string, cmd: string, data?: unknown): { cmd: string; reqId: string; ts: number; data?: unknown } {
  return { cmd, reqId, ts: 1700000000000, ...(data === undefined ? {} : { data }) };
}
import { runtime, wsEndpoint } from "@/config/runtime";
import { t } from "@/i18n/locales";
import { ApiError, ErrorCode, errorMessage } from "@/utils/error";
import { nextId } from "@/utils/ulid";
import { decodeFrame, encodeFrame } from "./codec";
import { Cmd, RESPONSE_CMD } from "./frames";
import type { Frame, WsTicket } from "@/types";

export type ConnectionState = "idle" | "connecting" | "open" | "reconnecting" | "kicked" | "closed";

export interface SocketLike {
  readyState: number;
  send(data: string): void;
  close(code?: number, reason?: string): void;
  addEventListener(type: "open" | "close" | "message", listener: (event: unknown) => void): void;
}

export interface RealtimeDeps {
  ticket: () => Promise<WsTicket>;
  /** Single-flight token refresh; resolves true on success, false when session is invalid. */
  refresh: () => Promise<boolean>;
  createSocket?: (url: string) => SocketLike;
  newId?: () => string;
  onFrame?: (frame: Frame) => void;
  onState?: (state: ConnectionState) => void;
  onOpen?: () => void;
  onKicked?: (reason: string, message: string) => void;
  onAuthLost?: () => void;
  random?: () => number;
  now?: () => number;
  logger?: Pick<Console, "warn">;
}

export class AckTimeoutError extends Error {
  constructor(reqId: string) {
    super(`ACK_TIMEOUT:${reqId}`);
    this.name = "AckTimeoutError";
  }
}

export class RealtimeRequestError extends Error {
  readonly code: number;

  constructor(code: number, message?: string) {
    super(errorMessage(code, message));
    this.name = "RealtimeRequestError";
    this.code = code;
  }
}

export class DisconnectedError extends Error {
  constructor() {
    super(t("连接已断开"));
    this.name = "DisconnectedError";
  }
}

interface PendingAck {
  reqId: string;
  cmd: string;
  raw: string;
  resolve: (frame: Frame) => void;
  reject: (err: Error) => void;
  timer?: ReturnType<typeof setTimeout>;
  retriesLeft: number;
}

const SOCKET_OPEN = 1;

function defaultSocket(url: string): SocketLike {
  const WS = globalThis.WebSocket as unknown as {
    new (url: string): SocketLike;
    OPEN: number;
  };
  const ws = new WS(url);
  return {
    get readyState() {
      return ws.readyState;
    },
    send: (data) => ws.send(data),
    close: (code, reason) => ws.close(code, reason),
    addEventListener: (type, listener) => ws.addEventListener(type, listener)
  };
}

function dataRecord(frame: Frame): Record<string, unknown> {
  if (!frame.data || typeof frame.data !== "object") return {};
  return frame.data as Record<string, unknown>;
}

export class RealtimeClient {
  private ws?: SocketLike;
  private attempt = 0;
  private pending = new Map<string, PendingAck>();
  private closedByKick = false;
  private manualClosed = false;
  private reconnectTimer?: ReturnType<typeof setTimeout>;
  private heartbeatTimer?: ReturnType<typeof setInterval>;
  private awaitingPong = false;
  private refreshPromise?: Promise<void>;
  private generation = 0;
  private connState: ConnectionState = "idle";
  private readonly listeners = new Map<string, Set<(data: Record<string, unknown>, frame: Frame) => void>>();
  private readonly callFrameListeners = new Set<(cmd: string, data: Record<string, unknown>, frame: Frame) => void>();

  constructor(private readonly deps: RealtimeDeps) {}

  get state(): ConnectionState {
    return this.connState;
  }

  get kicked(): boolean {
    return this.closedByKick;
  }

  /** Starts a fresh session (after login); clears kick/manual-closed flags. */
  async start(): Promise<void> {
    this.closedByKick = false;
    this.manualClosed = false;
    this.attempt = 0;
    await this.connect();
  }

  /** The only WebSocket creator in the app (R-01). Reconnects must fetch a fresh ticket (R-02). */
  async connect(): Promise<void> {
    if (this.closedByKick || this.manualClosed || this.ws) return;
    this.clearReconnectTimer();
    this.setState(this.attempt > 0 ? "reconnecting" : "connecting");
    const generation = ++this.generation;
    let ticket: WsTicket;
    try {
      ticket = await this.deps.ticket();
    } catch (err) {
      this.deps.logger?.warn("ws ticket failed", err);
      this.scheduleReconnect();
      throw err;
    }
    if (this.closedByKick || this.manualClosed || generation !== this.generation) return;
    const create = this.deps.createSocket ?? defaultSocket;
    let ws: SocketLike;
    try {
      ws = create(wsEndpoint(ticket.ticket));
    } catch (err) {
      this.deps.logger?.warn("ws create failed", err);
      this.scheduleReconnect();
      throw err;
    }
    this.ws = ws;
    this.bindSocket(ws);
  }

  disconnect(): void {
    this.manualClosed = true;
    this.generation += 1;
    this.stopHeartbeat();
    this.clearReconnectTimer();
    this.rejectPending(() => new DisconnectedError());
    const ws = this.ws;
    this.ws = undefined;
    if (ws) ws.close();
    this.setState("closed");
  }

  /** Sends a request and waits for its ACK/response frame; retries use the same reqId/clientMsgId. */
  request<T = Record<string, unknown>>(cmd: string, data: T): Promise<Frame> {
    const reqId = (this.deps.newId ?? nextId)();
    const frame: Frame = { cmd, reqId, ts: (this.deps.now ?? Date.now)(), data };
    return new Promise<Frame>((resolve, reject) => {
      const pending: PendingAck = {
        reqId,
        cmd,
        raw: encodeFrame(frame),
        resolve,
        reject,
        retriesLeft: runtime.ws.ackRetryMax
      };
      this.pending.set(reqId, pending);
      this.sendPending(pending);
    });
  }

  sendWithAck<T = Record<string, unknown>>(cmd: string, data: T): Promise<Frame> {
    return this.request(cmd, data);
  }

  /** Fire-and-forget frame (used for heartbeat and msg.sync whose response is msg.push stream). */
  send(cmd: string, data?: unknown): void {
    const frame: Frame = { cmd, ts: (this.deps.now ?? Date.now)() };
    if (data !== undefined) frame.data = data;
    this.sendRaw(encodeFrame(frame));
  }

  private bindSocket(ws: SocketLike): void {
    ws.addEventListener("open", () => {
      if (ws !== this.ws) return;
      this.attempt = 0;
      this.setState("open");
      this.startHeartbeat();
      this.deps.onOpen?.();
    });
    ws.addEventListener("message", (event) => {
      if (ws !== this.ws) return;
      this.onMessage(event);
    });
    ws.addEventListener("close", () => {
      if (ws !== this.ws) return;
      this.ws = undefined;
      this.stopHeartbeat();
      if (this.closedByKick || this.manualClosed) return;
      this.scheduleReconnect();
    });
  }

  private onMessage(event: unknown): void {
    const payload = (event as { data?: unknown } | undefined)?.data;
    let frame: Frame;
    try {
      frame = decodeFrame(payload);
    } catch (err) {
      this.deps.logger?.warn("invalid frame dropped", err);
      return;
    }
    this.routeFrame(frame);
  }

  /** Subscribes to inbound frames of one command; returns an unsubscribe function. */
  on(cmd: string, listener: (data: Record<string, unknown>, frame: Frame) => void): () => void {
    let set = this.listeners.get(cmd);
    if (!set) {
      set = new Set();
      this.listeners.set(cmd, set);
    }
    set.add(listener);
    return () => {
      set?.delete(listener);
    };
  }

  /** Subscribes to inbound call.* frames; CallManager owns the actual call state. */
  onCallFrame(listener: (cmd: string, data: Record<string, unknown>, frame: Frame) => void): () => void {
    this.callFrameListeners.add(listener);
    return () => {
      this.callFrameListeners.delete(listener);
    };
  }

  private emitCallFrame(cmd: string, data: Record<string, unknown>, frame: Frame): void {
    for (const listener of this.callFrameListeners) {
      try {
        listener(cmd, data, frame);
      } catch (err) {
        this.deps.logger?.warn("call frame listener failed", err);
      }
    }
  }

  private emit(cmd: string, data: Record<string, unknown>, frame: Frame): void {
    const set = this.listeners.get(cmd);
    if (!set) return;
    for (const listener of set) {
      try {
        listener(data, frame);
      } catch (err) {
        this.deps.logger?.warn("frame listener failed", err);
      }
    }
  }

  private routeFrame(frame: Frame): void {
    // Any inbound frame proves the link is alive (review P2-28).
    this.awaitingPong = false;
    if (frame.cmd === Cmd.kick) {
      const data = dataRecord(frame);
      this.handleKick(String(data.reason ?? ""), String(data.message ?? t("你已被下线")));
      return;
    }
    if (frame.cmd === Cmd.authExpired) {
      this.handleAuthExpired();
      return;
    }
    if (frame.cmd === Cmd.serverReconnect) {
      const data = dataRecord(frame);
      const afterMs = typeof data.afterMs === "number" ? data.afterMs : 0;
      this.forceReconnect(afterMs);
      return;
    }
    if (frame.cmd === Cmd.error) {
      this.handleErrorFrame(frame);
      this.deps.onFrame?.(frame);
      return;
    }
    if (frame.reqId) this.settlePending(frame);
    if (frame.cmd === Cmd.msgAck) return;
    const data = dataRecord(frame);
    this.emit(frame.cmd, data, frame);
    if (frame.cmd.startsWith("call.")) this.emitCallFrame(frame.cmd, data, frame);
    this.deps.onFrame?.(frame);
  }

  private settlePending(frame: Frame): void {
    const reqId = frame.reqId;
    if (!reqId) return;
    const pending = this.pending.get(reqId);
    if (!pending || RESPONSE_CMD[pending.cmd] !== frame.cmd) return;
    this.pending.delete(reqId);
    if (pending.timer !== undefined) clearTimeout(pending.timer);
    pending.resolve(frame);
  }

  private handleErrorFrame(frame: Frame): void {
    const data = dataRecord(frame);
    const code = typeof data.code === "number" ? data.code : ErrorCode.INTERNAL_ERROR;
    const message = typeof data.message === "string" ? data.message : undefined;
    const reqId = frame.reqId ?? (typeof data.reqId === "string" ? data.reqId : undefined);
    if (!reqId) return;
    const pending = this.pending.get(reqId);
    if (!pending) return;
    this.pending.delete(reqId);
    if (pending.timer !== undefined) clearTimeout(pending.timer);
    pending.reject(new RealtimeRequestError(code, message));
  }

  private sendPending(pending: PendingAck): void {
    this.sendRaw(pending.raw);
    pending.timer = setTimeout(() => this.onAckTimeout(pending.reqId), runtime.ws.ackTimeout);
  }

  private onAckTimeout(reqId: string): void {
    const pending = this.pending.get(reqId);
    if (!pending) return;
    // R-04: every retry reuses the exact same frame (same reqId and clientMsgId).
    if (pending.retriesLeft <= 0) {
      this.pending.delete(reqId);
      pending.reject(new AckTimeoutError(reqId));
      return;
    }
    pending.retriesLeft -= 1;
    this.sendPending(pending);
  }

  private sendRaw(raw: string): void {
    const ws = this.ws;
    if (!ws || ws.readyState !== SOCKET_OPEN) return;
    ws.send(raw);
  }

  private startHeartbeat(): void {
    this.stopHeartbeat();
    const interval = runtime.ws.heartbeatInterval;
    if (interval <= 0) return;
    this.heartbeatTimer = setInterval(() => {
      if (this.awaitingPong) {
        // Previous ping got no frame back: treat the socket as dead.
        this.forceReconnect(0);
        return;
      }
      this.awaitingPong = true;
      this.send(Cmd.ping, {});
    }, interval);
  }

  private stopHeartbeat(): void {
    if (this.heartbeatTimer !== undefined) clearInterval(this.heartbeatTimer);
    this.heartbeatTimer = undefined;
    this.awaitingPong = false;
  }

  private clearReconnectTimer(): void {
    if (this.reconnectTimer !== undefined) clearTimeout(this.reconnectTimer);
    this.reconnectTimer = undefined;
  }

  private scheduleReconnect(fixedDelay?: number): void {
    if (this.closedByKick || this.manualClosed) return;
    this.clearReconnectTimer();
    let delay = fixedDelay;
    if (delay === undefined) {
      const cfg = runtime.ws;
      const base = Math.min(cfg.reconnectBase * 2 ** this.attempt, cfg.reconnectMax);
      this.attempt += 1;
      delay = base + (this.deps.random ?? Math.random)() * cfg.reconnectJitter;
    }
    this.setState("reconnecting");
    this.reconnectTimer = setTimeout(() => {
      this.reconnectTimer = undefined;
      void this.connect().catch((err: unknown) => this.deps.logger?.warn("reconnect failed", err));
    }, delay);
  }

  private forceReconnect(afterMs: number): void {
    this.stopHeartbeat();
    const ws = this.ws;
    this.ws = undefined;
    if (ws) ws.close();
    this.scheduleReconnect(afterMs);
  }

  private handleAuthExpired(): void {
    if (this.refreshPromise) return;
    this.refreshPromise = (async () => {
      try {
        const ok = await this.deps.refresh();
        if (!ok) {
          this.failAuth();
          return;
        }
        if (!this.closedByKick && !this.manualClosed) {
          this.attempt = 0;
          this.forceReconnect(0);
        }
      } catch {
        this.failAuth();
      } finally {
        this.refreshPromise = undefined;
      }
    })();
  }

  private failAuth(): void {
    this.manualClosed = true;
    this.generation += 1;
    this.clearReconnectTimer();
    this.stopHeartbeat();
    this.rejectPending(() => new ApiError(ErrorCode.UNAUTHORIZED));
    const ws = this.ws;
    this.ws = undefined;
    if (ws) ws.close();
    this.setState("closed");
    this.deps.onAuthLost?.();
  }

  private handleKick(reason: string, message: string): void {
    this.closedByKick = true;
    this.manualClosed = true;
    this.generation += 1;
    this.clearReconnectTimer();
    this.stopHeartbeat();
    this.rejectPending(() => new Error(message));
    const ws = this.ws;
    this.ws = undefined;
    if (ws) ws.close();
    this.setState("kicked");
    this.deps.onKicked?.(reason, message);
  }

  private rejectPending(factory: () => Error): void {
    for (const pending of this.pending.values()) {
      if (pending.timer !== undefined) clearTimeout(pending.timer);
      pending.reject(factory());
    }
    this.pending.clear();
  }

  private setState(state: ConnectionState): void {
    this.connState = state;
    this.deps.onState?.(state);
  }
}

/** Returns the inbound response command expected for a request command. */
export function expectedResponseCmd(cmd: string): string | undefined {
  return RESPONSE_CMD[cmd];
}
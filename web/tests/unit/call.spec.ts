import { afterEach, describe, expect, it, vi } from "vitest";

import { CallManager, callReasonText, type CallManagerDeps, type PeerConnectionLike } from "@/call/CallManager";
import { runtime } from "@/config/runtime";
import type { CallState, IceConfig } from "@/types";

interface FakeTrack {
  kind: string;
  enabled: boolean;
  stop: ReturnType<typeof vi.fn>;
}

interface FakeStream {
  raw: MediaStream;
  tracks: FakeTrack[];
}

function makeStream(kinds: string[]): FakeStream {
  const tracks: FakeTrack[] = kinds.map((kind) => ({ kind, enabled: true, stop: vi.fn() }));
  const raw = {
    getTracks: () => tracks,
    getAudioTracks: () => tracks.filter((t) => t.kind === "audio"),
    getVideoTracks: () => tracks.filter((t) => t.kind === "video")
  } as unknown as MediaStream;
  return { raw, tracks };
}

class FakePC implements PeerConnectionLike {
  localDescription: { type?: string; sdp?: string | null } | null = null;
  remoteDescription: { type?: string; sdp?: string | null } | null = null;
  iceConnectionState = "new";
  connectionState = "new";
  onicecandidate: ((event: { candidate: unknown }) => void) | null = null;
  ontrack: ((event: { streams?: MediaStream[]; track?: MediaStreamTrack }) => void) | null = null;
  oniceconnectionstatechange: (() => void) | null = null;
  onconnectionstatechange: (() => void) | null = null;
  tracks: MediaStreamTrack[] = [];
  candidates: unknown[] = [];
  closed = false;
  setRemoteDescription = vi.fn(async (desc: { type: string; sdp: string }) => {
    this.remoteDescription = { type: desc.type, sdp: desc.sdp };
  });
  setLocalDescription = vi.fn(async (desc: { type?: string; sdp?: string }) => {
    this.localDescription = { type: desc.type, sdp: desc.sdp };
  });
  addIceCandidate = vi.fn(async (candidate: unknown) => {
    this.candidates.push(candidate);
  });

  addTrack(track: MediaStreamTrack): void {
    this.tracks.push(track);
  }

  async createOffer(): Promise<{ type: string; sdp: string }> {
    return { type: "offer", sdp: "offer-sdp" };
  }

  async createAnswer(): Promise<{ type: string; sdp: string }> {
    return { type: "answer", sdp: "answer-sdp" };
  }

  close(): void {
    this.closed = true;
  }

  emitCandidate(candidate: unknown): void {
    this.onicecandidate?.({ candidate });
  }

  emitTrack(stream: MediaStream): void {
    this.ontrack?.({ streams: [stream] });
  }

  setIce(state: string): void {
    this.iceConnectionState = state;
    this.oniceconnectionstatechange?.();
  }
}

class FakeRealtime {
  sent: Array<{ cmd: string; data: Record<string, unknown> }> = [];
  listener: ((cmd: string, data: Record<string, unknown>) => void) | null = null;
  unsubscribed = false;

  send(cmd: string, data?: unknown): void {
    this.sent.push({ cmd, data: (data ?? {}) as Record<string, unknown> });
  }

  onCallFrame(listener: (cmd: string, data: Record<string, unknown>) => void): () => void {
    this.listener = listener;
    return () => {
      this.unsubscribed = true;
      this.listener = null;
    };
  }

  emit(cmd: string, data: Record<string, unknown>): void {
    this.listener?.(cmd, data);
  }

  last(cmd: string): Record<string, unknown> | undefined {
    return [...this.sent].reverse().find((item) => item.cmd === cmd)?.data;
  }
}

interface Harness {
  manager: CallManager;
  realtime: FakeRealtime;
  pcs: FakePC[];
  pcConfigs: RTCConfiguration[];
  getUserMedia: ReturnType<typeof vi.fn>;
  states: CallState[];
  notices: string[];
  streams: Array<{ local: MediaStream | null; remote: MediaStream | null }>;
}

interface HarnessOptions {
  media?: FakeStream;
  rejectMedia?: { name: string };
}

function makeHarness(options: HarnessOptions = {}): Harness {
  const realtime = new FakeRealtime();
  const pcs: FakePC[] = [];
  const pcConfigs: RTCConfiguration[] = [];
  const states: CallState[] = [];
  const notices: string[] = [];
  const streams: Array<{ local: MediaStream | null; remote: MediaStream | null }> = [];
  const getUserMedia = vi.fn(async () => {
    if (options.rejectMedia) throw options.rejectMedia;
    return (options.media ?? makeStream(["audio", "video"])).raw;
  });
  const ice: IceConfig = { urls: ["stun:stun.test", "turn:turn.test"], username: "u", credential: "c", ttl: 600 };
  const deps: CallManagerDeps = {
    realtime,
    getIce: vi.fn(async () => ice),
    createPeerConnection: (config) => {
      const pc = new FakePC();
      pcs.push(pc);
      pcConfigs.push(config);
      return pc;
    },
    getMediaDevices: () => ({ getUserMedia }),
    createCallId: () => "call-1",
    onStateChange: (state) => states.push(state),
    onNotice: (message) => notices.push(message),
    onStreamsChange: (local, remote) => streams.push({ local, remote })
  };
  return { manager: new CallManager(deps), realtime, pcs, pcConfigs, getUserMedia, states, notices, streams };
}

function flush(): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, 0));
}

const originalIceTimeout = runtime.call.iceDisconnectTimeout;

afterEach(() => {
  runtime.call.iceDisconnectTimeout = originalIceTimeout;
});

describe("CallManager caller flow", () => {
  it("starts a video call, exchanges SDP/candidates and cleans up on hangup", async () => {
    const media = makeStream(["audio", "video"]);
    const h = makeHarness({ media });
    expect(await h.manager.startCall(2, "video")).toBe(true);
    expect(h.getUserMedia).toHaveBeenCalledWith({ audio: true, video: true });
    expect(h.pcConfigs[0]?.iceServers).toEqual([
      { urls: ["stun:stun.test", "turn:turn.test"], username: "u", credential: "c" }
    ]);
    expect(h.manager.snapshot).toMatchObject({ name: "calling", callId: "call-1", peerUserId: 2, media: "video" });
    expect(h.realtime.last("call.invite")).toEqual({
      callId: "call-1",
      toUserId: 2,
      media: "video",
      sdp: "offer-sdp"
    });
    const pc = h.pcs[0]!;
    pc.emitCandidate({ candidate: "c1", toJSON: () => ({ candidate: "wire-c1" }) });
    expect(h.realtime.last("call.candidate")).toEqual({ callId: "call-1", candidate: { candidate: "wire-c1" } });

    h.realtime.emit("call.candidate", { callId: "call-1", candidate: { candidate: "early" } });
    await flush();
    expect(pc.addIceCandidate).not.toHaveBeenCalled();

    h.realtime.emit("call.answer", { callId: "call-1", sdp: "answer-sdp" });
    await flush();
    expect(pc.setRemoteDescription).toHaveBeenCalledWith({ type: "answer", sdp: "answer-sdp" });
    expect(pc.addIceCandidate).toHaveBeenCalledWith({ candidate: "early" });
    expect(h.manager.snapshot.name).toBe("connected");

    const remote = makeStream(["audio"]).raw;
    pc.emitTrack(remote);
    expect(h.manager.remote).toBe(remote);

    expect(h.manager.toggleMic()).toBe(true);
    expect(media.tracks.find((t) => t.kind === "audio")?.enabled).toBe(false);
    expect(h.manager.micMuted).toBe(true);
    expect(h.manager.toggleMic()).toBe(false);
    expect(media.tracks.find((t) => t.kind === "audio")?.enabled).toBe(true);

    expect(h.manager.toggleCamera()).toBe(false);
    expect(media.tracks.find((t) => t.kind === "video")?.enabled).toBe(false);
    expect(h.manager.toggleCamera()).toBe(true);
    expect(h.manager.hasVideoTrack()).toBe(true);

    h.manager.hangup();
    expect(h.realtime.last("call.hangup")).toEqual({ callId: "call-1" });
    expect(h.manager.snapshot).toEqual({ name: "idle" });
    expect(media.tracks.every((t) => t.stop.mock.calls.length === 1)).toBe(true);
    expect(pc.closed).toBe(true);
    expect(h.manager.local).toBeNull();
    expect(h.manager.remote).toBeNull();
    expect(h.states.at(-1)).toEqual({ name: "idle" });
  });

  it("audio calls only request audio and ignore camera toggles", async () => {
    const media = makeStream(["audio"]);
    const h = makeHarness({ media });
    expect(await h.manager.startCall(5, "audio")).toBe(true);
    expect(h.getUserMedia).toHaveBeenCalledWith({ audio: true, video: false });
    expect(h.pcs[0]?.tracks).toHaveLength(1);
    expect(h.manager.hasVideoTrack()).toBe(false);
    expect(h.manager.toggleCamera()).toBe(true);
    expect(media.tracks[0]?.enabled).toBe(true);
    h.realtime.emit("call.answer", { callId: "call-1", sdp: "answer" });
    await flush();
    expect(h.manager.snapshot.name).toBe("connected");
  });

  it("aborts when media permission is denied or another call is active", async () => {
    const denied = makeHarness({ rejectMedia: { name: "NotAllowedError" } });
    expect(await denied.manager.startCall(2, "audio")).toBe(false);
    expect(denied.manager.snapshot).toEqual({ name: "idle" });
    expect(denied.pcs).toHaveLength(0);
    expect(denied.notices).toEqual(["请在浏览器设置中允许使用麦克风/摄像头"]);

    const busy = makeHarness();
    expect(await busy.manager.startCall(2, "audio")).toBe(true);
    expect(await busy.manager.startCall(3, "audio")).toBe(false);
    busy.manager.hangup();
  });

  it("marks connection_failed after sustained ICE failure and recovers if reconnected", async () => {
    runtime.call.iceDisconnectTimeout = 25;
    const h = makeHarness();
    await h.manager.startCall(2, "audio");
    h.realtime.emit("call.answer", { callId: "call-1", sdp: "answer" });
    await flush();
    const pc = h.pcs[0]!;
    pc.setIce("disconnected");
    pc.setIce("connected");
    await new Promise((resolve) => setTimeout(resolve, 40));
    expect(h.realtime.sent.filter((s) => s.cmd === "call.hangup")).toHaveLength(0);
    expect(h.manager.snapshot.name).toBe("connected");

    pc.setIce("failed");
    await new Promise((resolve) => setTimeout(resolve, 40));
    expect(h.realtime.last("call.hangup")).toEqual({ callId: "call-1" });
    expect(h.manager.snapshot).toMatchObject({ name: "ended", reason: "connection_failed" });
    expect(h.notices).toContain("通话连接失败");
    h.manager.dismiss();
    expect(h.manager.snapshot).toEqual({ name: "idle" });
  });
});

describe("CallManager callee and terminal frames", () => {
  it("rings, queues early candidates, answers and connects", async () => {
    const media = makeStream(["audio", "video"]);
    const h = makeHarness({ media });
    h.realtime.emit("call.invite", { callId: "call-2", fromUserId: 9, media: "video", sdp: "remote-offer" });
    await flush();
    expect(h.manager.snapshot).toEqual({ name: "ringing", callId: "call-2", peerUserId: 9, media: "video" });
    h.realtime.emit("call.candidate", { callId: "call-2", candidate: { candidate: "early" } });
    await flush();
    await h.manager.accept();
    expect(h.getUserMedia).toHaveBeenCalledWith({ audio: true, video: true });
    const pc = h.pcs[0]!;
    expect(pc.setRemoteDescription).toHaveBeenCalledWith({ type: "offer", sdp: "remote-offer" });
    expect(pc.addIceCandidate).toHaveBeenCalledWith({ candidate: "early" });
    expect(h.realtime.last("call.accept")).toEqual({ callId: "call-2", sdp: "answer-sdp" });
    expect(h.manager.snapshot).toMatchObject({ name: "connected", callId: "call-2", peerUserId: 9 });
  });

  it("rejects incoming calls with busy while already in a call", async () => {
    const h = makeHarness();
    await h.manager.startCall(2, "audio");
    h.realtime.emit("call.invite", { callId: "call-other", fromUserId: 8, media: "audio", sdp: "sdp" });
    await flush();
    expect(h.realtime.last("call.reject")).toEqual({ callId: "call-other", reason: "busy" });
    expect(h.manager.snapshot).toMatchObject({ name: "calling", callId: "call-1" });
    h.manager.hangup();
  });

  it("declines ringing calls locally and on accept permission errors", async () => {
    const h = makeHarness();
    h.realtime.emit("call.invite", { callId: "call-2", fromUserId: 9, media: "audio", sdp: "offer" });
    await flush();
    h.manager.reject();
    expect(h.realtime.last("call.reject")).toEqual({ callId: "call-2", reason: "declined" });
    expect(h.manager.snapshot).toEqual({ name: "idle" });

    const denied = makeHarness({ rejectMedia: { name: "NotAllowedError" } });
    denied.realtime.emit("call.invite", { callId: "call-3", fromUserId: 9, media: "audio", sdp: "offer" });
    await flush();
    await denied.manager.accept();
    expect(denied.realtime.last("call.reject")).toEqual({ callId: "call-3", reason: "declined" });
    expect(denied.manager.snapshot).toEqual({ name: "idle" });
    expect(denied.notices).toContain("请在浏览器设置中允许使用麦克风/摄像头");
  });

  it("cancels ringing when the caller hangs up and handles other-device acceptance", async () => {
    const h = makeHarness();
    h.realtime.emit("call.invite", { callId: "call-2", fromUserId: 9, media: "video", sdp: "offer" });
    await flush();
    h.realtime.emit("call.hangup", { callId: "call-2", reason: "hangup" });
    await flush();
    expect(h.manager.snapshot).toMatchObject({ name: "ended", reason: "cancelled" });
    expect(h.notices).toContain("对方已取消");

    const h2 = makeHarness();
    await h2.manager.startCall(3, "video");
    h2.realtime.emit("call.hangup", { callId: "call-1", reason: "other_device_accepted" });
    await flush();
    expect(h2.manager.snapshot).toMatchObject({ name: "ended", reason: "other_device_accepted" });
    expect(h2.notices).toContain("已在其他设备接听");
    expect(h2.pcs[0]?.closed).toBe(true);
  });

  it.each([
    ["call.reject", "rejected", "对方已拒绝"],
    ["call.timeout", "timeout", "对方无人接听"],
    ["call.busy", "busy", "对方正在通话中"],
    ["call.offline", "offline", "对方不在线"]
  ])("finishes caller on %s", async (cmd, reason, notice) => {
    const media = makeStream(["audio"]);
    const h = makeHarness({ media });
    await h.manager.startCall(2, "audio");
    h.realtime.emit(cmd, { callId: "call-1" });
    await flush();
    expect(h.manager.snapshot).toMatchObject({ name: "ended", reason });
    expect(h.notices).toContain(notice);
    expect(media.tracks[0]?.stop).toHaveBeenCalled();
    expect(h.pcs[0]?.closed).toBe(true);
  });

  it("ignores frames for other calls and exposes reason copy", async () => {
    const h = makeHarness();
    h.realtime.emit("call.reject", { callId: "unknown" });
    h.realtime.emit("call.invite", { callId: "", fromUserId: 1, media: "audio", sdp: "x" });
    await flush();
    expect(h.manager.snapshot).toEqual({ name: "idle" });
    expect(callReasonText("rejected")).toBe("对方已拒绝");
    expect(callReasonText("timeout")).toBe("对方无人接听");
    expect(callReasonText("busy")).toBe("对方正在通话中");
    expect(callReasonText("offline")).toBe("对方不在线");
    expect(callReasonText("other_device_accepted")).toBe("已在其他设备接听");
    expect(callReasonText("cancelled")).toBe("对方已取消");
    expect(callReasonText("connection_failed")).toBe("通话连接失败");
    expect(callReasonText("hangup")).toBe("对方已挂断");
    expect(callReasonText("weird")).toBe("");
  });

  it("disposes subscriptions and releases media", async () => {
    const media = makeStream(["audio"]);
    const h = makeHarness({ media });
    await h.manager.startCall(2, "audio");
    h.manager.dispose();
    expect(h.realtime.unsubscribed).toBe(true);
    expect(media.tracks[0]?.stop).toHaveBeenCalled();
    expect(h.pcs[0]?.closed).toBe(true);
    expect(h.manager.snapshot).toEqual({ name: "idle" });
    h.manager.dispose();
  });
});
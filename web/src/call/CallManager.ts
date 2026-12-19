import { callApi } from "@/api/call";
import { runtime } from "@/config/runtime";
import { t } from "@/i18n/locales";
import { Cmd } from "@/realtime/frames";
import { getRealtimeClient } from "@/realtime/instance";
import type { CallMedia, CallState, IceConfig } from "@/types";
import { mapMediaError } from "@/media/voiceRecorder";
import { nextId } from "@/utils/ulid";

export interface CallRealtimeLike {
  send(cmd: string, data?: unknown): void;
  onCallFrame(listener: (cmd: string, data: Record<string, unknown>, frame?: unknown) => void): () => void;
}

export interface PeerConnectionLike {
  localDescription: { sdp?: string | null } | null;
  remoteDescription: { type?: string; sdp?: string | null } | null;
  iceConnectionState?: string;
  connectionState?: string;
  onicecandidate: ((event: { candidate: unknown }) => void) | null;
  ontrack: ((event: { streams?: MediaStream[]; track?: MediaStreamTrack }) => void) | null;
  oniceconnectionstatechange?: (() => void) | null;
  onconnectionstatechange?: (() => void) | null;
  addTrack(track: MediaStreamTrack, stream: MediaStream): void;
  createOffer(): Promise<{ type?: string; sdp?: string }>;
  createAnswer(): Promise<{ type?: string; sdp?: string }>;
  setLocalDescription(desc: { type?: string; sdp?: string }): Promise<void>;
  setRemoteDescription(desc: { type: string; sdp: string }): Promise<void>;
  addIceCandidate(candidate: unknown): Promise<void> | void;
  close(): void;
}

export interface MediaDevicesLike {
  getUserMedia(constraints: MediaStreamConstraints): Promise<MediaStream>;
}

export interface CallManagerDeps {
  realtime: CallRealtimeLike;
  getIce: () => Promise<IceConfig>;
  createPeerConnection: (config: RTCConfiguration) => PeerConnectionLike;
  getMediaDevices?: () => MediaDevicesLike;
  createCallId?: () => string;
  now?: () => number;
  onStateChange?: (state: CallState) => void;
  onNotice?: (message: string) => void;
  onStreamsChange?: (local: MediaStream | null, remote: MediaStream | null) => void;
}

interface PendingInvite {
  callId: string;
  fromUserId: number;
  media: CallMedia;
  sdp: string;
}

type ActiveState = Extract<CallState, { callId: string }>;

export function callReasonText(reason: string | undefined): string {
  switch (reason) {
    case "rejected":
      return t("对方已拒绝");
    case "timeout":
      return t("对方无人接听");
    case "busy":
      return t("对方正在通话中");
    case "offline":
      return t("对方不在线");
    case "other_device_accepted":
      return t("已在其他设备接听");
    case "cancelled":
      return t("对方已取消");
    case "connection_failed":
      return t("通话连接失败");
    case "hangup":
      return t("对方已挂断");
    default:
      return "";
  }
}

function str(value: unknown): string {
  return typeof value === "string" ? value : "";
}

function num(value: unknown): number {
  return typeof value === "number" && Number.isFinite(value) ? value : 0;
}

function serializeCandidate(candidate: unknown): unknown {
  if (candidate && typeof (candidate as { toJSON?: unknown }).toJSON === "function") {
    return (candidate as { toJSON: () => unknown }).toJSON();
  }
  return candidate;
}

function stopStream(stream: MediaStream | null): void {
  if (!stream) return;
  stream.getTracks().forEach((track) => {
    try {
      track.stop();
    } catch {
      // Track may already be ended.
    }
  });
}

function isVideoTrack(track: MediaStreamTrack): boolean {
  return track.kind === "video";
}

/**
 * In-memory 1v1 call state machine + RTCPeerConnection owner (spec4-3 W-08).
 * Signaling travels exclusively over the existing RealtimeClient WebSocket.
 * State is intentionally not persisted to Pinia/localStorage.
 */
export class CallManager {
  private state: CallState = { name: "idle" };
  private pc: PeerConnectionLike | null = null;
  private localStream: MediaStream | null = null;
  private remoteStream: MediaStream | null = null;
  private pendingInvite: PendingInvite | null = null;
  private pendingCandidates: unknown[] = [];
  private iceFailTimer: ReturnType<typeof setTimeout> | null = null;
  private readonly unsub: () => void;
  private muted = false;
  private cameraEnabled = true;
  private disposed = false;

  constructor(private readonly deps: CallManagerDeps) {
    this.unsub = deps.realtime.onCallFrame((cmd, data) => {
      void this.handleFrame(cmd, data);
    });
  }

  get snapshot(): CallState {
    return this.state;
  }

  get local(): MediaStream | null {
    return this.localStream;
  }

  get remote(): MediaStream | null {
    return this.remoteStream;
  }

  get micMuted(): boolean {
    return this.muted;
  }

  get cameraOn(): boolean {
    return this.cameraEnabled;
  }

  private setState(next: CallState): void {
    this.state = next;
    this.deps.onStateChange?.(next);
  }

  private notify(message: string): void {
    if (message) this.deps.onNotice?.(message);
  }

  private mediaDevices(): MediaDevicesLike {
    if (this.deps.getMediaDevices) return this.deps.getMediaDevices();
    if (typeof navigator === "undefined" || !navigator.mediaDevices) {
      throw Object.assign(new Error(t("当前环境不支持音视频通话")), { name: "NotFoundError" });
    }
    return navigator.mediaDevices;
  }

  private safeSend(cmd: string, data: Record<string, unknown>): void {
    try {
      this.deps.realtime.send(cmd, data);
    } catch {
      // Signaling failures are surfaced via local timeout/state cleanup.
    }
  }

  private setStreams(local: MediaStream | null, remote: MediaStream | null): void {
    this.localStream = local;
    this.remoteStream = remote;
    this.deps.onStreamsChange?.(local, remote);
  }

  private bindPeerConnection(pc: PeerConnectionLike, callId: string): void {
    pc.onicecandidate = (event) => {
      if (event.candidate) this.safeSend(Cmd.callCandidate, { callId, candidate: serializeCandidate(event.candidate) });
    };
    pc.ontrack = (event) => {
      const stream = event.streams?.[0] ?? this.remoteStream ?? null;
      this.setStreams(this.localStream, stream);
    };
    const onIce = (): void => this.watchIceState(pc, callId);
    pc.oniceconnectionstatechange = onIce;
    pc.onconnectionstatechange = onIce;
  }

  private watchIceState(pc: PeerConnectionLike, callId: string): void {
    const current = this.state;
    if (current.name === "idle" || current.name === "ended" || current.callId !== callId) return;
    const ice = pc.iceConnectionState ?? pc.connectionState ?? "";
    if (ice === "connected" || ice === "completed") {
      this.clearIceTimer();
      return;
    }
    if (ice !== "failed" && ice !== "disconnected") return;
    if (this.iceFailTimer) return;
    this.iceFailTimer = setTimeout(() => {
      this.iceFailTimer = null;
      const latest = pc.iceConnectionState ?? pc.connectionState ?? "";
      const st = this.state;
      if (st.name === "idle" || st.name === "ended" || st.callId !== callId) return;
      if (latest === "connected" || latest === "completed") return;
      this.safeSend(Cmd.callHangup, { callId });
      this.finishLocally("connection_failed", st);
    }, runtime.call.iceDisconnectTimeout);
  }

  private clearIceTimer(): void {
    if (this.iceFailTimer !== null) clearTimeout(this.iceFailTimer);
    this.iceFailTimer = null;
  }

  private async acquireLocal(media: CallMedia): Promise<MediaStream> {
    const constraints: MediaStreamConstraints = { audio: true, video: media === "video" };
    return this.mediaDevices().getUserMedia(constraints);
  }

  private async buildPeer(media: CallMedia): Promise<{ pc: PeerConnectionLike; stream: MediaStream }> {
    const stream = await this.acquireLocal(media);
    try {
      const ice = await this.deps.getIce();
      const pc = this.deps.createPeerConnection({
        iceServers: [{ urls: ice.urls, username: ice.username, credential: ice.credential }]
      });
      this.pc = pc;
      stream.getTracks().forEach((track) => pc.addTrack(track, stream));
      this.setStreams(stream, this.remoteStream);
      return { pc, stream };
    } catch (err) {
      stopStream(stream);
      throw err;
    }
  }

  private cleanup(): void {
    this.clearIceTimer();
    stopStream(this.localStream);
    if (this.pc) {
      try {
        this.pc.close();
      } catch {
        // PeerConnection close is best-effort.
      }
    }
    this.pc = null;
    this.pendingInvite = null;
    this.pendingCandidates = [];
    this.muted = false;
    this.cameraEnabled = true;
    if (this.localStream || this.remoteStream) this.setStreams(null, null);
  }

  private finishLocally(reason: string, previous: ActiveState): void {
    this.cleanup();
    this.setState({
      name: "ended",
      callId: previous.callId,
      peerUserId: previous.peerUserId,
      media: previous.media,
      reason
    });
    this.notify(callReasonText(reason));
  }

  async startCall(toUserId: number, media: CallMedia): Promise<boolean> {
    if (this.disposed) return false;
    if (this.state.name !== "idle") return false;
    const callId = (this.deps.createCallId ?? nextId)();
    let stream: MediaStream;
    try {
      stream = await this.acquireLocal(media);
    } catch (err) {
      this.notify(mapMediaError(err));
      return false;
    }
    this.localStream = stream;
    this.setStreams(stream, null);
    try {
      const ice = await this.deps.getIce();
      const pc = this.deps.createPeerConnection({
        iceServers: [{ urls: ice.urls, username: ice.username, credential: ice.credential }]
      });
      this.pc = pc;
      this.bindPeerConnection(pc, callId);
      stream.getTracks().forEach((track) => pc.addTrack(track, stream));
      const offer = await pc.createOffer();
      await pc.setLocalDescription(offer);
      const sdp = offer.sdp ?? pc.localDescription?.sdp ?? "";
      this.safeSend(Cmd.callInvite, { callId, toUserId, media, sdp });
      this.setState({ name: "calling", callId, peerUserId: toUserId, media, reason: undefined });
      return true;
    } catch {
      this.cleanup();
      this.notify(t("发起通话失败，请重试"));
      return false;
    }
  }

  async accept(): Promise<void> {
    const current = this.state;
    const invite = this.pendingInvite;
    if (current.name !== "ringing" || !invite) return;
    const { callId, fromUserId, media, sdp } = invite;
    let stream: MediaStream;
    try {
      stream = await this.acquireLocal(media);
    } catch (err) {
      this.safeSend(Cmd.callReject, { callId, reason: "declined" });
      this.cleanup();
      this.setState({ name: "idle" });
      this.notify(mapMediaError(err));
      return;
    }
    this.localStream = stream;
    this.setStreams(stream, null);
    try {
      const ice = await this.deps.getIce();
      const pc = this.deps.createPeerConnection({
        iceServers: [{ urls: ice.urls, username: ice.username, credential: ice.credential }]
      });
      this.pc = pc;
      this.bindPeerConnection(pc, callId);
      await pc.setRemoteDescription({ type: "offer", sdp });
      stream.getTracks().forEach((track) => pc.addTrack(track, stream));
      const answer = await pc.createAnswer();
      await pc.setLocalDescription(answer);
      await this.flushCandidates();
      this.safeSend(Cmd.callAccept, { callId, sdp: answer.sdp ?? pc.localDescription?.sdp ?? "" });
      this.pendingInvite = null;
      this.setState({ name: "connected", callId, peerUserId: fromUserId, media });
    } catch {
      this.safeSend(Cmd.callReject, { callId, reason: "declined" });
      this.cleanup();
      this.setState({ name: "idle" });
      this.notify(t("接听失败，请重试"));
    }
  }

  reject(): void {
    const current = this.state;
    if (current.name !== "ringing") return;
    this.safeSend(Cmd.callReject, { callId: current.callId, reason: "declined" });
    this.cleanup();
    this.setState({ name: "idle" });
  }

  hangup(): void {
    const current = this.state;
    if (current.name === "idle") return;
    if (current.name === "ringing") {
      this.reject();
      return;
    }
    if (current.name === "ended") {
      this.dismiss();
      return;
    }
    this.safeSend(Cmd.callHangup, { callId: current.callId });
    this.cleanup();
    this.setState({ name: "idle" });
  }

  dismiss(): void {
    if (this.state.name !== "ended") return;
    this.cleanup();
    this.setState({ name: "idle" });
  }

  toggleMic(): boolean {
    if (!this.localStream) return this.muted;
    this.muted = !this.muted;
    this.localStream.getAudioTracks().forEach((track) => {
      track.enabled = !this.muted;
    });
    return this.muted;
  }

  toggleCamera(): boolean {
    if (!this.localStream) return this.cameraEnabled;
    const tracks = this.localStream.getVideoTracks();
    if (tracks.length === 0) return this.cameraEnabled;
    this.cameraEnabled = !this.cameraEnabled;
    tracks.forEach((track) => {
      track.enabled = this.cameraEnabled;
    });
    return this.cameraEnabled;
  }

  private async handleFrame(cmd: string, data: Record<string, unknown>): Promise<void> {
    if (this.disposed) return;
    switch (cmd) {
      case Cmd.callInvite:
        this.onInvite(data);
        break;
      case Cmd.callAnswer:
        await this.onAnswer(data);
        break;
      case Cmd.callCandidate:
        await this.onCandidate(data);
        break;
      case Cmd.callAccept:
        break;
      case Cmd.callReject:
        this.onTerminal(data, "rejected");
        break;
      case Cmd.callTimeout:
        this.onTerminal(data, "timeout");
        break;
      case Cmd.callBusy:
        this.onTerminal(data, "busy");
        break;
      case Cmd.callOffline:
        this.onTerminal(data, "offline");
        break;
      case Cmd.callHangup:
        this.onHangup(data);
        break;
      default:
        break;
    }
  }

  private onInvite(data: Record<string, unknown>): void {
    const callId = str(data.callId);
    const fromUserId = num(data.fromUserId);
    const media = data.media === "video" ? "video" : data.media === "audio" ? "audio" : "";
    const sdp = str(data.sdp);
    if (!callId || fromUserId <= 0 || !media || !sdp) return;
    if (this.state.name !== "idle") {
      this.safeSend(Cmd.callReject, { callId, reason: "busy" });
      return;
    }
    this.pendingInvite = { callId, fromUserId, media, sdp };
    this.setState({ name: "ringing", callId, peerUserId: fromUserId, media });
  }

  private matchesCall(data: Record<string, unknown>): ActiveState | null {
    const current = this.state;
    if (current.name === "idle" || current.name === "ended") return null;
    const callId = str(data.callId);
    if (callId && callId !== current.callId) return null;
    return current;
  }

  private async onAnswer(data: Record<string, unknown>): Promise<void> {
    const current = this.matchesCall(data);
    if (!current || current.name !== "calling" || !this.pc) return;
    const sdp = str(data.sdp);
    if (!sdp) return;
    try {
      await this.pc.setRemoteDescription({ type: "answer", sdp });
      await this.flushCandidates();
      this.setState({ name: "connected", callId: current.callId, peerUserId: current.peerUserId, media: current.media });
    } catch {
      this.safeSend(Cmd.callHangup, { callId: current.callId });
      this.finishLocally("connection_failed", current);
    }
  }

  private async onCandidate(data: Record<string, unknown>): Promise<void> {
    const current = this.matchesCall(data);
    if (!current) return;
    const candidate = data.candidate;
    if (candidate === undefined || candidate === null) return;
    if (!this.pc || !this.pc.remoteDescription) {
      this.pendingCandidates.push(candidate);
      return;
    }
    try {
      await this.pc.addIceCandidate(candidate);
    } catch {
      // Ignore stale or malformed candidates; ICE will gather others.
    }
  }

  private async flushCandidates(): Promise<void> {
    const pc = this.pc;
    if (!pc || !pc.remoteDescription) return;
    const queued = this.pendingCandidates;
    this.pendingCandidates = [];
    for (const candidate of queued) {
      try {
        await pc.addIceCandidate(candidate);
      } catch {
        // Candidate from an older generation; drop.
      }
    }
  }

  private onTerminal(data: Record<string, unknown>, reason: string): void {
    const current = this.matchesCall(data);
    if (!current) return;
    this.finishLocally(reason, current);
  }

  private onHangup(data: Record<string, unknown>): void {
    const current = this.matchesCall(data);
    if (!current) return;
    const rawReason = str(data.reason);
    let reason = rawReason === "other_device_accepted" ? "other_device_accepted" : "hangup";
    if (current.name === "ringing" && reason === "hangup") reason = "cancelled";
    this.finishLocally(reason, current);
  }

  hasVideoTrack(): boolean {
    return Boolean(this.localStream?.getVideoTracks().some(isVideoTrack));
  }

  dispose(): void {
    if (this.disposed) return;
    this.disposed = true;
    this.unsub();
    this.cleanup();
    this.setState({ name: "idle" });
  }
}

export function createDefaultCallManager(handlers?: {
  onStateChange?: (state: CallState) => void;
  onNotice?: (message: string) => void;
  onStreamsChange?: (local: MediaStream | null, remote: MediaStream | null) => void;
}): CallManager {
  return new CallManager({
    realtime: getRealtimeClient(),
    getIce: () => callApi.ice(),
    createPeerConnection: (config) => new RTCPeerConnection(config) as unknown as PeerConnectionLike,
    getMediaDevices: () => navigator.mediaDevices,
    createCallId: nextId,
    now: () => Date.now(),
    ...handlers
  });
}
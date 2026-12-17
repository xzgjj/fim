import type { Frame } from "@/types";

export class FrameDecodeError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "FrameDecodeError";
  }
}

/** Encodes a frame envelope matching pkg/wsproto.Frame. */
export function encodeFrame(frame: Frame): string {
  return JSON.stringify(frame);
}

/** Decodes and validates an incoming WebSocket text payload. */
export function decodeFrame(raw: unknown): Frame {
  if (typeof raw !== "string") throw new FrameDecodeError("frame payload is not text");
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    throw new FrameDecodeError("frame is not valid JSON");
  }
  if (!parsed || typeof parsed !== "object") throw new FrameDecodeError("frame must be an object");
  const candidate = parsed as Record<string, unknown>;
  if (typeof candidate.cmd !== "string" || candidate.cmd.length === 0) {
    throw new FrameDecodeError("frame.cmd missing");
  }
  if (typeof candidate.ts !== "number") throw new FrameDecodeError("frame.ts missing");
  const frame: Frame = { cmd: candidate.cmd, ts: candidate.ts };
  if (typeof candidate.reqId === "string") frame.reqId = candidate.reqId;
  if (typeof candidate.sid === "number") frame.sid = candidate.sid;
  if (candidate.data !== undefined) frame.data = candidate.data;
  return frame;
}
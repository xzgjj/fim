import { t } from "@/i18n/locales";

export interface VoiceRecordingResult {
  blob: Blob;
  duration: number;
  mime: string;
  filename: string;
}

export interface VoiceRecordingHandle {
  stop: () => void;
  cancel: () => void;
  result: Promise<VoiceRecordingResult>;
}

export class VoiceCancelledError extends Error {
  constructor() {
    super(t("录音已取消"));
    this.name = "VoiceCancelledError";
  }
}

const MIME_PREFERENCE = ["audio/webm;codecs=opus", "audio/webm", "audio/mp4", "audio/ogg;codecs=opus", "audio/ogg"];

/** Picks the first MediaRecorder MIME type supported by the current browser. */
export function pickAudioMimeType(isSupported: (mime: string) => boolean): string {
  return MIME_PREFERENCE.find((mime) => isSupported(mime)) ?? "";
}

export function extensionForMime(mime: string): string {
  if (mime.startsWith("audio/mp4")) return "m4a";
  if (mime.startsWith("audio/ogg")) return "ogg";
  if (mime.startsWith("audio/wav") || mime.startsWith("audio/x-wav")) return "wav";
  return "webm";
}

/** Maps getUserMedia/MediaRecorder failures to user-facing permission/device copy. */
export function mapMediaError(err: unknown): string {
  const name = err && typeof err === "object" ? (err as { name?: unknown }).name : undefined;
  if (name === "NotAllowedError" || name === "SecurityError") {
    return t("请在浏览器设置中允许使用麦克风/摄像头");
  }
  if (name === "NotFoundError" || name === "DevicesNotFoundError") return t("未检测到可用的麦克风或摄像头");
  if (name === "NotReadableError") return t("麦克风或摄像头被其他程序占用");
  if (name === "NotSupportedError") return t("当前环境不支持音视频通话");
  if (err instanceof Error && err.message) return err.message;
  return t("无法访问麦克风或摄像头");
}

function stopTracks(stream: MediaStream): void {
  stream.getTracks().forEach((track) => {
    try {
      track.stop();
    } catch {
      // Track may already be ended; releasing is best-effort.
    }
  });
}

/**
 * Starts recording with MediaRecorder, auto-stopping at maxSeconds.
 * Cancelling releases all microphone tracks and rejects `result` without producing a file.
 */
export async function startVoiceRecording(maxSeconds: number): Promise<VoiceRecordingHandle> {
  const limit = Math.max(1, Math.floor(maxSeconds));
  const mediaDevices = navigator.mediaDevices;
  if (!mediaDevices || typeof mediaDevices.getUserMedia !== "function") {
    throw new Error(t("当前环境不支持录音"));
  }
  const stream = await mediaDevices.getUserMedia({ audio: true });
  try {
    if (typeof MediaRecorder === "undefined") throw new Error(t("当前浏览器不支持录音"));
    const mime = pickAudioMimeType((m) => MediaRecorder.isTypeSupported(m));
    const recorder = new MediaRecorder(stream, mime ? { mimeType: mime } : undefined);
    const chunks: Blob[] = [];
    const startedAt = Date.now();
    let cancelled = false;
    let finished = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let settle: (err?: unknown) => void = () => undefined;

    const clearTimer = (): void => {
      if (timer !== undefined) clearTimeout(timer);
      timer = undefined;
    };

    const result = new Promise<VoiceRecordingResult>((resolve, reject) => {
      const finish = (err?: unknown): void => {
        if (finished) return;
        finished = true;
        clearTimer();
        stopTracks(stream);
        if (err) {
          reject(err);
          return;
        }
        if (cancelled) {
          reject(new VoiceCancelledError());
          return;
        }
        const elapsed = Math.round((Date.now() - startedAt) / 1000);
        const duration = Math.max(1, Math.min(limit, elapsed));
        const type = mime || recorder.mimeType || "audio/webm";
        const blob = new Blob(chunks, { type });
        resolve({ blob, duration, mime: type, filename: `voice-${Date.now()}.${extensionForMime(type)}` });
      };
      settle = finish;
      recorder.ondataavailable = (event: BlobEvent) => {
        if (event.data && event.data.size > 0) chunks.push(event.data);
      };
      recorder.onstop = () => finish();
      recorder.onerror = (event: Event) => {
        const error = (event as unknown as { error?: unknown }).error;
        finish(error instanceof Error ? error : new Error(t("录音失败")));
      };
      recorder.start();
      timer = setTimeout(() => {
        if (!cancelled && recorder.state !== "inactive") recorder.stop();
      }, limit * 1000);
    });

    const stopOrSettle = (): void => {
      try {
        if (recorder.state !== "inactive") {
          recorder.stop();
          return;
        }
      } catch (err) {
        settle(err);
        return;
      }
      settle();
    };

    return {
      stop: () => {
        if (finished || cancelled) return;
        clearTimer();
        stopOrSettle();
      },
      cancel: () => {
        if (finished) return;
        cancelled = true;
        clearTimer();
        stopTracks(stream);
        stopOrSettle();
      },
      result
    };
  } catch (err) {
    stopTracks(stream);
    throw err;
  }
}
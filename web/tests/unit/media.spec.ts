import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { fileApi } from "@/api/file";
import { runtime } from "@/config/runtime";
import { MediaUrlError, MediaUrlResolver } from "@/media/mediaUrl";
import { probeImage, probeVideo } from "@/media/probe";
import {
  UploadCancelledError,
  isUploadCancelled,
  mapUploadError,
  uploadMedia,
  validateLocalFile
} from "@/media/uploader";
import {
  VoiceCancelledError,
  extensionForMime,
  mapMediaError,
  pickAudioMimeType,
  startVoiceRecording
} from "@/media/voiceRecorder";
import type { UploadResult } from "@/types";
import { ApiError, ErrorCode, errorMessage } from "@/utils/error";

vi.mock("@/api/file", () => ({
  fileApi: {
    upload: vi.fn(),
    getAccess: vi.fn(),
    deleteFile: vi.fn()
  }
}));

vi.mock("@/api/call", () => ({ callApi: { ice: vi.fn() } }));

function uploadResult(overrides?: Partial<UploadResult>): UploadResult {
  return {
    fileId: 42,
    name: "a.png",
    size: 3,
    mime: "image/png",
    category: 1,
    url: "https://oss.test/42",
    expiresAt: 1_800_000_000_000,
    ...overrides
  };
}

function fakeStream(kinds: string[]): { stream: MediaStream; tracks: Array<{ kind: string; stop: ReturnType<typeof vi.fn> }> } {
  const tracks = kinds.map((kind) => ({ kind, stop: vi.fn() }));
  const stream = {
    getTracks: () => tracks,
    getAudioTracks: () => tracks.filter((t) => t.kind === "audio"),
    getVideoTracks: () => tracks.filter((t) => t.kind === "video")
  } as unknown as MediaStream;
  return { stream, tracks };
}

describe("media uploader", () => {
  beforeEach(() => {
    vi.mocked(fileApi.upload).mockReset();
  });

  it("validates local size before uploading", () => {
    expect(validateLocalFile(new Blob(["x"]))).toBeUndefined();
    expect(validateLocalFile(new Blob([]))).toBe("不能上传空文件");
    const big = { size: runtime.file.maxSize + 1 } as Blob;
    expect(validateLocalFile(big)).toBe("文件大小超出限制，请压缩后发送");
    expect(validateLocalFile(big, "video")).toBeUndefined();
    expect(validateLocalFile({ size: runtime.file.videoMaxSize + 1 } as Blob, "video")).toBe(
      "视频大小超出限制，请压缩后发送"
    );
    expect(mapUploadError(new ApiError(ErrorCode.FILE_TOO_LARGE))).toBe("文件大小超出限制");
    expect(mapUploadError(new ApiError(ErrorCode.FILE_TYPE_NOT_ALLOWED))).toBe("不支持的文件类型");
    expect(mapUploadError(new ApiError(ErrorCode.UPLOAD_FAILED))).toBe("上传失败，请重试");
    expect(mapUploadError(new ApiError(ErrorCode.FORBIDDEN))).toBe(errorMessage(ErrorCode.FORBIDDEN));
    expect(mapUploadError(new Error("boom"))).toBe("上传失败，请重试");
    expect(errorMessage(ErrorCode.FILE_TOO_LARGE)).toBe("文件大小超出限制");
    expect(errorMessage(ErrorCode.FILE_TYPE_NOT_ALLOWED)).toBe("不支持的文件类型");
    expect(errorMessage(ErrorCode.UPLOAD_FAILED)).toBe("上传失败，请重试");
  });

  it("forwards progress and category to the REST endpoint", async () => {
    const result = uploadResult();
    vi.mocked(fileApi.upload).mockResolvedValue(result);
    const onProgress = vi.fn();
    const got = await uploadMedia({
      file: new Blob(["abc"], { type: "image/png" }),
      filename: "a.png",
      category: 1,
      onProgress
    });
    expect(got).toEqual(result);
    const args = vi.mocked(fileApi.upload).mock.calls[0]!;
    expect(args[1]).toBe("a.png");
    expect(args[2]).toBe(1);
    args[3]?.onProgress?.(50);
    expect(onProgress).toHaveBeenCalledWith(50);
  });

  it("rejects oversized files without calling the API", async () => {
    await expect(
      uploadMedia({ file: { size: runtime.file.maxSize + 1 } as Blob, filename: "x", category: 2 })
    ).rejects.toThrow("文件大小超出限制");
    expect(fileApi.upload).not.toHaveBeenCalled();
  });

  it("maps business errors and cancellations", async () => {
    vi.mocked(fileApi.upload).mockRejectedValueOnce(new ApiError(ErrorCode.FILE_TYPE_NOT_ALLOWED));
    await expect(uploadMedia({ file: new Blob(["x"]), filename: "x.exe", category: 2 })).rejects.toThrow(
      "不支持的文件类型"
    );
    vi.mocked(fileApi.upload).mockRejectedValueOnce(Object.assign(new Error("cancel"), { name: "CanceledError" }));
    await expect(uploadMedia({ file: new Blob(["x"]), filename: "x", category: 2 })).rejects.toBeInstanceOf(
      UploadCancelledError
    );
    expect(isUploadCancelled(new UploadCancelledError())).toBe(true);
    expect(isUploadCancelled({ code: "ERR_CANCELED" })).toBe(true);
    expect(isUploadCancelled(new Error("x"))).toBe(false);
  });
});

describe("MediaUrlResolver", () => {
  it("caches until near expiry and refreshes once", async () => {
    let now = 1_000_000;
    const getAccess = vi.fn(async (fileId: number) => ({
      fileId,
      url: `https://oss.test/${fileId}?t=${now}`,
      expiresAt: now + 60_000
    }));
    const resolver = new MediaUrlResolver({ getAccess, now: () => now, skewMs: () => 5_000 });
    const first = await resolver.resolve(7);
    expect(first).toBe("https://oss.test/7?t=1000000");
    expect(await resolver.resolve(7)).toBe(first);
    expect(getAccess).toHaveBeenCalledTimes(1);
    expect(resolver.isExpired(7)).toBe(false);
    now += 56_000;
    expect(resolver.isExpired(7)).toBe(true);
    const second = await resolver.resolve(7);
    expect(second).toBe("https://oss.test/7?t=1056000");
    expect(getAccess).toHaveBeenCalledTimes(2);
  });

  it("refreshes at most once per failed URL and surfaces errors", async () => {
    let n = 0;
    const getAccess = vi.fn(async () => {
      n += 1;
      if (n >= 3 && n <= 4) throw new Error("network");
      return { fileId: 1, url: `https://oss.test/${n}`, expiresAt: 9_999_999_999_999 };
    });
    const resolver = new MediaUrlResolver({ getAccess, now: () => 0, skewMs: () => 0 });
    expect(await resolver.resolve(1)).toBe("https://oss.test/1");
    expect(await resolver.refreshOnce(1, "https://oss.test/1")).toBe("https://oss.test/2");
    expect(await resolver.refreshOnce(1, "https://oss.test/1")).toBeNull();
    expect(getAccess).toHaveBeenCalledTimes(2);
    await expect(resolver.refreshOnce(1, "https://oss.test/2")).rejects.toBeInstanceOf(MediaUrlError);
    await expect(resolver.resolve(1, { force: true })).rejects.toBeInstanceOf(MediaUrlError);
    await expect(resolver.resolve(1)).resolves.toBe("https://oss.test/2");
    resolver.clear();
    expect(resolver.isExpired(1)).toBe(true);
  });
});

describe("media probing", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("reads image dimensions through createImageBitmap when available", async () => {
    const close = vi.fn();
    vi.stubGlobal("createImageBitmap", vi.fn(async () => ({ width: 320, height: 200, close })));
    await expect(probeImage(new Blob(["img"]))).resolves.toEqual({ width: 320, height: 200 });
    expect(close).toHaveBeenCalled();
  });

  it("falls back to an <img> probe and rejects on error", async () => {
    vi.stubGlobal("createImageBitmap", undefined);
    Object.defineProperty(URL, "createObjectURL", {
      configurable: true,
      writable: true,
      value: vi.fn(() => "blob:mock-image")
    });
    Object.defineProperty(URL, "revokeObjectURL", {
      configurable: true,
      writable: true,
      value: vi.fn()
    });
    const OriginalImage = (globalThis as { Image?: unknown }).Image;
    class FakeImage {
      onload: (() => void) | null = null;
      onerror: (() => void) | null = null;
      naturalWidth = 640;
      naturalHeight = 480;
      set src(_value: string) {
        queueMicrotask(() => this.onload?.());
      }
    }
    vi.stubGlobal("Image", FakeImage);
    await expect(probeImage(new Blob(["img"]))).resolves.toEqual({ width: 640, height: 480 });
    class BrokenImage {
      onload: (() => void) | null = null;
      onerror: (() => void) | null = null;
      set src(_value: string) {
        queueMicrotask(() => this.onerror?.());
      }
    }
    vi.stubGlobal("Image", BrokenImage);
    await expect(probeImage(new Blob(["bad"]))).rejects.toThrow("图片解析失败");
    vi.stubGlobal("Image", OriginalImage);
  });
});

class FakeMediaRecorder {
  static instances: FakeMediaRecorder[] = [];
  static isTypeSupported = vi.fn((mime: string) => mime === "audio/webm;codecs=opus");
  state = "inactive";
  mimeType = "";
  ondataavailable: ((event: { data: Blob }) => void) | null = null;
  onstop: (() => void) | null = null;
  onerror: ((event: unknown) => void) | null = null;

  constructor(public stream: MediaStream, public options?: { mimeType?: string }) {
    this.mimeType = options?.mimeType ?? "audio/webm";
    FakeMediaRecorder.instances.push(this);
  }

  start(): void {
    this.state = "recording";
  }

  stop(): void {
    this.state = "inactive";
    this.ondataavailable?.({ data: new Blob(["voice"], { type: this.mimeType }) });
    this.onstop?.();
  }
}

describe("voice recorder", () => {
  const getUserMedia = vi.fn();
  const hadMediaDevices = Object.prototype.hasOwnProperty.call(navigator, "mediaDevices");

  beforeEach(() => {
    FakeMediaRecorder.instances = [];
    FakeMediaRecorder.isTypeSupported.mockClear();
    vi.stubGlobal("MediaRecorder", FakeMediaRecorder);
    getUserMedia.mockReset();
    Object.defineProperty(navigator, "mediaDevices", {
      configurable: true,
      value: { getUserMedia }
    });
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
    if (!hadMediaDevices) {
      // Remove the test-installed stub so other suites see the original jsdom shape.
      delete (navigator as unknown as { mediaDevices?: unknown }).mediaDevices;
    }
  });

  it("picks supported mime types and maps errors", () => {
    expect(pickAudioMimeType((m) => m === "audio/mp4")).toBe("audio/mp4");
    expect(pickAudioMimeType(() => false)).toBe("");
    expect(extensionForMime("audio/webm;codecs=opus")).toBe("webm");
    expect(extensionForMime("audio/mp4")).toBe("m4a");
    expect(extensionForMime("audio/ogg;codecs=opus")).toBe("ogg");
    expect(mapMediaError({ name: "NotAllowedError" })).toBe("请在浏览器设置中允许使用麦克风/摄像头");
    expect(mapMediaError({ name: "NotFoundError" })).toBe("未检测到可用的麦克风或摄像头");
    expect(mapMediaError({ name: "NotReadableError" })).toBe("麦克风或摄像头被其他程序占用");
    expect(mapMediaError({ name: "NotSupportedError" })).toBe("当前环境不支持音视频通话");
    expect(mapMediaError(new Error("boom"))).toBe("boom");
    expect(mapMediaError({})).toBe("无法访问麦克风或摄像头");
  });

  it("records, stops and reports rounded duration plus filename", async () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-12-17T00:00:00Z"));
    const { stream, tracks } = fakeStream(["audio"]);
    getUserMedia.mockResolvedValue(stream);
    const handle = await startVoiceRecording(10);
    expect(getUserMedia).toHaveBeenCalledWith({ audio: true });
    expect(FakeMediaRecorder.instances[0]?.options).toEqual({ mimeType: "audio/webm;codecs=opus" });
    vi.advanceTimersByTime(2500);
    handle.stop();
    const result = await handle.result;
    expect(result.duration).toBe(3);
    expect(result.mime).toBe("audio/webm;codecs=opus");
    expect(result.filename.endsWith(".webm")).toBe(true);
    expect(result.blob.size).toBeGreaterThan(0);
    expect(tracks[0]?.stop).toHaveBeenCalled();
  });

  it("auto-stops at maxSeconds", async () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-12-17T00:00:00Z"));
    const { stream, tracks } = fakeStream(["audio"]);
    getUserMedia.mockResolvedValue(stream);
    const handle = await startVoiceRecording(2);
    vi.advanceTimersByTime(2000);
    const result = await handle.result;
    expect(result.duration).toBe(2);
    expect(tracks[0]?.stop).toHaveBeenCalled();
  });

  it("releases tracks and rejects when cancelled", async () => {
    vi.useFakeTimers();
    const { stream, tracks } = fakeStream(["audio"]);
    getUserMedia.mockResolvedValue(stream);
    const handle = await startVoiceRecording(5);
    handle.cancel();
    await expect(handle.result).rejects.toBeInstanceOf(VoiceCancelledError);
    expect(tracks[0]?.stop).toHaveBeenCalled();
    vi.advanceTimersByTime(10_000);
    expect(FakeMediaRecorder.instances[0]?.state).toBe("inactive");
  });

  it("rejects when the browser denies microphone permission", async () => {
    getUserMedia.mockRejectedValue({ name: "NotAllowedError" });
    await expect(startVoiceRecording(5)).rejects.toMatchObject({ name: "NotAllowedError" });
  });
});
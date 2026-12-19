import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import Composer from "@/components/Composer.vue";
import { runtime } from "@/config/runtime";
import { startVoiceRecording, type VoiceRecordingHandle, type VoiceRecordingResult } from "@/media/voiceRecorder";

vi.mock("@/media/voiceRecorder", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/media/voiceRecorder")>();
  return { ...actual, startVoiceRecording: vi.fn() };
});

function deferredResult(): { promise: Promise<VoiceRecordingResult>; resolve: (value: VoiceRecordingResult) => void } {
  let resolveFn: (value: VoiceRecordingResult) => void = () => undefined;
  const promise = new Promise<VoiceRecordingResult>((resolve) => {
    resolveFn = resolve;
  });
  return { promise, resolve: resolveFn };
}

function fileInputEvent(wrapper: ReturnType<typeof mount>, testId: string, file: File): Promise<void> {
  return fileInputEventList(wrapper, testId, [file]);
}

function fileInputEventList(wrapper: ReturnType<typeof mount>, testId: string, files: File[]): Promise<void> {
  const input = wrapper.find(`[data-testid="${testId}"]`);
  Object.defineProperty(input.element, "files", { value: files, configurable: true });
  return input.trigger("change");
}

const originalCreateObjectURL = URL.createObjectURL;
const originalRevokeObjectURL = URL.revokeObjectURL;

beforeEach(() => {
  vi.mocked(startVoiceRecording).mockReset();
  Object.defineProperty(URL, "createObjectURL", {
    configurable: true,
    writable: true,
    value: vi.fn(() => "blob:mock-audio")
  });
  Object.defineProperty(URL, "revokeObjectURL", {
    configurable: true,
    writable: true,
    value: vi.fn()
  });
});

afterEach(() => {
  Object.defineProperty(URL, "createObjectURL", {
    configurable: true,
    writable: true,
    value: originalCreateObjectURL
  });
  Object.defineProperty(URL, "revokeObjectURL", {
    configurable: true,
    writable: true,
    value: originalRevokeObjectURL
  });
});

describe("Composer media entry points", () => {
  it("renders image/file/voice/video buttons, sends files and dials video instead of picking a local video", async () => {
    const wrapper = mount(Composer, { props: { disabled: false } });
    expect(wrapper.find('[data-testid="composer-image"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="composer-file"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="composer-voice"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="composer-video"]').exists()).toBe(true);

    const file = new File(["abc"], "note.txt", { type: "text/plain" });
    await fileInputEvent(wrapper, "composer-file-input", file);
    const payload = wrapper.emitted("media")?.[0]?.[0] as { kind: string; file: File };
    expect(payload.kind).toBe("file");
    expect(payload.file.name).toBe("note.txt");

    const image = new File(["img"], "a.png", { type: "image/png" });
    await fileInputEvent(wrapper, "composer-image-input", image);
    expect((wrapper.emitted("media")?.[1]?.[0] as { kind: string }).kind).toBe("image");

    // Video clips go through the file entry and keep the video bubble.
    const video = new File(["vid"], "v.mp4", { type: "video/mp4" });
    await fileInputEvent(wrapper, "composer-file-input", video);
    expect((wrapper.emitted("media")?.[2]?.[0] as { kind: string }).kind).toBe("video");

    // The video tool is a call entry: it never opens a file picker.
    expect(wrapper.find('[data-testid="composer-video-input"]').exists()).toBe(false);
    await wrapper.find('[data-testid="composer-video"]').trigger("click");
    expect(wrapper.emitted("video-call")).toHaveLength(1);
    expect(wrapper.emitted("media")).toHaveLength(3);
  });

  it("disables the video call tool when the conversation cannot start a 1v1 call", async () => {
    const wrapper = mount(Composer, { props: { disabled: false, videoCallEnabled: false } });
    const button = wrapper.find('[data-testid="composer-video"]');
    expect(button.attributes("disabled")).toBeDefined();
    await button.trigger("click");
    expect(wrapper.emitted("video-call")).toBeUndefined();
  });

  it("emits multiple files in order and enforces the 20-file send limit", async () => {
    const wrapper = mount(Composer, { props: { disabled: false } });
    const files = [
      new File(["doc"], "报告.docx", { type: "application/vnd.openxmlformats-officedocument.wordprocessingml.document" }),
      new File(["md"], "说明.md", { type: "text/markdown" }),
      new File(["vid"], "clip.mov", { type: "" })
    ];
    await fileInputEventList(wrapper, "composer-file-input", files);
    const emitted = wrapper.emitted("media") ?? [];
    expect(emitted).toHaveLength(3);
    expect(emitted.map((entry) => (entry[0] as { kind: string }).kind)).toEqual(["file", "file", "video"]);
    expect((emitted[2]?.[0] as { file: File }).file.name).toBe("clip.mov");
    expect(wrapper.find('[data-testid="composer-file-input"]').attributes("multiple")).toBeDefined();
    expect(wrapper.find('[data-testid="composer-image-input"]').attributes("accept")).toContain(".heic");
    const fileAccept = wrapper.find('[data-testid="composer-file-input"]').attributes("accept") ?? "";
    for (const ext of [".doc", ".docx", ".xls", ".xlsx", ".ppt", ".pptx", ".pdf", ".md", ".html", ".exe", ".rar", ".7z", ".mp3", ".wav"]) {
      expect(fileAccept).toContain(ext);
    }

    const many = Array.from({ length: runtime.file.maxCount + 1 }, (_, index) => new File(["x"], `f${index}.txt`));
    await fileInputEventList(wrapper, "composer-file-input", many);
    expect(wrapper.find('[data-testid="composer-hint"]').text()).toBe("一次最多发送 20 个文件，请打包压缩后发送");
    expect(wrapper.emitted("media")).toHaveLength(3);
  });

  it("allows videos up to videoMaxSize and rejects larger videos with compression hint", async () => {
    const wrapper = mount(Composer, { props: { disabled: false } });
    const video = new File(["v"], "large.mp4", { type: "video/mp4" });
    Object.defineProperty(video, "size", { value: runtime.file.maxSize + 1 });
    await fileInputEvent(wrapper, "composer-file-input", video);
    expect(wrapper.find('[data-testid="composer-hint"]').text()).not.toContain("超出");
    expect(wrapper.emitted("media")).toHaveLength(1);

    const tooHuge = new File(["v"], "huge.mp4", { type: "video/mp4" });
    Object.defineProperty(tooHuge, "size", { value: runtime.file.videoMaxSize + 1 });
    await fileInputEvent(wrapper, "composer-file-input", tooHuge);
    expect(wrapper.find('[data-testid="composer-hint"]').text()).toBe("视频大小超出限制，请压缩后发送");
    expect(wrapper.emitted("media")).toHaveLength(1);
  });

  it("rejects oversized files locally before emitting", async () => {
    const wrapper = mount(Composer, { props: { disabled: false } });
    const huge = new File(["x"], "huge.bin");
    Object.defineProperty(huge, "size", { value: runtime.file.maxSize + 1 });
    await fileInputEvent(wrapper, "composer-file-input", huge);
    expect(wrapper.find('[data-testid="composer-hint"]').text()).toBe("文件大小超出限制，请压缩后发送");
    expect(wrapper.emitted("media")).toBeUndefined();
  });

  it("records voice via dialog and emits blob with filename and duration", async () => {
    const deferred = deferredResult();
    const handle: VoiceRecordingHandle = {
      stop: vi.fn(),
      cancel: vi.fn(),
      result: deferred.promise
    };
    vi.mocked(startVoiceRecording).mockResolvedValue(handle);
    const wrapper = mount(Composer, { props: { disabled: false } });
    await wrapper.find('[data-testid="composer-voice"]').trigger("click");
    await flushPromises();
    expect(startVoiceRecording).toHaveBeenCalledWith(runtime.voice.maxDuration);
    expect(wrapper.find('[data-testid="voice-dialog"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="voice-timer"]').text()).toContain(`${runtime.voice.maxDuration}s`);

    const blob = new Blob(["voice"], { type: "audio/webm" });
    deferred.resolve({ blob, duration: 4, mime: "audio/webm", filename: "voice-1.webm" });
    await flushPromises();
    expect(wrapper.find('[data-testid="voice-preview"]').exists()).toBe(true);
    await wrapper.find('[data-testid="voice-send"]').trigger("click");
    expect(wrapper.emitted("voice")?.[0]?.[0]).toEqual({ blob, filename: "voice-1.webm", duration: 4 });
    expect(wrapper.find('[data-testid="voice-dialog"]').exists()).toBe(false);
  });

  it("cancels recording, releases tracks and shows permission errors with retry", async () => {
    const handle: VoiceRecordingHandle = {
      stop: vi.fn(),
      cancel: vi.fn(),
      result: new Promise<VoiceRecordingResult>(() => undefined)
    };
    vi.mocked(startVoiceRecording).mockResolvedValueOnce(handle);
    const wrapper = mount(Composer, { props: { disabled: false } });
    await wrapper.find('[data-testid="composer-voice"]').trigger("click");
    await flushPromises();
    await wrapper.find('[data-testid="voice-cancel"]').trigger("click");
    expect(handle.cancel).toHaveBeenCalled();
    expect(wrapper.find('[data-testid="voice-dialog"]').exists()).toBe(false);

    vi.mocked(startVoiceRecording).mockRejectedValueOnce({ name: "NotAllowedError" });
    await wrapper.find('[data-testid="composer-voice"]').trigger("click");
    await flushPromises();
    expect(wrapper.find('[data-testid="voice-error"]').text()).toBe("请在浏览器设置中允许使用麦克风/摄像头");

    const retry = deferredResult();
    vi.mocked(startVoiceRecording).mockResolvedValueOnce({ stop: vi.fn(), cancel: vi.fn(), result: retry.promise });
    await wrapper.find('[data-testid="voice-retry"]').trigger("click");
    await flushPromises();
    expect(startVoiceRecording).toHaveBeenCalledTimes(3);
    expect(wrapper.find('[data-testid="voice-timer"]').exists()).toBe(true);
    await wrapper.find('[data-testid="voice-cancel"]').trigger("click");
  });

  it("stops recording from the dialog and revokes previews on close", async () => {
    const deferred = deferredResult();
    const handle: VoiceRecordingHandle = { stop: vi.fn(), cancel: vi.fn(), result: deferred.promise };
    vi.mocked(startVoiceRecording).mockResolvedValue(handle);
    const wrapper = mount(Composer, { props: { disabled: false } });
    await wrapper.find('[data-testid="composer-voice"]').trigger("click");
    await flushPromises();
    await wrapper.find('[data-testid="voice-stop"]').trigger("click");
    expect(handle.stop).toHaveBeenCalled();
    deferred.resolve({ blob: new Blob(["v"]), duration: 2, mime: "audio/webm", filename: "voice-2.webm" });
    await flushPromises();
    await wrapper.find('[data-testid="voice-record-again"]').trigger("click");
    await flushPromises();
    expect(startVoiceRecording).toHaveBeenCalledTimes(2);
    await wrapper.find('[data-testid="voice-cancel"]').trigger("click");
    expect(wrapper.emitted("voice")).toBeUndefined();
  });

  it("shows the reply target and lets the user cancel quoting", async () => {
    const wrapper = mount(Composer, {
      props: { disabled: false, replyTo: { label: "原始消息" } }
    });
    expect(wrapper.find('[data-testid="composer-reply"]').text()).toContain("原始消息");
    await wrapper.find('[data-testid="cancel-reply"]').trigger("click");
    expect(wrapper.emitted("cancel-reply")).toHaveLength(1);
  });
});
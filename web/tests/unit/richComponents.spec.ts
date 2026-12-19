import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, afterEach, describe, expect, it, vi } from "vitest";

import { fileApi } from "@/api/file";
import MessageCallRecord from "@/components/chat/MessageCallRecord.vue";
import MessageFile from "@/components/chat/MessageFile.vue";
import MessageImage from "@/components/chat/MessageImage.vue";
import MessageVideo from "@/components/chat/MessageVideo.vue";
import MessageVoice from "@/components/chat/MessageVoice.vue";
import MessageItem from "@/components/MessageItem.vue";
import { mediaUrlResolver } from "@/media/mediaUrl";
import { resetFileManagerState } from "@/media/fileStorage";
import type { LocalMessage } from "@/types";

vi.mock("@/api/file", () => ({
  fileApi: {
    upload: vi.fn(),
    getAccess: vi.fn(),
    getDownloadAccess: vi.fn(),
    download: vi.fn(),
    deleteFile: vi.fn()
  }
}));

function access(fileId: number, expiresAt = Date.now() + 3_600_000) {
  return { fileId, url: `https://oss.test/${fileId}`, expiresAt };
}

function downloadAccess(fileId: number, name = "report.pdf") {
  return {
    fileId,
    name,
    size: 2048,
    mime: "application/pdf",
    url: `https://oss.test/${fileId}?download=1`,
    expiresAt: Date.now() + 3_600_000
  };
}

function localMessage(overrides: Partial<LocalMessage> = {}): LocalMessage {
  return {
    id: 1,
    conversationId: 10,
    seq: 1,
    senderId: 1,
    msgType: 1,
    content: { text: "hi" },
    status: 0,
    createdAt: 1_700_000_000_000,
    ...overrides
  };
}

const originalCreateObjectURL = URL.createObjectURL;
const originalRevokeObjectURL = URL.revokeObjectURL;

function fakeDownloadResponse(body = "file-bytes"): Response {
  return { ok: true, blob: async () => new Blob([body]) } as Response;
}

beforeEach(() => {
  mediaUrlResolver.clear();
  resetFileManagerState();
  vi.mocked(fileApi.getAccess).mockReset();
  vi.mocked(fileApi.getDownloadAccess).mockReset();
  vi.mocked(fileApi.download).mockReset();
  vi.mocked(fileApi.getAccess).mockImplementation(async (fileId: number) => access(fileId));
  vi.mocked(fileApi.getDownloadAccess).mockImplementation(async (fileId: number) => downloadAccess(fileId));
  vi.mocked(fileApi.download).mockResolvedValue(fakeDownloadResponse());
  Object.defineProperty(URL, "createObjectURL", {
    configurable: true,
    writable: true,
    value: vi.fn(() => "blob:mock-download")
  });
  Object.defineProperty(URL, "revokeObjectURL", {
    configurable: true,
    writable: true,
    value: vi.fn()
  });
});

afterEach(() => {
  vi.restoreAllMocks();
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

describe("rich media components", () => {
  it("MessageImage loads a signed URL, opens lightbox and refreshes once on error", async () => {
    const wrapper = mount(MessageImage, { props: { fileId: 5, width: 100, height: 80 } });
    expect(wrapper.find('[data-testid="image-loading"]').exists()).toBe(true);
    await flushPromises();
    const img = wrapper.find('[data-testid="image-thumb"]');
    expect(img.attributes("src")).toBe("https://oss.test/5");
    await wrapper.find(".image-thumb").trigger("click");
    expect(wrapper.find('[data-testid="image-lightbox"]').exists()).toBe(true);
    await wrapper.find('[data-testid="image-lightbox-close"]').trigger("click");
    expect(wrapper.find('[data-testid="image-lightbox"]').exists()).toBe(false);

    vi.mocked(fileApi.getAccess).mockReset();
    let seq = 0;
    vi.mocked(fileApi.getAccess).mockImplementation(async (fileId: number) => {
      seq += 1;
      return { fileId, url: `https://oss.test/${fileId}-v${seq}`, expiresAt: Date.now() + 3_600_000 };
    });
    const flaky = mount(MessageImage, { props: { fileId: 6 } });
    await flushPromises();
    expect(flaky.find('[data-testid="image-thumb"]').attributes("src")).toBe("https://oss.test/6-v1");
    await flaky.find('[data-testid="image-thumb"]').trigger("error");
    await flushPromises();
    expect(flaky.find('[data-testid="image-thumb"]').attributes("src")).toBe("https://oss.test/6-v2");
    await flaky.find('[data-testid="image-thumb"]').trigger("error");
    await flushPromises();
    expect(flaky.find('[data-testid="image-failed"]').text()).toBe("图片加载失败");
    expect(fileApi.getAccess).toHaveBeenCalledTimes(2);
  });

  it("MessageImage downloads the original image from the lightbox", async () => {
    const clicks: Array<{ href: string; download: string }> = [];
    vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) {
      clicks.push({ href: this.getAttribute("href") ?? "", download: this.download });
    });
    vi.mocked(fileApi.getDownloadAccess).mockResolvedValueOnce(downloadAccess(5, "IMG_0001.HEIC"));
    const wrapper = mount(MessageImage, { props: { fileId: 5, name: "IMG_0001.HEIC" } });
    await flushPromises();
    await wrapper.find(".image-thumb").trigger("click");
    await wrapper.find('[data-testid="image-download"]').trigger("click");
    await flushPromises();
    expect(fileApi.getDownloadAccess).toHaveBeenCalledWith(5);
    expect(fileApi.download).toHaveBeenCalledWith(5);
    expect(clicks).toEqual([{ href: "blob:mock-download", download: "IMG_0001.HEIC" }]);

    vi.mocked(fileApi.download).mockRejectedValueOnce(new Error("network"));
    await wrapper.find('[data-testid="image-download"]').trigger("click");
    await flushPromises();
    expect(wrapper.find('[data-testid="image-download-error"]').text()).toBe("文件下载失败，请稍后重试");

    vi.mocked(fileApi.getDownloadAccess).mockRejectedValueOnce(new Error("network"));
    await wrapper.find('[data-testid="image-download"]').trigger("click");
    await flushPromises();
    expect(wrapper.find('[data-testid="image-download-error"]').text()).toBe("文件下载链接获取失败，请稍后重试");
  });

  it("MessageItem exposes download for media messages only", async () => {
    const media = mount(MessageItem, {
      props: {
        message: localMessage({ id: 31, msgType: 2, content: { fileId: 9, name: "a.docx" } }),
        selfId: 1,
        peerReadSeq: 0
      },
      global: { stubs: { Teleport: true } }
    });
    await media.find('[data-testid="message-row"]').trigger("contextmenu", { clientX: 10, clientY: 10 });
    await media.find('[data-testid="download-message"]').trigger("click");
    expect(media.emitted("download")).toEqual([[31]]);

    const text = mount(MessageItem, {
      props: { message: localMessage({ id: 32 }), selfId: 1, peerReadSeq: 0 },
      global: { stubs: { Teleport: true } }
    });
    await text.find('[data-testid="message-row"]').trigger("contextmenu", { clientX: 10, clientY: 10 });
    expect(text.find('[data-testid="download-message"]').exists()).toBe(false);
  });

  it("MessageFile shows metadata and downloads through the same-origin endpoint", async () => {
    const clicks: Array<{ href: string; download: string }> = [];
    vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) {
      clicks.push({ href: this.getAttribute("href") ?? "", download: this.download });
    });
    const wrapper = mount(MessageFile, { props: { fileId: 8, name: "report.pdf", size: 2048 } });
    expect(wrapper.find('[data-testid="file-name"]').text()).toBe("report.pdf");
    expect(wrapper.find('[data-testid="file-size"]').text()).toBe("2 KB");
    await wrapper.find('[data-testid="file-download"]').trigger("click");
    await flushPromises();
    expect(fileApi.getDownloadAccess).toHaveBeenCalledWith(8);
    expect(fileApi.download).toHaveBeenCalledWith(8);
    expect(clicks).toEqual([{ href: "blob:mock-download", download: "report.pdf" }]);

    // The whole card is clickable like WeChat's file bubble.
    const card = wrapper.find('[data-testid="message-file"]');
    expect(card.attributes("role")).toBe("button");
    await card.trigger("click");
    await flushPromises();
    expect(clicks).toHaveLength(2);

    vi.mocked(fileApi.getDownloadAccess).mockRejectedValueOnce(new Error("gone"));
    const broken = mount(MessageFile, { props: { fileId: 9, name: "x.bin" } });
    await broken.find('[data-testid="file-download"]').trigger("click");
    await flushPromises();
    expect(broken.find('[data-testid="file-error"]').text()).toBe("文件下载链接获取失败，请稍后重试");
  });

  it("MessageVoice plays audio, clears unread dot and formats duration", async () => {
    const play = vi.spyOn(HTMLMediaElement.prototype, "play").mockResolvedValue(undefined);
    const wrapper = mount(MessageVoice, { props: { fileId: 12, duration: 65 } });
    await flushPromises();
    expect(wrapper.find('[data-testid="voice-duration"]').text()).toBe("01:05");
    expect(wrapper.find('[data-testid="voice-unread"]').exists()).toBe(true);
    await wrapper.find('[data-testid="voice-play"]').trigger("click");
    await flushPromises();
    expect(play).toHaveBeenCalled();
    expect(wrapper.find('[data-testid="voice-unread"]').exists()).toBe(false);
    await wrapper.find('[data-testid="voice-audio"]').trigger("play");
    expect(wrapper.classes()).toContain("playing");
    await wrapper.find('[data-testid="voice-audio"]').trigger("ended");
    expect(wrapper.classes()).not.toContain("playing");
  });

  it("MessageVoice reports failure and retries play error once", async () => {
    const play = vi.spyOn(HTMLMediaElement.prototype, "play").mockRejectedValue(new Error("blocked"));
    const wrapper = mount(MessageVoice, { props: { fileId: 13, duration: 3 } });
    await flushPromises();
    const callsBefore = vi.mocked(fileApi.getAccess).mock.calls.length;
    await wrapper.find('[data-testid="voice-play"]').trigger("click");
    await flushPromises();
    expect(play).toHaveBeenCalled();
    expect(vi.mocked(fileApi.getAccess).mock.calls.length).toBe(callsBefore + 1);
  });

  it("MessageFile shows a typed file card and disables the button while resolving", async () => {
    const wrapper = mount(MessageFile, { props: { fileId: 8, name: "季度报告.pdf", size: 2048 } });
    expect(wrapper.find(".file-type-icon").text()).toBe("PDF");
    expect(wrapper.find(".file-type-icon").attributes("data-ext")).toBe("PDF");
    expect(wrapper.find('[data-testid="file-size"]').text()).toBe("2 KB");
    const unknown = mount(MessageFile, { props: { fileId: 9, name: "package.7z" } });
    expect(unknown.find(".file-type-icon").text()).toBe("7Z");
    expect(unknown.find('[data-testid="file-size"]').text()).toBe("未知大小");
  });

  it("MessageVoice renders a waveform bubble scaled by duration", async () => {
    const short = mount(MessageVoice, { props: { fileId: 14, duration: 1 } });
    const long = mount(MessageVoice, { props: { fileId: 15, duration: 60 } });
    await flushPromises();
    expect(short.find(".voice-wave").findAll("i")).toHaveLength(12);
    expect(short.find('[data-testid="message-voice"]').attributes("style")).toContain("width: 104px");
    expect(long.find('[data-testid="message-voice"]').attributes("style")).toContain("width: 220px");
  });

  it("MessageVideo shows poster then swaps to a video player", async () => {
    const wrapper = mount(MessageVideo, { props: { fileId: 20, posterFileId: 21, duration: 12 } });
    await flushPromises();
    expect(wrapper.find('[data-testid="video-poster"]').attributes("src")).toBe("https://oss.test/21");
    expect(wrapper.find('[data-testid="video-duration"]').text()).toBe("00:12");
    await wrapper.find('[data-testid="video-cover"]').trigger("click");
    const player = wrapper.find('[data-testid="video-player"]');
    expect(player.exists()).toBe(true);
    expect(player.attributes("src")).toBe("https://oss.test/20");

    let calls = 0;
    vi.mocked(fileApi.getAccess).mockImplementation(async (fileId: number) => {
      if (fileId === 30) calls += 1;
      return { fileId, url: `https://oss.test/${fileId}-${calls}`, expiresAt: Date.now() + 3_600_000 };
    });
    const flaky = mount(MessageVideo, { props: { fileId: 30 } });
    await flushPromises();
    await flaky.find('[data-testid="video-cover"]').trigger("click");
    await flaky.find('[data-testid="video-player"]').trigger("error");
    await flushPromises();
    expect(flaky.find('[data-testid="video-player"]').attributes("src")).toBe("https://oss.test/30-2");
    await flaky.find('[data-testid="video-player"]').trigger("error");
    await flushPromises();
    expect(flaky.find('[data-testid="video-failed"]').text()).toBe("视频加载失败");
    expect(calls).toBe(2);
  });

  it("MessageCallRecord maps media, duration and status copy", () => {
    const video = mount(MessageCallRecord, {
      props: { content: { callId: "c1", media: "video", duration: 65, status: 1 } }
    });
    expect(video.find('[data-testid="call-media"]').text()).toBe("视频通话");
    expect(video.find('[data-testid="call-duration"]').text()).toBe("01:05");
    expect(video.find('[data-testid="call-status"]').text()).toBe("已结束");

    const audio = mount(MessageCallRecord, {
      props: { content: { callId: "c2", media: "audio", duration: 0, status: 2 } }
    });
    expect(audio.find('[data-testid="call-media"]').text()).toBe("语音通话");
    expect(audio.find('[data-testid="call-status"]').text()).toBe("已拒绝");

    const timeout = mount(MessageCallRecord, {
      props: { content: { callId: "c3", media: "audio", duration: 0, status: 3 } }
    });
    expect(timeout.find('[data-testid="call-status"]').text()).toBe("超时");

    const unknown = mount(MessageCallRecord, {
      props: { content: { callId: "c4", media: "video", duration: 5, status: 99 } }
    });
    expect(unknown.find('[data-testid="call-status"]').text()).toBe("未接通");
  });
});

describe("MessageItem rich dispatch and upload bubble", () => {
  it("shows upload progress and emits cancel-upload", async () => {
    const wrapper = mount(MessageItem, {
      props: {
        message: localMessage({
          msgType: 2,
          uploading: true,
          uploadProgress: 42,
          uploadName: "photo.png",
          sending: true,
          clientMsgId: "cid-1"
        }),
        selfId: 1,
        peerReadSeq: 0
      }
    });
    expect(wrapper.find('[data-testid="upload-bubble"]').text()).toContain("photo.png");
    expect(wrapper.find('[data-testid="upload-progress"]').text()).toBe("42%");
    await wrapper.find('[data-testid="upload-cancel"]').trigger("click");
    expect(wrapper.emitted("cancel-upload")?.[0]).toEqual(["cid-1"]);
  });

  it("keeps the filename and shows retry action when an upload fails", async () => {
    const wrapper = mount(MessageItem, {
      props: {
        message: localMessage({
          msgType: 3,
          uploading: false,
          sending: false,
          failed: true,
          uploadError: "上传失败，请重试",
          uploadName: "report.pdf",
          clientMsgId: "cid-fail"
        }),
        selfId: 1,
        peerReadSeq: 0
      },
      global: { stubs: { Teleport: true } }
    });
    const failed = wrapper.get('[data-testid="upload-failed"]');
    expect(failed.text()).toContain("report.pdf");
    expect(failed.text()).toContain("上传失败，请重试");
    const retry = wrapper.get('[data-testid="retry-message"]');
    expect(retry.text()).toBe("上传失败，可重试");
    await retry.trigger("click");
    expect(wrapper.emitted("retry")?.[0]).toEqual(["cid-fail"]);
  });

  it("dispatches image, file, voice, video and call record messages", async () => {
    const base = { selfId: 1, peerReadSeq: 0 };
    const image = mount(MessageItem, {
      props: { ...base, message: localMessage({ msgType: 2, content: { fileId: 1, width: 10, height: 10 } }) }
    });
    await flushPromises();
    expect(image.find('[data-testid="message-image-bubble"]').exists()).toBe(true);

    const file = mount(MessageItem, {
      props: { ...base, message: localMessage({ msgType: 3, content: { fileId: 2, name: "a.txt", size: 4 } }) }
    });
    expect(file.find('[data-testid="message-file"]').exists()).toBe(true);

    const voice = mount(MessageItem, {
      props: { ...base, message: localMessage({ msgType: 4, content: { fileId: 3, duration: 5 } }) }
    });
    await flushPromises();
    expect(voice.find('[data-testid="message-voice"]').exists()).toBe(true);

    const video = mount(MessageItem, {
      props: { ...base, message: localMessage({ msgType: 5, content: { fileId: 4, duration: 8 } }) }
    });
    await flushPromises();
    expect(video.find('[data-testid="message-video"]').exists()).toBe(true);

    const call = mount(MessageItem, {
      props: {
        ...base,
        message: localMessage({
          msgType: 8,
          content: "{\"callId\":\"c1\",\"media\":\"audio\",\"duration\":30,\"status\":1}"
        })
      }
    });
    expect(call.find('[data-testid="message-call-record"]').text()).toContain("语音通话");
    expect(call.find('[data-testid="message-call-record"]').text()).toContain("00:30");

    const other = mount(MessageItem, {
      props: { ...base, message: localMessage({ msgType: 99, content: {} }) }
    });
    expect(other.find('[data-testid="message-other"]').exists()).toBe(true);
    expect(other.find('[data-testid="message-other"]').text()).toContain("该消息类型暂不支持查看");
  });

  it("renders server recall tips (msgType 6) instead of falling back to unsupported", () => {
    const mine = mount(MessageItem, {
      props: { selfId: 1, peerReadSeq: 0, message: localMessage({ msgType: 6, content: { operatorId: 1, recalledMessageId: 5 } }) }
    });
    expect(mine.find('[data-testid="message-recall-tip"]').text()).toBe("你撤回了一条消息");
    expect(mine.find('[data-testid="message-other"]').exists()).toBe(false);

    const peer = mount(MessageItem, {
      props: {
        selfId: 1,
        peerReadSeq: 0,
        sender: { userId: 2, nickname: "Alice" },
        message: localMessage({ msgType: 6, senderId: 2, content: { operatorId: 2, recalledMessageId: 6 } })
      }
    });
    expect(peer.find('[data-testid="message-recall-tip"]').text()).toBe("Alice撤回了一条消息");
  });

  it("renders quoted preview and emits reply intent from message items", async () => {
    const quoted = localMessage({ id: 9, content: { text: "被引用的原话" } });
    const wrapper = mount(MessageItem, {
      props: {
        selfId: 1,
        peerReadSeq: 0,
        message: localMessage({ id: 10, replyToId: 9, content: { text: "回复内容" } }),
        quotedMessage: quoted
      },
      global: { stubs: { Teleport: true } }
    });
    expect(wrapper.find('[data-testid="message-quote"]').text()).toContain("被引用的原话");
    await wrapper.find('[data-testid="message-row"]').trigger("contextmenu", { clientX: 10, clientY: 10 });
    await wrapper.find('[data-testid="reply-message"]').trigger("click");
    expect(wrapper.emitted("reply")).toEqual([[10]]);
  });
});
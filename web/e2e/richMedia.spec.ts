import { expect, test, type BrowserContext, type Page } from "@playwright/test";

import { loginAs, messageAction, selectConversation, sendMessage } from "./helpers";
import { MockBackend } from "./mockBackend";

async function installMediaStubs(context: BrowserContext): Promise<void> {
  await context.addInitScript(() => {
    const w = window as unknown as Record<string, unknown>;
    w.createImageBitmap = async () => ({ width: 80, height: 60, close: () => undefined });
    class FakeMediaRecorder {
      static isTypeSupported = () => true;
      state = "inactive";
      mimeType: string;
      ondataavailable: ((event: { data: Blob }) => void) | null = null;
      onstop: (() => void) | null = null;
      constructor(_stream: MediaStream, options?: { mimeType?: string }) {
        this.mimeType = options?.mimeType ?? "audio/webm";
      }
      start(): void {
        this.state = "recording";
      }
      stop(): void {
        this.state = "inactive";
        this.ondataavailable?.({ data: new Blob([new Uint8Array([1, 2, 3])], { type: this.mimeType }) });
        this.onstop?.();
      }
    }
    class FakeRTCPeerConnection {
      iceConnectionState = "connected";
      connectionState = "connected";
      localDescription: unknown = null;
      remoteDescription: unknown = null;
      ontrack: ((event: unknown) => void) | null = null;
      onicecandidate: ((event: unknown) => void) | null = null;
      oniceconnectionstatechange: (() => void) | null = null;
      onconnectionstatechange: (() => void) | null = null;
      addTrack(): unknown {
        return {};
      }
      async createOffer(): Promise<unknown> {
        return { type: "offer", sdp: "mock-offer-sdp" };
      }
      async createAnswer(): Promise<unknown> {
        return { type: "answer", sdp: "mock-answer-sdp" };
      }
      async setLocalDescription(description: unknown): Promise<void> {
        this.localDescription = description;
      }
      async setRemoteDescription(description: unknown): Promise<void> {
        this.remoteDescription = description;
      }
      close(): void {
        this.iceConnectionState = "closed";
      }
    }
    Object.defineProperty(navigator, "mediaDevices", {
      configurable: true,
      value: { getUserMedia: async () => new MediaStream() }
    });
    w.MediaRecorder = FakeMediaRecorder;
    w.RTCPeerConnection = FakeRTCPeerConnection;
  });
}


async function createLoggedPages(
  browser: import("@playwright/test").Browser
): Promise<{ backend: MockBackend; alice: Page; bob: Page; close: () => Promise<void> }> {
  const backend = new MockBackend();
  const aliceContext = await browser.newContext();
  await installMediaStubs(aliceContext);
  await backend.install(aliceContext);
  const alice = await aliceContext.newPage();
  await loginAs(alice, "alice");
  const bobContext = await browser.newContext();
  await installMediaStubs(bobContext);
  await backend.install(bobContext);
  const bob = await bobContext.newPage();
  await loginAs(bob, "bob");
  await selectConversation(alice, "Bob");
  await selectConversation(bob, "Alice");
  return {
    backend,
    alice,
    bob,
    close: async () => {
      await aliceContext.close();
      await bobContext.close();
    }
  };
}

test("富媒体出口链路：图片、文件、语音与引用回复", async ({ browser }) => {
  const { alice, bob, close } = await createLoggedPages(browser);
  try {
    await alice
      .getByTestId("composer-image-input")
      .setInputFiles({ name: "pic.png", mimeType: "image/png", buffer: Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]) });
    await expect(alice.getByTestId("message-image")).toBeVisible();
    await expect(bob.getByTestId("message-image")).toBeVisible();
    await expect(bob.getByTestId("image-thumb")).toBeVisible();

    await alice
      .getByTestId("composer-file-input")
      .setInputFiles({ name: "note.txt", mimeType: "text/plain", buffer: Buffer.from("hello file") });
    await expect(alice.getByTestId("message-file")).toContainText("note.txt");
    await expect(bob.getByTestId("message-file")).toContainText("note.txt");

    await alice.getByTestId("composer-voice").click();
    await expect(alice.getByTestId("voice-dialog")).toBeVisible();
    await expect(alice.getByTestId("voice-stop")).toBeVisible();
    await alice.getByTestId("voice-stop").click();
    await expect(alice.getByTestId("voice-preview")).toBeVisible();
    await alice.getByTestId("voice-send").click();
    await expect(alice.getByTestId("message-voice")).toBeVisible();
    await expect(bob.getByTestId("message-voice")).toBeVisible();
    await expect(alice.getByTestId("voice-dialog")).toBeHidden();

    await sendMessage(alice, "原始消息");
    const row = alice.getByTestId("message-row").filter({ hasText: "原始消息" });
    await expect(row).toBeVisible();
    await messageAction(row, "reply-message");
    await expect(alice.getByTestId("composer-reply")).toContainText("原始消息");
    await sendMessage(alice, "引用回复内容");
    await expect(alice.getByTestId("message-quote")).toContainText("原始消息");
    const replyRow = bob.getByTestId("message-row").filter({ hasText: "引用回复内容" });
    await expect(replyRow).toBeVisible();
    await expect(replyRow.getByTestId("message-quote")).toContainText("原始消息");
  } finally {
    await close();
  }
});

test("文件与图片按原文件名和原文下载，文件管理设置持久化", async ({ browser }) => {
  const { backend, alice, bob, close } = await createLoggedPages(browser);
  try {
    const docxBytes = Buffer.from([0x50, 0x4b, 0x03, 0x04, 1, 2, 3, 4, 5, 6, 7, 8]);
    await alice.getByTestId("composer-file-input").setInputFiles({
      name: "pc设备.docx",
      mimeType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
      buffer: docxBytes
    });
    await expect(bob.getByTestId("message-file")).toContainText("pc设备.docx", { timeout: 10_000 });
    expect(backend.files[0]?.name).toBe("pc设备.docx");
    expect(backend.files[0]?.mime).toBe(
      "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
    );

    const fileDownloadPromise = bob.waitForEvent("download");
    await bob.getByTestId("file-download").click();
    const fileDownload = await fileDownloadPromise;
    expect(fileDownload.suggestedFilename()).toBe("pc设备.docx");
    const fileStream = await fileDownload.createReadStream();
    const chunks: Buffer[] = [];
    for await (const chunk of fileStream) chunks.push(Buffer.from(chunk));
    expect(Buffer.concat(chunks).equals(docxBytes)).toBe(true);

    const pngBytes = Buffer.from([137, 80, 78, 71, 13, 10, 26, 10, 1, 2, 3, 4]);
    await alice.getByTestId("composer-image-input").setInputFiles({
      name: "IMG_0001.PNG",
      mimeType: "image/png",
      buffer: pngBytes
    });
    await expect(bob.getByTestId("image-thumb")).toBeVisible({ timeout: 10_000 });
    await bob.getByTestId("image-thumb").click();
    await expect(bob.getByTestId("image-lightbox")).toBeVisible();
    const imageDownloadPromise = bob.waitForEvent("download");
    await bob.getByTestId("image-download").click();
    const imageDownload = await imageDownloadPromise;
    expect(imageDownload.suggestedFilename()).toBe("IMG_0001.PNG");
    const imageStream = await imageDownload.createReadStream();
    const imageChunks: Buffer[] = [];
    for await (const chunk of imageStream) imageChunks.push(Buffer.from(chunk));
    expect(Buffer.concat(imageChunks).equals(pngBytes)).toBe(true);

    await alice.getByTestId("open-settings").click();
    await alice.getByTestId("settings-nav-files").click();
    await expect(alice.getByTestId("switch-auto-download")).toHaveAttribute("aria-checked", "true");
    await alice.getByTestId("switch-auto-download").click();
    await alice.getByTestId("switch-open-readonly").click();
    await expect(alice.getByTestId("switch-auto-download")).toHaveAttribute("aria-checked", "false");
    await expect(alice.getByTestId("switch-open-readonly")).toHaveAttribute("aria-checked", "false");
    await expect(alice.getByTestId("save-path-label")).toBeVisible();
    await expect(alice.getByTestId("change-save-path")).toBeVisible();
    await expect(alice.getByTestId("open-save-folder")).toBeVisible();
  } finally {
    await close();
  }
});

test("新增文件类型可发送并按原文件名与扩展名下载", async ({ browser }) => {
  const { alice, bob, close } = await createLoggedPages(browser);
  try {
    const uploads = [
      { name: "说明.md", mimeType: "text/markdown", body: "# 标题\n正文" },
      { name: "manual.pdf", mimeType: "application/pdf", body: "%PDF-1.7\nbody" },
      { name: "sheet.xlsx", mimeType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", body: "PK\u0003\u0004xlsx" },
      { name: "slides.pptx", mimeType: "application/vnd.openxmlformats-officedocument.presentationml.presentation", body: "PK\u0003\u0004pptx" },
      { name: "setup.exe", mimeType: "application/x-msdownload", body: "MZ\u0090\u0000payload" },
      { name: "bundle.rar", mimeType: "application/vnd.rar", body: "Rar!\u001a\u0007\u0000payload" },
      { name: "archive.7z", mimeType: "application/x-7z-compressed", body: "7z\u00bc\u00af\u0027\u001craw" },
      { name: "page.html", mimeType: "text/html", body: "<!DOCTYPE html><html></html>" },
      { name: "song.mp3", mimeType: "audio/mpeg", body: "ID3music" },
      { name: "voice.wav", mimeType: "audio/wav", body: "RIFF1234WAVEdata" }
    ];
    await alice.getByTestId("composer-file-input").setInputFiles(
      uploads.map((item) => ({ name: item.name, mimeType: item.mimeType, buffer: Buffer.from(item.body, "binary") }))
    );
    await expect(bob.getByTestId("message-file").filter({ hasText: "voice.wav" })).toBeVisible({ timeout: 10_000 });
    for (const item of uploads) {
      await expect(bob.getByTestId("message-file").filter({ hasText: item.name })).toBeVisible();
    }

    for (const item of uploads) {
      const downloadPromise = bob.waitForEvent("download");
      await bob
        .getByTestId("message-file")
        .filter({ hasText: item.name })
        .getByTestId("file-download")
        .click();
      const download = await downloadPromise;
      expect(download.suggestedFilename()).toBe(item.name);
      const stream = await download.createReadStream();
      const chunks: Buffer[] = [];
      for await (const chunk of stream) chunks.push(Buffer.from(chunk));
      expect(Buffer.concat(chunks).equals(Buffer.from(item.body, "binary"))).toBe(true);
    }
  } finally {
    await close();
  }
});

test("选择文件后先显示上传中，上传完成后再发送", async ({ browser }) => {
  const { alice, bob, close } = await createLoggedPages(browser);
  let releaseUpload!: () => void;
  const uploadGate = new Promise<void>((resolve) => (releaseUpload = resolve));
  let holdUpload = true;
  await alice.route("**/api/v1/files/upload**", async (route) => {
    if (holdUpload) await uploadGate;
    await route.fallback();
  });
  try {
    const bytes = Buffer.from("%PDF-1.7\nupload later");
    await alice.getByTestId("composer-file-input").setInputFiles({
      name: "uploading.pdf",
      mimeType: "application/pdf",
      buffer: bytes
    });
    const bubble = alice.getByTestId("upload-bubble");
    await expect(bubble).toBeVisible();
    await expect(bubble).toContainText("uploading.pdf");
    await expect(alice.getByTestId("message-file").filter({ hasText: "uploading.pdf" })).toHaveCount(0);
    await expect(bob.getByTestId("message-file").filter({ hasText: "uploading.pdf" })).toHaveCount(0);

    holdUpload = false;
    releaseUpload();
    await expect(alice.getByTestId("message-file").filter({ hasText: "uploading.pdf" })).toBeVisible({
      timeout: 10_000
    });
    await expect(bob.getByTestId("message-file").filter({ hasText: "uploading.pdf" })).toBeVisible({
      timeout: 10_000
    });
    await expect(alice.getByTestId("upload-bubble")).toHaveCount(0);
  } finally {
    await alice.unroute("**/api/v1/files/upload**");
    await close();
  }
});

test("上传失败保留文件气泡并可重试发送", async ({ browser }) => {
  const { alice, bob, close } = await createLoggedPages(browser);
  let failOnce = true;
  await alice.route("**/api/v1/files/upload**", async (route) => {
    if (failOnce) {
      failOnce = false;
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ code: 60004, message: "上传失败，请重试", data: null, traceId: "e2e" })
      });
      return;
    }
    await route.fallback();
  });
  try {
    await alice.getByTestId("composer-file-input").setInputFiles({
      name: "retry.md",
      mimeType: "text/markdown",
      buffer: Buffer.from("# retry")
    });
    const failed = alice.getByTestId("upload-failed");
    await expect(failed).toBeVisible();
    await expect(failed).toContainText("retry.md");
    await expect(failed).toContainText("上传失败，请重试");
    await expect(alice.getByTestId("retry-message")).toContainText("上传失败，可重试");
    await expect(bob.getByTestId("message-file").filter({ hasText: "retry.md" })).toHaveCount(0);

    await alice.getByTestId("retry-message").click();
    await expect(alice.getByTestId("message-file").filter({ hasText: "retry.md" })).toBeVisible({
      timeout: 10_000
    });
    await expect(bob.getByTestId("message-file").filter({ hasText: "retry.md" })).toBeVisible({
      timeout: 10_000
    });
    await expect(alice.getByTestId("upload-failed")).toHaveCount(0);
  } finally {
    await alice.unroute("**/api/v1/files/upload**");
    await close();
  }
});

test("一对一视频通话出口链路：来电接听、静音切换、挂断与通话记录", async ({ browser }) => {
  const { alice, bob, close } = await createLoggedPages(browser);
  try {
    await alice.getByTestId("call-video-button").click();
    await expect(alice.getByTestId("call-overlay")).toBeVisible();
    await expect(alice.getByTestId("call-overlay").getByTestId("call-status")).toContainText("正在等待对方接受邀请");
    // 拨号阶段只显示等待卡片，不接受方接听前不展示任何本地/远端画面。
    await expect(alice.getByTestId("call-waiting")).toBeVisible();
    await expect(alice.getByTestId("local-video")).toBeHidden();
    await expect(alice.getByTestId("remote-video")).toBeHidden();

    const incoming = bob.getByTestId("incoming-call-dialog");
    await expect(incoming).toBeVisible();
    await expect(bob.getByTestId("incoming-caller")).toContainText("Alice");
    await expect(bob.getByTestId("incoming-media")).toContainText("视频通话");
    await bob.getByTestId("incoming-accept").click();

    await expect(bob.getByTestId("call-overlay")).toBeVisible();
    await expect(alice.getByTestId("call-overlay").getByTestId("call-status")).toContainText("通话中");
    await expect(bob.getByTestId("call-overlay").getByTestId("call-status")).toContainText("通话中");
    await expect(alice.getByTestId("remote-video")).toBeVisible();

    await alice.getByTestId("call-toggle-mute").click();
    await expect(alice.getByTestId("call-toggle-mute")).toContainText("取消静音");

    await alice.getByTestId("call-hangup").click();
    await expect(alice.getByTestId("call-overlay")).toBeHidden();
    await expect(bob.getByTestId("call-overlay").getByTestId("call-status")).toContainText("对方已挂断");
    await bob.getByTestId("call-dismiss").click();
    await expect(bob.getByTestId("call-overlay")).toBeHidden();

    for (const page of [alice, bob]) {
      const record = page.getByTestId("message-call-record");
      await expect(record).toBeVisible();
      await expect(record).toContainText("视频通话");
      await expect(record).toContainText("已结束");
    }
  } finally {
    await close();
  }
});

test("输入区视频按钮直接发起通话，不再弹出本地文件选择", async ({ browser }) => {
  const { alice, close } = await createLoggedPages(browser);
  try {
    let fileChooserOpened = false;
    alice.on("filechooser", () => {
      fileChooserOpened = true;
    });
    await alice.getByTestId("composer-video").click();
    await expect(alice.getByTestId("call-overlay")).toBeVisible();
    await expect(alice.getByTestId("call-waiting")).toBeVisible();
    await expect(alice.getByTestId("call-status")).toContainText("正在等待对方接受邀请");
    expect(fileChooserOpened).toBe(false);
    await alice.getByTestId("call-hangup").click();
    await expect(alice.getByTestId("call-overlay")).toBeHidden();
  } finally {
    await close();
  }
});

test("设置语言切换：默认中文、英文全局即时生效并跨刷新持久化", async ({ browser }) => {
  const { alice, close } = await createLoggedPages(browser);
  try {
    await alice.getByTestId("open-settings").click();
    await alice.getByTestId("settings-nav-general").click();
    const select = alice.getByTestId("settings-language-select");
    await expect(select).toHaveValue("zh-CN");
    await expect(select.locator("option")).toHaveText(["简体中文", "English"]);
    await expect(alice.getByTestId("settings-nav")).toContainText("通用设置");
    await expect(alice.locator("html")).toHaveAttribute("lang", /^zh-CN$/);

    await select.selectOption("en-US");
    await expect(alice.locator("html")).toHaveAttribute("lang", "en-US");
    await expect(alice.getByTestId("settings-nav")).toContainText("Account settings");
    await expect(alice.getByTestId("settings-nav")).toContainText("General");
    await expect(alice.getByTestId("settings-content")).toContainText("Interface zoom");
    await expect(alice.getByTestId("settings-nav-general")).toContainText("General");
    expect(await alice.evaluate(() => localStorage.getItem("fim.locale.v1"))).toBe("en-US");

    await alice.getByTestId("settings-close").click();
    await expect(alice.getByTestId("conversation-search")).toHaveAttribute("placeholder", "Search");
    await expect(alice.getByTestId("nav-chat")).toHaveAttribute("aria-label", "Chats");
    await expect(alice.getByTestId("open-settings")).toHaveAttribute("aria-label", "Settings");

    await alice.reload();
    await expect(alice.getByTestId("chat-view")).toBeVisible();
    await expect(alice.getByTestId("conversation-search")).toHaveAttribute("placeholder", "Search");
    await expect(alice.getByTestId("connection-label")).toHaveText("Connected");
    await expect(alice.locator("html")).toHaveAttribute("lang", "en-US");

    await alice.getByTestId("open-settings").click();
    await alice.getByTestId("settings-nav-general").click();
    const persisted = alice.getByTestId("settings-language-select");
    await expect(persisted).toHaveValue("en-US");
    await persisted.selectOption("zh-CN");
    await expect(alice.getByTestId("settings-nav")).toContainText("通用设置");
    await expect(alice.locator("html")).toHaveAttribute("lang", "zh-CN");
    await alice.getByTestId("settings-close").click();
    await expect(alice.getByTestId("conversation-search")).toHaveAttribute("placeholder", "搜索");
  } finally {
    await close();
  }
});

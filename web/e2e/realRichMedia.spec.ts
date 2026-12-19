import { expect, test, type APIRequestContext, type Browser, type BrowserContext } from "@playwright/test";

import { loginAs, messageAction, selectConversation, sendMessage } from "./helpers";

/**
 * Real-backend rich media + call E2E. Gated by FIM_E2E_REAL=1; requires the full
 * deployed stack (gateway, conversation, user, file service, MinIO, coturn,
 * MySQL, Redis, Kafka) reachable through the Vite dev proxy.
 */

const REAL_ENABLED = process.env.FIM_E2E_REAL === "1";

interface ApiEnvelope<T> {
  code: number;
  message: string;
  data: T;
}

async function apiCall<T>(
  request: APIRequestContext,
  method: "GET" | "POST",
  path: string,
  token?: string,
  deviceId?: string,
  data?: unknown
): Promise<T> {
  const headers: Record<string, string> = {};
  if (token) headers.Authorization = `Bearer ${token}`;
  if (deviceId) headers["X-Device-Id"] = deviceId;
  const resp = await request.fetch(`/api/v1${path}`, { method, headers, data });
  const body = (await resp.json()) as ApiEnvelope<T>;
  expect(body.code, `${method} ${path}: ${body.message}`).toBe(0);
  return body.data;
}

async function registerPair(request: APIRequestContext) {
  const suffix = `${Date.now().toString(36)}${Math.floor(Math.random() * 1000)}`;
  const password = "Passw0rd123";
  const alice = { account: `m4a${suffix}`, password, nickname: `Alice${suffix}` };
  const bob = { account: `m4b${suffix}`, password, nickname: `Bob${suffix}` };
  const aliceReg = await apiCall<{ userId: number }>(request, "POST", "/auth/register", undefined, undefined, {
    account: alice.account,
    password,
    nickname: alice.nickname
  });
  const bobReg = await apiCall<{ userId: number }>(request, "POST", "/auth/register", undefined, undefined, {
    account: bob.account,
    password,
    nickname: bob.nickname
  });
  const setupDevice = `m4-setup-${suffix}`;
  const bobDevice = `m4-bob-${suffix}`;
  const login = await apiCall<{ accessToken: string }>(request, "POST", "/auth/login", undefined, setupDevice, {
    account: alice.account,
    password,
    deviceId: setupDevice,
    deviceName: "M4 Setup"
  });
  const bobLogin = await apiCall<{ accessToken: string }>(request, "POST", "/auth/login", undefined, bobDevice, {
    account: bob.account,
    password,
    deviceId: bobDevice,
    deviceName: "M4 Bob"
  });
  // Call signaling requires friendship in the deployed gateway.
  const applied = await apiCall<{ requestId: number }>(request, "POST", "/friends/apply", login.accessToken, setupDevice, {
    toUserId: bobReg.userId,
    message: "M4 E2E"
  });
  await apiCall(
    request,
    "POST",
    `/friends/requests/${applied.requestId}/handle`,
    bobLogin.accessToken,
    bobDevice,
    { action: "accept" }
  );
  await apiCall(request, "POST", "/conversations/single", login.accessToken, setupDevice, {
    peerUserId: bobReg.userId
  });
  void aliceReg;
  return { alice, bob };
}

async function installMediaStubs(context: BrowserContext): Promise<void> {
  await context.addInitScript(() => {
    const w = window as unknown as Record<string, unknown>;
    Object.defineProperty(navigator, "mediaDevices", {
      configurable: true,
      value: { getUserMedia: async () => new MediaStream() }
    });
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
        // EBML header so the real file service accepts the sniffed audio/webm container.
        const bytes = new Uint8Array([0x1a, 0x45, 0xdf, 0xa3, 0x93, 0x42, 0x86, 0x81, 0x01]);
        this.ondataavailable?.({ data: new Blob([bytes], { type: this.mimeType }) });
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
        return { type: "offer", sdp: "v=0\r\no=mock 0 0 IN IP4 127.0.0.1\r\n" };
      }
      async createAnswer(): Promise<unknown> {
        return { type: "answer", sdp: "v=0\r\no=mock 0 0 IN IP4 127.0.0.1\r\n" };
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
    w.MediaRecorder = FakeMediaRecorder;
    w.RTCPeerConnection = FakeRTCPeerConnection;
  });
}

async function openPair(browser: Browser, request: APIRequestContext) {
  const { alice, bob } = await registerPair(request);
  const ctxA = await browser.newContext();
  const ctxB = await browser.newContext();
  await installMediaStubs(ctxA);
  await installMediaStubs(ctxB);
  const pageA = await ctxA.newPage();
  const pageB = await ctxB.newPage();
  await loginAs(pageA, alice.account, alice.password);
  await loginAs(pageB, bob.account, bob.password);
  await selectConversation(pageA, bob.nickname);
  await selectConversation(pageB, alice.nickname);
  return {
    pageA,
    pageB,
    close: async () => {
      await ctxA.close();
      await ctxB.close();
    }
  };
}

const VALID_PNG = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==",
  "base64"
);

test.describe("real backend rich media and calls", () => {
  test.skip(!REAL_ENABLED, "real-backend E2E requires FIM_E2E_REAL=1");
  test.setTimeout(120_000);

  test("image, file, voice upload and quoted reply use real file service and MinIO", async ({ browser, request }) => {
    const { pageA, pageB, close } = await openPair(browser, request);
    try {
      await pageA
        .getByTestId("composer-image-input")
        .setInputFiles({ name: "real.png", mimeType: "image/png", buffer: VALID_PNG });
      await expect(pageA.getByTestId("message-image")).toBeVisible({ timeout: 15_000 });
      await expect(pageB.getByTestId("message-image")).toBeVisible({ timeout: 15_000 });

      await pageA
        .getByTestId("composer-file-input")
        .setInputFiles({ name: "note.txt", mimeType: "text/plain", buffer: Buffer.from("real file content") });
      await expect(pageA.getByTestId("message-file")).toContainText("note.txt", { timeout: 15_000 });
      await expect(pageB.getByTestId("message-file")).toContainText("note.txt", { timeout: 15_000 });

      await pageA.getByTestId("composer-voice").click();
      await expect(pageA.getByTestId("voice-stop")).toBeVisible();
      await pageA.getByTestId("voice-stop").click();
      await pageA.getByTestId("voice-send").click();
      await expect(pageA.getByTestId("message-voice")).toBeVisible({ timeout: 15_000 });
      await expect(pageB.getByTestId("message-voice")).toBeVisible({ timeout: 15_000 });

      await sendMessage(pageA, "真实原始消息");
      const row = pageA.getByTestId("message-row").filter({ hasText: "真实原始消息" });
      await expect(row).toBeVisible();
      await messageAction(row, "reply-message");
      await sendMessage(pageA, "真实引用回复");
      const replyRow = pageB.getByTestId("message-row").filter({ hasText: "真实引用回复" });
      await expect(replyRow).toBeVisible({ timeout: 15_000 });
      await expect(replyRow.getByTestId("message-quote")).toContainText("真实原始消息");
    } finally {
      await close();
    }
  });

  test("video call signaling uses real gateway, ICE endpoint and records msgType 8", async ({ browser, request }) => {
    const { pageA, pageB, close } = await openPair(browser, request);
    try {
      await pageA.getByTestId("call-video-button").click();
      await expect(pageA.getByTestId("call-overlay").getByTestId("call-status")).toContainText("正在等待对方接受邀请");
      await expect(pageA.getByTestId("call-waiting")).toBeVisible();
      await expect(pageA.getByTestId("local-video")).toBeHidden();
      await expect(pageA.getByTestId("remote-video")).toBeHidden();
      await expect(pageB.getByTestId("incoming-call-dialog")).toBeVisible({ timeout: 10_000 });
      await pageB.getByTestId("incoming-accept").click();
      await expect(pageA.getByTestId("call-overlay").getByTestId("call-status")).toContainText("通话中", {
        timeout: 10_000
      });
      await expect(pageB.getByTestId("call-overlay").getByTestId("call-status")).toContainText("通话中");
      await pageA.getByTestId("call-hangup").click();
      for (const page of [pageA, pageB]) {
        await expect(page.getByTestId("message-call-record")).toBeVisible({ timeout: 15_000 });
        await expect(page.getByTestId("message-call-record")).toContainText("视频通话");
      }
      await expect(pageB.getByTestId("call-overlay").getByTestId("call-status")).toContainText("对方已挂断");
      await pageB.getByTestId("call-dismiss").click();
    } finally {
      await close();
    }
  });
});



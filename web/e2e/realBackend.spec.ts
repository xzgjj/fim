import { expect, test, type APIRequestContext, type BrowserContext, type WebSocketRoute } from "@playwright/test";

import { runtime } from "../src/config/runtime";
import { exactText, loginAs, messageAction, selectConversation, sendMessage } from "./helpers";

/**
 * Real-backend dual-browser E2E. Runs only when FIM_E2E_REAL=1 and the Vite
 * dev server proxies /api + /ws to a deployed gateway (FIM_DEV_BACKEND).
 * Accounts, conversation and messages are created through the public REST API
 * so each run is isolated; assertions use only the browser UI and network.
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

async function registerAndSetup(request: APIRequestContext) {
  const suffix = `${Date.now().toString(36)}${Math.floor(Math.random() * 1000)}`;
  const password = "Passw0rd123";
  const alice = { account: `reala${suffix}`, password, nickname: `Alice${suffix}` };
  const bob = { account: `realb${suffix}`, password, nickname: `Bob${suffix}` };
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
  const setupDevice = `e2e-setup-${suffix}`;
  const login = await apiCall<{ accessToken: string }>(request, "POST", "/auth/login", undefined, setupDevice, {
    account: alice.account,
    password,
    deviceId: setupDevice,
    deviceName: "E2E Setup"
  });
  const conv = await apiCall<{ conversationId: number }>(
    request,
    "POST",
    "/conversations/single",
    login.accessToken,
    setupDevice,
    { peerUserId: bobReg.userId }
  );
  return { alice, bob, convId: conv.conversationId, aliceId: aliceReg.userId };
}

async function rowFor(page: import("@playwright/test").Page, text: string) {
  return page.getByTestId("message-row").filter({ hasText: text });
}

async function installDisconnectSwitch(ctx: BrowserContext) {
  let offline = false;
  const routes: WebSocketRoute[] = [];
  await ctx.routeWebSocket(/\/ws(\?|$)/, (ws) => {
    if (offline) {
      void ws.close();
      return;
    }
    ws.connectToServer();
    routes.push(ws);
  });
  return {
    disconnect: async () => {
      offline = true;
      await Promise.allSettled(routes.splice(0).map((route) => route.close()));
    },
    reconnect: () => {
      offline = false;
    }
  };
}

test.describe("real backend dual browser", () => {
  test.skip(!REAL_ENABLED, "real-backend E2E requires FIM_E2E_REAL=1");

  test("delivery, read receipt, recall, pin, and reconnect resync against deployed services", async ({
    browser,
    request
  }) => {
    test.setTimeout(120_000);
    const { alice, bob, convId } = await registerAndSetup(request);

    const ctxA = await browser.newContext();
    const ctxB = await browser.newContext();
    const wsSwitch = await installDisconnectSwitch(ctxB);
    const pageA = await ctxA.newPage();
    const pageB = await ctxB.newPage();

    await loginAs(pageA, alice.account, alice.password);
    await loginAs(pageB, bob.account, bob.password);
    await selectConversation(pageA, bob.nickname);
    await selectConversation(pageB, alice.nickname);
    await expect(pageA.getByTestId("conversation-item")).toHaveAttribute("data-conversation-id", String(convId));

    // 1. Alice sends; Bob must receive the realtime push through gateway/Kafka.
    const hello = `hello real ${Date.now()}`;
    await sendMessage(pageA, hello);
    await expect(exactText(pageA, hello)).toHaveCount(1);
    await expect(exactText(pageB, hello)).toHaveCount(1, { timeout: 15_000 });

    // 2. Bob is viewing the conversation; his markRead reaches Alice as a receipt.
    await expect((await rowFor(pageA, hello)).getByTestId("message-read")).toBeVisible({ timeout: 15_000 });

    // 3. Bob sends and recalls; Alice sees the recall tip and preview update.
    const late = `recall real ${Date.now()}`;
    await sendMessage(pageB, late);
    await expect(exactText(pageA, late)).toHaveCount(1, { timeout: 15_000 });
    await messageAction(await rowFor(pageB, late), "recall-message");
    await expect(pageA.getByTestId("message-recalled")).toContainText("消息已撤回", { timeout: 15_000 });
    await expect(pageA.locator(".conversation-preview")).toContainText("[消息已撤回]", { timeout: 15_000 });

    // 4. Pin is per-member: Alice sees her own pin, Bob's membership is unaffected.
    await pageA.getByTestId("pin-button").click();
    await expect(pageA.getByTestId("pin-button")).toHaveAttribute("aria-label", "取消置顶", { timeout: 10_000 });
    await expect(pageA.getByTestId("conversation-item")).toContainText("置顶");
    await expect(pageB.getByTestId("pin-button")).toHaveAttribute("aria-label", "置顶会话");

    // 5. Disconnect Bob, send while offline, reconnect and verify missed message resync.
    await wsSwitch.disconnect();
    await expect(pageB.getByTestId("connection-label")).not.toHaveText("已连接", { timeout: 15_000 });
    const missed = `missed real ${Date.now()}`;
    await sendMessage(pageA, missed);
    await expect(exactText(pageA, missed)).toHaveCount(1);
    await pageB.waitForTimeout(1000);
    await expect(exactText(pageB, missed)).toHaveCount(0);

    wsSwitch.reconnect();
    await expect(pageB.getByTestId("connection-label")).toHaveText("已连接", {
      timeout: runtime.ws.reconnectMax + runtime.http.timeout * 2
    });
    await expect(exactText(pageB, missed)).toHaveCount(1, { timeout: 15_000 });

    await ctxA.close();
    await ctxB.close();
  });
});
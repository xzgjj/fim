import { expect, test, type APIRequestContext } from "@playwright/test";

import { exactText, loginAs, selectConversation, sendMessage } from "./helpers";

/**
 * Real-backend coverage for spec4-4 additions: UI registration, profile/avatar
 * persistence through gateway `/users/{id}/avatar`, and a real group chat
 * backed by fim-group. Requires FIM_E2E_REAL=1 like realBackend.spec.ts.
 */
const REAL_ENABLED = process.env.FIM_E2E_REAL === "1";

interface ApiEnvelope<T> {
  code: number;
  message: string;
  data: T;
}

const TINY_PNG = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==",
  "base64"
);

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

function suffix(): string {
  return `${Date.now().toString(36)}${Math.floor(Math.random() * 1000)}`;
}

test.describe("real backend auth profile and groups", () => {
  test.skip(!REAL_ENABLED, "real-backend E2E requires FIM_E2E_REAL=1");

  test("UI registration, profile edit and avatar upload work against real services", async ({ browser }) => {
    test.setTimeout(120_000);
    const id = suffix();
    const account = `ui${id}`;
    const password = "Passw0rd123";
    const ctx = await browser.newContext();
    const page = await ctx.newPage();
    await page.goto("/login");
    await page.getByTestId("auth-tab-register").click();
    await page.getByTestId("login-account").fill(account);
    await page.getByTestId("register-nickname").fill(`新用户${id}`);
    await page.getByTestId("login-password").fill(password);
    await page.getByTestId("register-confirm").fill(password);
    await page.getByTestId("login-submit").click();
    await expect(page.getByTestId("chat-view")).toBeVisible({ timeout: 20_000 });
    await expect(page.getByTestId("connection-label")).toHaveText("已连接", { timeout: 20_000 });

    await page.locator(".rail-avatar").click();
    await expect(page.getByTestId("profile-dialog")).toBeVisible();
    await expect(page.getByTestId("profile-account")).toContainText(account);
    await page.getByTestId("profile-nickname-input").fill(`改名${id}`);
    await page.getByTestId("profile-signature-input").fill("real-backend profile check");
    await page.getByTestId("save-profile").click();
    await expect(page.getByTestId("profile-dialog")).toBeHidden();
    await expect(page.locator(".rail-avatar .user-avatar")).toHaveAttribute("title", "改名" + id);

    await page.locator(".rail-avatar").click();
    await page.getByTestId("profile-avatar-input").setInputFiles({
      name: "avatar.png",
      mimeType: "image/png",
      buffer: TINY_PNG
    });
    await expect(page.getByTestId("profile-avatar-preview")).toBeVisible({ timeout: 20_000 });
    await page.getByRole("button", { name: "取消" }).click();
    await page.reload();
    await expect(page.getByTestId("chat-view")).toBeVisible({ timeout: 20_000 });
    await page.locator(".rail-avatar").click();
    await expect(page.getByTestId("profile-dialog").getByTestId("avatar-img")).toBeVisible({ timeout: 20_000 });
    await ctx.close();
  });

  test("group created through real services appears, enters chat and delivers messages", async ({
    browser,
    request
  }) => {
    test.setTimeout(120_000);
    const id = suffix();
    const password = "Passw0rd123";
    const alice = { account: `grpa${id}`, password, nickname: `群主${id}` };
    const bob = { account: `grpb${id}`, password, nickname: `成员${id}` };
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
    const device = `grp-setup-${id}`;
    const login = await apiCall<{ accessToken: string }>(request, "POST", "/auth/login", undefined, device, {
      account: alice.account,
      password,
      deviceId: device,
      deviceName: "Group E2E"
    });
    const groupName = `真实群${id}`;
    const created = await apiCall<{ group: { groupId: number; conversationId: number } }>(
      request,
      "POST",
      "/groups",
      login.accessToken,
      device,
      { name: groupName, memberIds: [bobReg.userId] }
    );
    expect(created.group.groupId).toBeGreaterThan(0);
    expect(created.group.conversationId).toBeGreaterThan(0);
    expect(aliceReg.userId).not.toBe(bobReg.userId);

    const ctxA = await browser.newContext();
    const ctxB = await browser.newContext();
    const pageA = await ctxA.newPage();
    const pageB = await ctxB.newPage();
    await loginAs(pageA, alice.account, alice.password);
    await loginAs(pageB, bob.account, bob.password);

    await pageA.getByTestId("nav-groups").click();
    await expect(pageA.getByTestId("groups-view")).toBeVisible();
    const item = pageA.getByTestId("group-item").filter({ hasText: groupName });
    await expect(item).toBeVisible({ timeout: 20_000 });
    await item.click();
    await pageA.getByTestId("detail-enter-group").click();
    await expect(pageA.getByTestId("chat-view")).toBeVisible();
    await expect(pageA.getByTestId("chat-header-title")).toHaveText(groupName, { timeout: 20_000 });

    await selectConversation(pageB, groupName);
    const hello = `群消息 ${id}`;
    await sendMessage(pageA, hello);
    await expect(exactText(pageA, hello)).toHaveCount(1);
    await expect(exactText(pageB, hello)).toHaveCount(1, { timeout: 20_000 });

    await ctxA.close();
    await ctxB.close();
  });
});
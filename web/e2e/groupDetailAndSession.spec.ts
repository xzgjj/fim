import { expect, test } from "@playwright/test";

import { loginAs, sendMessage } from "./helpers";
import { MockBackend } from "./mockBackend";

test("群详情面板与好友面板分离，群主可改群名且群头像位于群名下方", async ({ browser }) => {
  const backend = new MockBackend();
  const context = await browser.newContext();
  await backend.install(context);
  const page = await context.newPage();
  await loginAs(page, "alice");
  await page.getByTestId("nav-groups").click();
  await page.getByTestId("create-group").click();
  await page.getByTestId("create-group-name").fill("详情E2E群");
  await page.getByTestId("confirm-create-group").click();
  await expect(page).toHaveURL(/conversationId=/);

  await page.getByTestId("open-chat-detail").click();
  const detail = page.getByTestId("group-detail");
  await expect(detail).toBeVisible();
  await expect(detail.getByTestId("group-member-search")).toBeVisible();
  await expect(detail.getByTestId("detail-group-name")).toContainText("详情E2E群");
  await expect(detail.getByTestId("group-avatar-button")).toBeVisible();
  await expect(detail.getByTestId("detail-member-add")).toBeVisible();
  // 群聊面板不包含好友的通话入口
  await expect(detail.getByTestId("detail-call-audio")).toHaveCount(0);
  await expect(detail.getByTestId("detail-switch-save-contacts")).toBeVisible();

  const namePos = (await detail.innerText()).indexOf("群聊名称");
  const avatarPos = (await detail.innerText()).indexOf("群头像");
  expect(avatarPos).toBeGreaterThan(namePos);

  await detail.getByTestId("detail-group-name-row").click();
  await detail.getByTestId("detail-group-name-input").fill("改名后的群");
  await detail.getByTestId("detail-group-name-save").click();
  await expect(detail.getByTestId("detail-group-name")).toContainText("改名后的群");

  // 单聊仍使用好友面板
  await page.goto("/");
  await page.getByTestId("conversation-item").filter({ hasText: "Bob" }).click();
  await expect(page.getByTestId("chat-header-title")).toHaveText("Bob");
  await page.getByTestId("open-chat-detail").click();
  await expect(page.getByTestId("chat-detail")).toBeVisible();
  await expect(page.getByTestId("detail-call-audio")).toBeVisible();
  await expect(page.getByTestId("group-detail")).toHaveCount(0);
  await context.close();
});

test("同账号同设备重复登录返回 30009", async ({ browser }) => {
  const backend = new MockBackend();
  const context = await browser.newContext();
  await backend.install(context);
  const page = await context.newPage();
  await loginAs(page, "alice");
  const result = await page.evaluate(async () => {
    const deviceId = localStorage.getItem("fim.deviceId") ?? "";
    const res = await fetch("/api/v1/auth/login", {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-Device-Id": deviceId },
      body: JSON.stringify({ account: "alice", password: "pw123456", deviceId, deviceName: "dup" })
    });
    return (await res.json()) as { code: number; message: string };
  });
  expect(result.code).toBe(30009);
  await context.close();
});

test("发送消息后消息列表自动滚动到底部", async ({ browser }) => {
  const backend = new MockBackend();
  const context = await browser.newContext();
  await backend.install(context);
  const page = await context.newPage();
  await loginAs(page, "alice");
  await page.getByTestId("conversation-item").filter({ hasText: "Bob" }).click();
  await expect(page.getByTestId("chat-header-title")).toHaveText("Bob");
  for (let i = 1; i <= 12; i += 1) {
    await sendMessage(page, `滚动校验消息 ${i}`);
    await expect(page.getByTestId("message-text").filter({ hasText: `滚动校验消息 ${i}` })).toBeVisible();
  }
  await expect
    .poll(async () =>
      page.evaluate(() => {
        const el = document.querySelector('[data-testid="message-list"]') as HTMLElement | null;
        if (!el) return false;
        return el.scrollHeight - el.scrollTop - el.clientHeight <= 4;
      })
    )
    .toBe(true);
  await context.close();
});
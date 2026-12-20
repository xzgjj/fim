import { expect, test } from "@playwright/test";

import { runtime } from "../src/config/runtime";
import { exactText, fillLogin, loginAs, selectConversation, TEST_PASSWORD } from "./helpers";
import { MockBackend } from "./mockBackend";

test("unauthenticated redirect, login validation and chat entry without token logs", async ({ browser }) => {
  const backend = new MockBackend();
  const context = await browser.newContext();
  await backend.install(context);
  const page = await context.newPage();
  const consoleLines: string[] = [];
  page.on("console", (msg) => consoleLines.push(msg.text()));

  await page.goto("/");
  await expect(page).toHaveURL(/\/login$/);
  await expect(page.getByPlaceholder("请输入账号")).toBeVisible();

  await page.getByTestId("login-submit").click();
  await expect(page.getByTestId("login-error")).toHaveText("请输入账号和密码");

  await fillLogin(page, "alice", "wrong-password");
  await page.getByTestId("login-submit").click();
  await expect(page.getByTestId("login-error")).toHaveText("账号或密码错误");

  await fillLogin(page, "alice", TEST_PASSWORD);
  await page.getByTestId("login-submit").click();
  await expect(page.getByTestId("chat-view")).toBeVisible();
  await expect(page.getByTestId("connection-label")).toHaveText("已连接");
  await expect(page.getByTestId("conversation-item")).toContainText("Bob");

  await selectConversation(page, "Bob");
  await expect(page.getByTestId("composer")).toBeVisible();

  await page.goto("/login");
  await expect(page).toHaveURL(/\/$/);

  const session = await page.evaluate(() => {
    const raw = window.localStorage.getItem("fim.session");
    return raw ? (JSON.parse(raw) as { accessToken: string; refreshToken: string }) : null;
  });
  expect(session?.accessToken.length).toBeGreaterThan(0);
  const leaked = consoleLines.filter(
    (line) => line.includes(session!.accessToken) || line.includes(session!.refreshToken)
  );
  expect(leaked).toEqual([]);

  await context.close();
});

test("a logged-in user goes straight to chat via helper login", async ({ browser }) => {
  const backend = new MockBackend();
  const context = await browser.newContext();
  await backend.install(context);
  const page = await context.newPage();
  await loginAs(page, "alice");
  await expect(page.getByTestId("chat-header-title")).toHaveText("请选择会话");
  await context.close();
});

test("history uses cursor pagination and loading older messages does not force scroll to bottom", async ({ browser }) => {
  const backend = new MockBackend();
  const total = runtime.conv.historyPageSize + 5;
  for (let i = 1; i <= total; i += 1) {
    backend.appendMessageSilently(100, i % 2 === 0 ? 2 : 1, `history-${i}`);
  }
  const context = await browser.newContext();
  await backend.install(context);
  const page = await context.newPage();
  await loginAs(page, "alice");
  await selectConversation(page, "Bob");

  await expect(exactText(page, `history-${total}`)).toHaveCount(1);
  await expect(exactText(page, "history-1")).toHaveCount(0);
  const list = page.getByTestId("message-list");
  const loadMore = page.getByTestId("load-more");
  await expect(loadMore).toBeVisible();

  await list.evaluate((el) => {
    el.scrollTop = 0;
    el.dispatchEvent(new Event("scroll"));
  });
  const before = await list.evaluate((el) => ({
    top: el.scrollTop,
    max: el.scrollHeight - el.clientHeight
  }));
  expect(before.max).toBeGreaterThan(runtime.ui.scrollBottomThreshold);

  await loadMore.click();
  await expect(exactText(page, "history-1")).toHaveCount(1);
  await expect(loadMore).toHaveCount(0);
  const after = await list.evaluate((el) => ({
    top: el.scrollTop,
    max: el.scrollHeight - el.clientHeight
  }));
  expect(after.max - after.top).toBeGreaterThan(runtime.ui.scrollBottomThreshold);
  await context.close();
});

test("logged-in main shell shows active announcement banner and dismisses in memory", async ({ browser }) => {
  const backend = new MockBackend();
  const context = await browser.newContext();
  await backend.install(context);
  let activeCalls = 0;
  await context.route("**/api/v1/announcements/active", async (route) => {
    activeCalls += 1;
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        code: 0,
        message: "ok",
        traceId: "e2e",
        data: { items: [{ id: 3, title: "系统维护通知", content: "今晚 23:00 进行维护", publishedAt: 1700000000000 }] }
      })
    });
  });
  const page = await context.newPage();
  await loginAs(page, "alice");
  await expect(page.getByTestId("chat-view")).toBeVisible();
  const banner = page.getByTestId("active-announcement");
  await expect(banner).toBeVisible();
  await expect(banner).toContainText("系统维护通知");
  await expect(banner).toContainText("今晚 23:00 进行维护");
  expect(activeCalls).toBeGreaterThan(0);
  await page.getByTestId("dismiss-announcements").click();
  await expect(banner).toHaveCount(0);
  await page.getByTestId("nav-contacts").click();
  await expect(page.getByTestId("contacts-view")).toBeVisible();
  await expect(page.getByTestId("active-announcement")).toHaveCount(0);
  await context.close();
});
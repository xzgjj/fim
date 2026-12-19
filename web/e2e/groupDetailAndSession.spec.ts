import { expect, test } from "@playwright/test";

import { exactText, loginAs, sendMessage } from "./helpers";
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

test("窄视口与页面缩放时聊天区保持三列，自己发送的短消息不被压成一字一行", async ({ browser }) => {
  const backend = new MockBackend();
  const context = await browser.newContext();
  await backend.install(context);
  const page = await context.newPage();
  await page.setViewportSize({ width: 825, height: 900 });
  await loginAs(page, "alice");
  await page.getByTestId("conversation-item").filter({ hasText: "Bob" }).click();
  await expect(page.getByTestId("chat-header-title")).toHaveText("Bob");
  await sendMessage(page, "窄屏布局回归消息");
  await expect(exactText(page, "窄屏布局回归消息")).toBeVisible();
  await sendMessage(page, "hi");
  await expect(exactText(page, "hi").last()).toBeVisible();

  const measure = () =>
    page.evaluate(() => {
      const list = document.querySelector('[data-testid="message-list"]') as HTMLElement | null;
      const selfRows = [...document.querySelectorAll(".message-row.self")];
      const row = selfRows[selfRows.length - 1] as HTMLElement | undefined;
      const bubble = row?.querySelector(".message-bubble") as HTMLElement | null;
      const listRect = list?.getBoundingClientRect();
      const chatMainRect = document.querySelector(".chat-main")?.getBoundingClientRect();
      const paneRect = document.querySelector(".conversation-pane")?.getBoundingClientRect();
      const rowRect = row?.getBoundingClientRect();
      const bubbleRect = bubble?.getBoundingClientRect();
      return {
        listWidth: listRect?.width ?? 0,
        chatMainWidth: chatMainRect?.width ?? 0,
        chatMainTop: chatMainRect?.top ?? 0,
        paneTop: paneRect?.top ?? 0,
        rowWidth: rowRect?.width ?? 0,
        bubbleText: bubble?.textContent ?? "",
        bubbleWidth: bubbleRect?.width ?? 0,
        bubbleHeight: bubbleRect?.height ?? 0
      };
    });

  const metrics = await measure();
  expect(metrics.listWidth).toBeGreaterThan(300);
  expect(metrics.chatMainWidth).toBeGreaterThan(250);
  expect(metrics.rowWidth).toBeGreaterThan(250);
  expect(metrics.bubbleText).toBe("hi");
  // 自己发送的短消息必须单行显示：高度应为一行的行高加内边距，而不是被压成两行
  expect(metrics.bubbleWidth).toBeGreaterThan(20);
  expect(metrics.bubbleHeight).toBeLessThan(45);
  // 聊天区与会话列表同一行，而不是被挤到第二行
  expect(Math.abs(metrics.chatMainTop - metrics.paneTop)).toBeLessThan(5);

  // 模拟浏览器放大（125% / 150% 等效视口宽度）后布局仍正常
  for (const width of [660, 550]) {
    await page.setViewportSize({ width, height: 900 });
    await page.waitForTimeout(300);
    const zoomed = await measure();
    expect(zoomed.listWidth).toBeGreaterThan(150);
    expect(zoomed.chatMainWidth).toBeGreaterThan(120);
    expect(zoomed.bubbleText).toBe("hi");
    expect(zoomed.bubbleWidth).toBeGreaterThan(20);
    expect(zoomed.bubbleHeight).toBeLessThan(45);
    expect(Math.abs(zoomed.chatMainTop - zoomed.paneTop)).toBeLessThan(5);
  }

  await page.setViewportSize({ width: 825, height: 900 });
  await page.goto("/contacts");
  await expect(page.getByTestId("contacts-view")).toBeVisible();
  const contactsLayout = await page.evaluate(() => {
    const panel = document.querySelector(".social-panel")?.getBoundingClientRect();
    const detail = document.querySelector(".social-main")?.getBoundingClientRect();
    return {
      panelWidth: panel?.width ?? 0,
      panelTop: panel?.top ?? 0,
      detailWidth: detail?.width ?? 0,
      detailTop: detail?.top ?? 0
    };
  });
  expect(contactsLayout.panelWidth).toBeGreaterThan(150);
  expect(contactsLayout.detailWidth).toBeGreaterThan(250);
  expect(Math.abs(contactsLayout.detailTop - contactsLayout.panelTop)).toBeLessThan(5);

  // 群聊页窄视口同样保持三列：右侧详情卡片不能被挤到第二行的窄列里竖排
  await page.goto("/groups");
  await expect(page.getByTestId("groups-view")).toBeVisible();
  const groupsLayout = await page.evaluate(() => {
    const panel = document.querySelector(".social-panel")?.getBoundingClientRect();
    const detail = document.querySelector(".social-main")?.getBoundingClientRect();
    return {
      panelWidth: panel?.width ?? 0,
      panelTop: panel?.top ?? 0,
      detailWidth: detail?.width ?? 0,
      detailTop: detail?.top ?? 0
    };
  });
  expect(groupsLayout.panelWidth).toBeGreaterThan(150);
  expect(groupsLayout.detailWidth).toBeGreaterThan(250);
  expect(Math.abs(groupsLayout.detailTop - groupsLayout.panelTop)).toBeLessThan(5);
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
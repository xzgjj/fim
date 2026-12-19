import { expect, test } from "@playwright/test";

import { exactText, loginAs, messageAction, sendMessage, selectConversation } from "./helpers";
import { MockBackend } from "./mockBackend";

test("文本中的网址可点击且消息可单条转发到其他会话", async ({ browser }) => {
  const backend = new MockBackend();
  const context = await browser.newContext();
  await backend.install(context);
  const page = await context.newPage();
  await loginAs(page, "alice");
  await selectConversation(page, "Bob");

  const linkText = "看这个地址 https://example.com/docs?a=1，谢谢";
  await sendMessage(page, linkText);
  const bubble = page.getByTestId("message-text").filter({ hasText: "https://example.com/docs?a=1" });
  await expect(bubble).toBeVisible();
  const anchor = bubble.locator("a.message-link");
  await expect(anchor).toHaveText("https://example.com/docs?a=1");
  await expect(anchor).toHaveAttribute("href", "https://example.com/docs?a=1");
  await expect(anchor).toHaveAttribute("target", "_blank");
  await expect(anchor).toHaveAttribute("rel", "noopener noreferrer");
  await expect(bubble).toHaveText(linkText);

  // 非 http(s) 协议不生成链接，避免脚本协议被点击执行
  await sendMessage(page, "javascript:alert(1)");
  await expect(exactText(page, "javascript:alert(1)")).toBeVisible();
  await expect(exactText(page, "javascript:alert(1)").locator("a")).toHaveCount(0);

  // 创建转发目标群
  await page.getByTestId("nav-groups").click();
  await page.getByTestId("create-group").click();
  await page.getByTestId("create-group-name").fill("转发目标群");
  await page.getByTestId("confirm-create-group").click();
  await expect(page).toHaveURL(/conversationId=/);

  // 回到 Bob 单聊，单条转发带链接的消息
  await page.goto("/");
  const bobItem = page.getByTestId("conversation-item").filter({ hasText: "Bob" });
  await expect(bobItem).toBeVisible();
  await bobItem.click();
  await expect(page.getByTestId("chat-header-title")).toHaveText("Bob");
  const sourceRow = page.locator('[data-testid="message-row"]').filter({ hasText: "https://example.com/docs?a=1" }).last();
  await expect(sourceRow).toBeVisible();
  await expect(sourceRow.getByTestId("forward-message")).toHaveCount(0);
  await messageAction(sourceRow, "forward-message");
  const dialog = page.getByTestId("forward-dialog");
  await expect(dialog).toBeVisible();
  await dialog.getByPlaceholder("搜索会话").fill("转发目标");
  await expect(dialog.locator(".forward-target")).toHaveCount(1);
  await dialog.locator(".forward-target").click();
  await dialog.getByTestId("forward-confirm").click();
  await expect(page.locator(".el-message").filter({ hasText: "已转发" })).toBeVisible();

  // 目标群收到同内容消息，源会话保留原消息
  await page.goto("/");
  const groupItem = page.getByTestId("conversation-item").filter({ hasText: "转发目标群" });
  await expect(groupItem).toBeVisible();
  await groupItem.click();
  await expect(page.getByTestId("chat-header-title")).toHaveText("转发目标群");
  const forwarded = page.getByTestId("message-text").filter({ hasText: "https://example.com/docs?a=1" });
  await expect(forwarded).toBeVisible();
  await expect(forwarded.locator("a.message-link")).toHaveAttribute("href", "https://example.com/docs?a=1");

  // 搜索无匹配时给出空态并禁用转发
  await page.goto("/");
  const bobItemAgain = page.getByTestId("conversation-item").filter({ hasText: "Bob" });
  await expect(bobItemAgain).toBeVisible();
  await bobItemAgain.click();
  await expect(page.getByTestId("chat-header-title")).toHaveText("Bob");
  const rowAgain = page.locator('[data-testid="message-row"]').filter({ hasText: "https://example.com/docs?a=1" }).last();
  await messageAction(rowAgain, "forward-message");
  const dialogAgain = page.getByTestId("forward-dialog");
  await dialogAgain.getByPlaceholder("搜索会话").fill("不存在的会话");
  await expect(dialogAgain).toContainText("没有匹配的会话");
  await expect(dialogAgain.getByTestId("forward-confirm")).toBeDisabled();
  await context.close();
});

test("消息操作通过右键菜单展示，不再常驻消息下方", async ({ browser }) => {
  const backend = new MockBackend();
  const context = await browser.newContext();
  await backend.install(context);
  const page = await context.newPage();
  await loginAs(page, "alice");
  await selectConversation(page, "Bob");
  await sendMessage(page, "右键菜单验证");
  const row = page.locator('[data-testid="message-row"]').filter({ hasText: "右键菜单验证" }).last();
  await expect(row).toBeVisible();

  await expect(row.getByTestId("reply-message")).toHaveCount(0);
  await expect(row.getByTestId("favorite-message")).toHaveCount(0);
  await expect(row.getByTestId("forward-message")).toHaveCount(0);
  await expect(row.getByTestId("recall-message")).toHaveCount(0);
  const menu = page.getByTestId("message-context-menu");
  await expect(menu).toHaveCount(0);

  await row.click({ button: "right" });
  await expect(menu).toBeVisible();
  await expect(menu.getByRole("menuitem")).toHaveText(["回复", "转发", "收藏", "编辑", "撤回"]);
  await page.keyboard.press("Escape");
  await expect(menu).toHaveCount(0);

  await row.click({ button: "right" });
  await expect(menu).toBeVisible();
  await page.getByTestId("chat-header-title").click();
  await expect(menu).toHaveCount(0);

  await row.click({ button: "right" });
  await menu.getByTestId("reply-message").click();
  await expect(menu).toHaveCount(0);
  await expect(page.getByTestId("composer-reply")).toBeVisible();
  await context.close();
});

test("mock 转发接口拒绝已撤回消息和未加入的目标会话", async ({ browser }) => {
  const backend = new MockBackend();
  const context = await browser.newContext();
  await backend.install(context);
  const page = await context.newPage();
  await loginAs(page, "alice");
  await selectConversation(page, "Bob");
  await sendMessage(page, "待撤回消息");
  const row = page.locator('[data-testid="message-row"]').filter({ hasText: "待撤回消息" }).last();
  await messageAction(row, "recall-message");
  await expect(page.getByTestId("message-recalled").last()).toBeVisible();

  const recalledId = backend.allMessages(100).at(-1)?.id ?? 0;
  const result = await page.evaluate(async (messageId) => {
    const token = JSON.parse(localStorage.getItem("fim.session") ?? "{}").accessToken as string;
    const res = await fetch(`/api/v1/messages/${messageId}/forward`, {
      method: "POST",
      headers: { "Content-Type": "application/json", Authorization: `Bearer ${token}` },
      body: JSON.stringify({ conversationId: 100, clientMsgId: "fwd-recalled" })
    });
    return (await res.json()) as { code: number };
  }, recalledId);
  expect(result.code).toBe(10001);
  await context.close();
});
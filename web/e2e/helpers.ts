import { expect, type Locator, type Page } from "@playwright/test";

import { runtime } from "../src/config/runtime";

export const TEST_PASSWORD = "pw123456";

export function exactText(page: Page, text: string) {
  const escaped = text.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  return page.getByTestId("message-text").filter({ hasText: new RegExp(`^${escaped}$`) });
}

export async function fillLogin(page: Page, account: string, password: string): Promise<void> {
  await page.getByPlaceholder("请输入账号").fill(account);
  await page.getByPlaceholder("请输入密码").fill(password);
}

export async function loginAs(page: Page, account: string, password = TEST_PASSWORD): Promise<void> {
  await page.goto("/login");
  await fillLogin(page, account, password);
  await page.getByTestId("login-submit").click();
  await expect(page.getByTestId("chat-view")).toBeVisible();
  await expect(page.getByTestId("connection-label")).toHaveText("已连接");
}

export async function selectConversation(page: Page, peerName: string): Promise<void> {
  const item = page.getByTestId("conversation-item");
  await expect(item).toBeVisible();
  await expect(item).toContainText(peerName);
  await item.click();
  await expect(page.getByTestId("chat-header-title")).toHaveText(peerName);
}

export async function sendMessage(page: Page, text: string): Promise<void> {
  const input = page.getByTestId("composer-input");
  await input.fill(text);
  await input.press("Enter");
}

/** 消息操作（回复/转发/收藏/编辑/撤回）只出现在右键菜单中。 */
export async function messageAction(row: Locator, actionTestId: string): Promise<void> {
  const menu = row.page().getByTestId("message-context-menu");
  await expect(menu).toHaveCount(0);
  await row.click({ button: "right" });
  await expect(menu).toBeVisible();
  await menu.getByTestId(actionTestId).click();
  await expect(menu).toHaveCount(0);
}

export async function confirmDialog(page: Page): Promise<void> {
  const box = page.locator(".el-message-box");
  await expect(box).toBeVisible();
  await box.locator(".el-message-box__btns .el-button--primary").click();
}

export async function waitReconnectWindow(page: Page): Promise<void> {
  await page.waitForTimeout(runtime.ws.reconnectBase + runtime.ws.reconnectJitter);
}
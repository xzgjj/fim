import { expect, test } from "@playwright/test";

import { loginAs, messageAction, selectConversation, sendMessage } from "./helpers";
import { MockBackend } from "./mockBackend";

test("聊天文件与收藏：占满主区域、文件按类型筛选、收藏可取消", async ({ browser }) => {
  const backend = new MockBackend();
  const context = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  await backend.install(context);
  const page = await context.newPage();
  try {
    await loginAs(page, "alice");
    await selectConversation(page, "Bob");
    await page
      .getByTestId("composer-file-input")
      .setInputFiles({ name: "quote.pdf", mimeType: "application/pdf", buffer: Buffer.from("pdf") });
    await expect(page.getByTestId("message-file")).toContainText("quote.pdf");
    await sendMessage(page, "记得收藏这条");

    // 聊天文件页：直接用两列骨架占满窗口，不再留下右侧空白。
    await page.getByTestId("nav-files").click();
    await expect(page.getByTestId("files-view")).toBeVisible();
    await expect(page.getByTestId("files-view")).not.toContainText("按会话汇总");
    const filesBox = await page.getByTestId("files-view").boundingBox();
    expect(filesBox?.width ?? 0).toBeGreaterThan(600);
    await expect(page.getByTestId("files-error")).toBeHidden();
    await expect(page.getByTestId("files-tabs")).toBeVisible();
    const row = page.locator('[data-testid^="file-item-"]').first();
    await expect(row).toContainText("quote.pdf");
    await expect(page.locator(".arch-month").first()).toBeVisible();

    // 按类型筛选：文件分类保留 PDF，图片分类为空。
    await page.getByTestId("files-tab-image").click();
    await expect(page.getByTestId("files-empty")).toBeVisible();
    await page.getByTestId("files-tab-file").click();
    await expect(page.locator('[data-testid^="file-item-"]')).toHaveCount(1);

    // 点击文件行展开预览，不跳走。
    await row.click();
    await expect(page.locator('[data-testid^="file-preview-"]')).toBeVisible();

    // 收藏一条文本消息，然后在收藏页查看并取消。
    await page.getByTestId("nav-chat").click();
    await expect(page.getByTestId("chat-view")).toBeVisible();
    await selectConversation(page, "Bob");
    const textRow = page.getByTestId("message-row").filter({ hasText: "记得收藏这条" });
    await messageAction(textRow, "favorite-message");
    await page.getByTestId("nav-favorites").click();
    await expect(page.getByTestId("favorites-view")).toBeVisible();
    await expect(page.getByTestId("favorites-view")).not.toContainText("原消息撤回后仍保留快照");
    const favBox = await page.getByTestId("favorites-view").boundingBox();
    expect(favBox?.width ?? 0).toBeGreaterThan(600);
    await expect(page.getByTestId("favorites-error")).toBeHidden();
    const favRow = page.locator('[data-testid^="favorite-item-"]').first();
    await expect(favRow).toContainText("记得收藏这条");

    await favRow.getByTestId("favorite-remove").click();
    await page.locator(".el-message-box .el-button--primary").click();
    await expect(page.getByTestId("favorites-empty")).toBeVisible();
  } finally {
    await context.close();
  }
});
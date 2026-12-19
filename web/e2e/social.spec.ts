import { expect, test } from "@playwright/test";

import { confirmDialog, loginAs } from "./helpers";
import { MockBackend } from "./mockBackend";

test("contacts, friend search, group creation and management work end to end", async ({ browser }) => {
  const backend = new MockBackend();
  const context = await browser.newContext();
  await backend.install(context);
  const page = await context.newPage();
  await loginAs(page, "alice");

  // Contacts page shows seeded friend and searches existing user.
  await page.getByTestId("nav-contacts").click();
  await expect(page.getByTestId("contacts-view")).toBeVisible();
  await expect(page.getByTestId("friend-item")).toContainText("Bob");
  await page.getByRole("tab", { name: "搜索用户" }).click();
  await page.getByTestId("user-search-input").fill("bob");
  await expect(page.getByTestId("user-search-item")).toContainText("Bob");
  await expect(page.getByTestId("user-search-item")).toContainText("已是好友");

  // Create a group from the groups page.
  await page.getByTestId("nav-groups").click();
  await expect(page.getByTestId("groups-view")).toBeVisible();
  await page.getByTestId("create-group").click();
  await page.getByTestId("create-group-name").fill("E2E测试群");
  await page.getByTestId("confirm-create-group").click();
  await expect(page).toHaveURL(/conversationId=/);

  await page.goto("/groups");
  await expect(page.getByTestId("group-item")).toContainText("E2E测试群");
  await page.getByTestId("manage-group").click();
  await expect(page.getByTestId("group-manage-drawer")).toBeVisible();
  await page.getByRole("tab", { name: "群公告" }).click();
  await page.getByTestId("notice-input").fill("周五开会");
  await page.getByTestId("publish-notice").click();
  await expect(page.getByTestId("notice-list")).toContainText("周五开会");

  // Bob discovers the group and applies to join.
  const bobContext = await browser.newContext();
  await backend.install(bobContext);
  const bob = await bobContext.newPage();
  await loginAs(bob, "bob");
  await bob.goto("/groups");
  await bob.getByTestId("group-search-input").fill("E2E测试群");
  await expect(bob.getByTestId("group-search-item")).toContainText("E2E测试群");
  await bob.getByTestId("apply-join-group").click();
  await bob.getByTestId("join-message-input").fill("请让我加入");
  await bob.getByTestId("confirm-join-group").click();
  await expect(bob.getByTestId("group-search-results")).toBeVisible();

  // Alice sees and accepts the join request in the manage drawer.
  await page.reload();
  await expect(page.getByTestId("group-item")).toContainText("E2E测试群");
  await page.getByTestId("manage-group").click();
  await page.getByRole("tab", { name: "群申请" }).click();
  await expect(page.getByTestId("join-request-list")).toContainText("Bob");
  await page.getByTestId("accept-join").click();
  await page.getByRole("tab", { name: "群成员" }).click();
  await expect(page.getByTestId("member-list")).toContainText("Bob");

  await bobContext.close();
  await context.close();
});

test("群公告最多保留两条：满额后可替换旧公告、编辑与删除", async ({ browser }) => {
  const backend = new MockBackend();
  const context = await browser.newContext();
  await backend.install(context);
  const page = await context.newPage();
  await loginAs(page, "alice");

  await page.getByTestId("nav-groups").click();
  await page.getByTestId("create-group").click();
  await page.getByTestId("create-group-name").fill("公告上限群");
  await page.getByTestId("confirm-create-group").click();
  await expect(page).toHaveURL(/conversationId=/);
  await page.goto("/groups");
  await page.getByTestId("manage-group").click();
  await page.getByRole("tab", { name: "群公告" }).click();

  await page.getByTestId("notice-input").fill("第一条公告");
  await page.getByTestId("publish-notice").click();
  await expect(page.getByTestId("notice-list")).toContainText("第一条公告");
  await page.getByTestId("notice-input").fill("第二条公告");
  await page.getByTestId("publish-notice").click();
  await expect(page.getByTestId("notice-list")).toContainText("第二条公告");
  await expect(page.getByTestId("notice-list").locator(".notice-item")).toHaveCount(2);

  // 满两条后输入新内容会走替换：默认选中第二条公告，替换后总数仍为 2
  await expect(page.getByTestId("notice-limit-hint")).toBeVisible();
  await page.getByTestId("notice-input").fill("替换后的公告");
  await page.getByTestId("publish-notice").click();
  await expect(page.getByTestId("notice-list")).toContainText("替换后的公告");
  await expect(page.getByTestId("notice-list").locator(".notice-item")).toHaveCount(2);

  // 编辑其中一条
  const firstItem = page.getByTestId("notice-list").locator(".notice-item").filter({ hasText: "第一条公告" });
  await firstItem.getByRole("button", { name: "编辑" }).click();
  await page.getByTestId("notice-input").fill("编辑后的第一条");
  await page.getByTestId("notice-save-edit").click();
  await expect(page.getByTestId("notice-list")).toContainText("编辑后的第一条");

  // 删除一条后恢复为未满状态，可以重新直接发布
  const editedItem = page.getByTestId("notice-list").locator(".notice-item").filter({ hasText: "编辑后的第一条" });
  await editedItem.getByRole("button", { name: "删除" }).click();
  await confirmDialog(page);
  await expect(page.getByTestId("notice-list").locator(".notice-item")).toHaveCount(1);
  await expect(page.getByTestId("notice-limit-hint")).toHaveCount(0);
  await page.getByTestId("notice-input").fill("删除后新增的公告");
  await page.getByTestId("publish-notice").click();
  await expect(page.getByTestId("notice-list").locator(".notice-item")).toHaveCount(2);
  await expect(page.getByTestId("notice-list")).toContainText("删除后新增的公告");
  await context.close();
});

test("修改好友备注后对话框标题、会话列表和通讯录同步更新", async ({ browser }) => {
  const backend = new MockBackend();
  const context = await browser.newContext();
  await backend.install(context);
  const page = await context.newPage();
  await loginAs(page, "alice");

  await page.getByTestId("conversation-item").filter({ hasText: "Bob" }).click();
  await expect(page.getByTestId("chat-header-title")).toHaveText("Bob");
  await page.getByTestId("open-chat-detail").click();
  await page.getByTestId("detail-peer-remark-edit").click();
  await page.getByTestId("detail-peer-remark-input").fill("老同学");
  await page.getByTestId("detail-peer-remark-input").press("Enter");

  await expect(page.getByTestId("chat-header-title")).toHaveText("老同学");
  await expect(page.getByTestId("conversation-item").filter({ hasText: "老同学" })).toBeVisible();

  await page.goto("/contacts");
  await expect(page.getByTestId("friend-item").filter({ hasText: "老同学" })).toBeVisible();
  await expect(page.getByTestId("contact-remark")).toContainText("老同学");

  // 刷新后本地备注仍生效
  await page.reload();
  await expect(page.getByTestId("friend-item").filter({ hasText: "老同学" })).toBeVisible();
  await context.close();
});

test("blocked friend remains recoverable after reload and can be unblocked", async ({ browser }) => {
  const backend = new MockBackend();
  const context = await browser.newContext();
  await backend.install(context);
  const page = await context.newPage();
  await loginAs(page, "alice");
  await page.getByTestId("nav-contacts").click();
  const bobRow = page.getByTestId("friend-item").filter({ hasText: "Bob" });
  await expect(bobRow).toBeVisible();
  await bobRow.getByRole("button", { name: "更多" }).click();
  await page.locator(".el-dropdown-menu__item").filter({ hasText: "加入黑名单" }).click();
  await confirmDialog(page);
  await expect(page.getByTestId("blocked-user-item")).toContainText("Bob");
  await expect(page.getByTestId("friend-item")).toHaveCount(0);

  await page.reload();
  await expect(page.getByTestId("contacts-view")).toBeVisible();
  await expect(page.getByTestId("blocked-user-item")).toContainText("Bob");
  await page.getByTestId("blocked-user-item").getByRole("button", { name: "取消拉黑" }).click();
  await confirmDialog(page);
  await expect(page.getByTestId("blocked-user-item")).toHaveCount(0);
  await expect(page.getByTestId("friend-item")).toContainText("Bob");
  await context.close();
});
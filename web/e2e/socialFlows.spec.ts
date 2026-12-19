import { expect, test } from "@playwright/test";

import { confirmDialog, loginAs, selectConversation, sendMessage } from "./helpers";
import { MockBackend } from "./mockBackend";

const GROUP_NAME = "验收全流程群";

test("好友出口链路：搜索、申请、撤回、同意、在线状态与单聊", async ({ browser }) => {
  const backend = new MockBackend();
  const aliceContext = await browser.newContext();
  await backend.install(aliceContext);
  const alice = await aliceContext.newPage();
  await loginAs(alice, "alice");
  await alice.getByTestId("nav-contacts").click();
  await alice.getByRole("tab", { name: "搜索用户" }).click();
  await alice.getByTestId("user-search-input").fill("carol");
  const carolResult = alice.getByTestId("user-search-item").filter({ hasText: "Carol" });
  await expect(carolResult).toBeVisible();
  await carolResult.getByTestId("add-friend").click();
  await alice.getByTestId("apply-message-input").fill("你好，我是 Alice");
  await alice.getByTestId("confirm-apply-friend").click();

  await alice.getByRole("tab", { name: "新的朋友" }).click();
  const sentSection = alice.getByTestId("sent-requests-section");
  await expect(sentSection).toContainText("Carol");
  await expect(sentSection).toContainText("待处理");
  await sentSection.getByTestId("cancel-request").click();
  await expect(sentSection).toContainText("已撤回");

  await alice.getByRole("tab", { name: "搜索用户" }).click();
  await alice.getByTestId("user-search-input").fill("");
  await alice.getByTestId("user-search-input").fill("carol");
  await expect(carolResult).toBeVisible();
  await carolResult.getByTestId("add-friend").click();
  await alice.getByTestId("apply-message-input").fill("再申请一次");
  await alice.getByTestId("confirm-apply-friend").click();

  const carolContext = await browser.newContext();
  await backend.install(carolContext);
  const carol = await carolContext.newPage();
  await loginAs(carol, "carol");
  await carol.getByTestId("nav-contacts").click();
  await carol.getByRole("tab", { name: "新的朋友" }).click();
  await expect(carol.getByTestId("friend-request-list").first()).toContainText("Alice");
  await carol.getByTestId("accept-request").first().click();
  await carol.getByRole("tab", { name: "好友" }).click();
  await expect(carol.getByTestId("friend-item").filter({ hasText: "Alice" })).toBeVisible();

  await alice.getByRole("tab", { name: "好友" }).click();
  const carolRow = alice.getByTestId("friend-item").filter({ hasText: "Carol" });
  await expect(carolRow).toBeVisible();
  await expect(carolRow.getByTestId("friend-online-dot")).toHaveCount(0);
  await carolContext.close();
  await expect(carolRow.getByTestId("friend-online-dot")).toHaveCount(0);

  const carolAgainContext = await browser.newContext();
  await backend.install(carolAgainContext);
  const carolAgain = await carolAgainContext.newPage();
  await loginAs(carolAgain, "carol");
  await expect(carolRow.getByTestId("friend-online-dot")).toHaveCount(0);

  await carolRow.getByTestId("open-chat").click();
  await expect(alice.getByTestId("chat-view")).toBeVisible();
  await expect(alice.getByTestId("chat-header-title")).toHaveText("Carol");
  await expect(alice.locator(".chat-header .status-dot")).toHaveCount(0);
  await sendMessage(alice, "你好 Carol");
  await expect(alice.getByTestId("message-text").filter({ hasText: "你好 Carol" })).toBeVisible();

  await selectConversation(carolAgain, "Alice");
  await expect(carolAgain.getByTestId("message-text").filter({ hasText: "你好 Carol" })).toBeVisible();
  await sendMessage(carolAgain, "收到啦");
  await expect(alice.getByTestId("message-text").filter({ hasText: "收到啦" })).toBeVisible();
  await carolAgainContext.close();
  await aliceContext.close();
});

test("群聊出口链路：建群、搜索申请、邀请、禁言、踢人、退群与解散", async ({ browser }) => {
  const backend = new MockBackend();
  const aliceContext = await browser.newContext();
  await backend.install(aliceContext);
  const alice = await aliceContext.newPage();
  await loginAs(alice, "alice");
  await alice.getByTestId("nav-groups").click();
  await alice.getByTestId("create-group").click();
  await alice.getByTestId("create-group-name").fill(GROUP_NAME);
  await alice.getByTestId("confirm-create-group").click();
  await expect(alice.getByTestId("chat-view")).toBeVisible();
  await alice.getByTestId("nav-groups").click();
  const createdRow = alice.getByTestId("group-item").filter({ hasText: GROUP_NAME });
  await expect(createdRow).toBeVisible();
  await createdRow.getByTestId("manage-group").click();
  const drawer = alice.locator(".el-drawer");
  await expect(drawer).toBeVisible();
  await expect(drawer.getByTestId("drawer-group-name")).toHaveText(GROUP_NAME);

  await drawer.getByTestId("open-invite").click();
  const inviteDialog = alice.getByRole("dialog", { name: "邀请成员" });
  await expect(inviteDialog).toBeVisible();
  await inviteDialog.locator(".el-select").click();
  await alice.locator(".el-select-dropdown__item:visible").filter({ hasText: /^Bob$/ }).click();
  await inviteDialog.getByRole("heading", { name: "邀请成员" }).click();
  await inviteDialog.getByTestId("confirm-invite").click();
  await expect(inviteDialog).toBeHidden();

  const carolContext = await browser.newContext();
  await backend.install(carolContext);
  const carol = await carolContext.newPage();
  await loginAs(carol, "carol");
  await carol.getByTestId("nav-groups").click();
  await carol.getByTestId("group-search-input").fill(GROUP_NAME);
  const searchRow = carol.getByTestId("group-search-item").filter({ hasText: GROUP_NAME });
  await expect(searchRow).toBeVisible();
  await searchRow.getByTestId("apply-join-group").click();
  await carol.getByTestId("join-message-input").fill("请让我加入");
  await carol.getByTestId("confirm-join-group").click();

  await alice.reload();
  await expect(alice.getByTestId("groups-view")).toBeVisible();
  await alice.getByTestId("group-item").filter({ hasText: GROUP_NAME }).getByTestId("manage-group").click();
  const drawer2 = alice.locator(".el-drawer");
  await expect(drawer2).toBeVisible();
  await drawer2.getByRole("tab", { name: "群申请" }).click();
  await expect(drawer2.getByTestId("join-request-list")).toContainText("Carol");
  await drawer2.getByTestId("accept-join").click();
  await drawer2.getByRole("tab", { name: "群成员" }).click();
  const carolMember = drawer2.locator('[data-testid="group-member-item"][data-user-id="3"]');
  await expect(carolMember).toBeVisible();
  const bobMember = drawer2.locator('[data-testid="group-member-item"][data-user-id="2"]');
  await expect(bobMember).toBeVisible();

  await carolMember.getByTestId("member-menu").click();
  await alice.locator(".el-dropdown-menu__item:visible").filter({ hasText: /^禁言$/ }).click();
  await alice.getByTestId("confirm-mute").click();
  await expect(carolMember).toContainText("已禁言");

  await carolMember.getByTestId("member-menu").click();
  await alice.locator(".el-dropdown-menu__item:visible").filter({ hasText: /^移出群聊$/ }).click();
  await confirmDialog(alice);
  await expect(carolMember).toHaveCount(0);

  const bobContext = await browser.newContext();
  await backend.install(bobContext);
  const bob = await bobContext.newPage();
  await loginAs(bob, "bob");
  await bob.getByTestId("nav-groups").click();
  await bob.getByRole("tab", { name: "我加入的群" }).click();
  const joinedRow = bob.getByTestId("group-item").filter({ hasText: GROUP_NAME });
  await expect(joinedRow).toBeVisible();
  await joinedRow.getByTestId("manage-group").click();
  const bobDrawer = bob.locator(".el-drawer");
  await expect(bobDrawer).toBeVisible();
  await bobDrawer.getByTestId("leave-group").click();
  await confirmDialog(bob);
  await expect(bob.getByTestId("group-item").filter({ hasText: GROUP_NAME })).toHaveCount(0);

  await drawer2.getByRole("tab", { name: "群资料" }).click();
  await drawer2.getByTestId("disband-group").click();
  await confirmDialog(alice);
  await expect(alice.getByTestId("group-item").filter({ hasText: GROUP_NAME })).toHaveCount(0);
  await carolContext.close();
  await bobContext.close();
  await aliceContext.close();
});
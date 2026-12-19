import { expect, test, type Browser, type BrowserContext, type Page } from "@playwright/test";

import { runtime } from "../src/config/runtime";
import { exactText, loginAs, messageAction, selectConversation, sendMessage } from "./helpers";
import { MockBackend } from "./mockBackend";

async function openUser(browser: Browser, backend: MockBackend, account: string) {
  const context = await browser.newContext();
  await backend.install(context);
  const page = await context.newPage();
  await loginAs(page, account);
  return { context, page };
}

async function setupPair(browser: Browser) {
  const backend = new MockBackend();
  const alice = await openUser(browser, backend, "alice");
  const bob = await openUser(browser, backend, "bob");
  await selectConversation(alice.page, "Bob");
  await selectConversation(bob.page, "Alice");
  return { backend, alice, bob };
}

async function closePair(ctxA: BrowserContext, ctxB: BrowserContext): Promise<void> {
  await ctxA.close();
  await ctxB.close();
}

async function rowFor(page: Page, text: string) {
  return page.getByTestId("message-row").filter({ hasText: text });
}

test("dual browser: realtime delivery, read receipt, recall, pin, dedupe and XSS safety", async ({ browser }) => {
  const { backend, alice, bob } = await setupPair(browser);

  await sendMessage(alice.page, "hello bob");
  await expect(exactText(alice.page, "hello bob")).toHaveCount(1);
  await expect(exactText(bob.page, "hello bob")).toHaveCount(1);

  // Bob is viewing the conversation, so receiving the push marks it read and notifies Alice.
  await expect((await rowFor(alice.page, "hello bob")).getByTestId("message-read")).toBeVisible();

  await sendMessage(bob.page, "hi alice");
  await expect(exactText(alice.page, "hi alice")).toHaveCount(1);

  // Bob recalls his own latest message; Alice sees the system tip and conversation preview.
  await messageAction(await rowFor(bob.page, "hi alice"), "recall-message");
  await expect(alice.page.getByTestId("message-recalled")).toContainText("消息已撤回");
  await expect(alice.page.locator(".conversation-preview")).toContainText("[消息已撤回]");

  // Pin state syncs across both browsers.
  await alice.page.getByTestId("pin-button").click();
  await expect(alice.page.getByTestId("pin-button")).toHaveAttribute("aria-label", "取消置顶");
  await expect(bob.page.getByTestId("conversation-item")).toContainText("置顶");

  // Duplicate push delivery is deduped by messageId.
  await sendMessage(alice.page, "dedupe-me");
  await expect(exactText(bob.page, "dedupe-me")).toHaveCount(1);
  backend.duplicateLastPush(100);
  await sendMessage(alice.page, "after-duplicate");
  await expect(exactText(bob.page, "after-duplicate")).toHaveCount(1);
  await expect(exactText(bob.page, "dedupe-me")).toHaveCount(1);

  // XSS payload stays plain text and never creates executable DOM.
  const xss = '<img src=x onerror="window.__xss=1">';
  await sendMessage(alice.page, xss);
  await expect(exactText(bob.page, xss)).toHaveCount(1);
  await expect(bob.page.locator('[data-testid="message-text"] img')).toHaveCount(0);
  expect(await bob.page.evaluate(() => (window as unknown as { __xss?: number }).__xss)).toBeUndefined();

  await closePair(alice.context, bob.context);
});

test("recall beyond 24 hours reports the limit and keeps the message", async ({ browser }) => {
  const { backend, alice, bob } = await setupPair(browser);
  await sendMessage(alice.page, "old message");
  await expect(exactText(bob.page, "old message")).toHaveCount(1);
  expect(backend.expireRecallByText("old message")).toBeGreaterThan(0);

  await messageAction(await rowFor(alice.page, "old message"), "recall-message");
  await expect(alice.page.getByTestId("page-error")).toHaveText("超过24小时不可撤回");
  await expect(exactText(alice.page, "old message")).toHaveCount(1);
  await expect(exactText(bob.page, "old message")).toHaveCount(1);
  await expect(bob.page.getByTestId("message-recalled")).toHaveCount(0);

  await closePair(alice.context, bob.context);
});

test("edit text within 24 hours syncs both sides and marks the bubble as edited", async ({ browser }) => {
  const { backend, alice, bob } = await setupPair(browser);
  await sendMessage(alice.page, "draft message");
  await expect(exactText(bob.page, "draft message")).toHaveCount(1);

  // 对方的消息不能编辑（右键菜单不出现编辑项）。
  await (await rowFor(bob.page, "draft message")).click({ button: "right" });
  await expect(bob.page.getByTestId("message-context-menu")).toBeVisible();
  await expect(bob.page.getByTestId("edit-message")).toHaveCount(0);
  await bob.page.keyboard.press("Escape");

  await messageAction(await rowFor(alice.page, "draft message"), "edit-message");
  const editInput = alice.page.getByTestId("message-edit-input");
  await expect(editInput).toHaveValue("draft message");
  await editInput.fill("edited message");
  await alice.page.getByTestId("message-edit-save").click();

  await expect(exactText(alice.page, "edited message")).toHaveCount(1);
  await expect(exactText(alice.page, "draft message")).toHaveCount(0);
  await expect((await rowFor(alice.page, "edited message")).getByTestId("message-edited")).toBeVisible();
  await expect(exactText(bob.page, "edited message")).toHaveCount(1);
  await expect(exactText(bob.page, "draft message")).toHaveCount(0);
  await expect((await rowFor(bob.page, "edited message")).getByTestId("message-edited")).toBeVisible();

  // 超过 24 小时的编辑被拒绝并保留原文。
  await sendMessage(alice.page, "too old to edit");
  await expect(exactText(bob.page, "too old to edit")).toHaveCount(1);
  expect(backend.expireEditByText("too old to edit")).toBeGreaterThan(0);
  await messageAction(await rowFor(alice.page, "too old to edit"), "edit-message");
  await alice.page.getByTestId("message-edit-input").fill("late change");
  await alice.page.getByTestId("message-edit-save").click();
  await expect(alice.page.getByTestId("message-edit-error")).toHaveText("超过24小时不可编辑");
  await expect(alice.page.getByTestId("message-edit-input")).toBeVisible();

  await alice.page.getByTestId("message-edit-cancel").click();
  await expect(exactText(alice.page, "too old to edit")).toHaveCount(1);
  await expect(exactText(alice.page, "late change")).toHaveCount(0);
  await expect(exactText(bob.page, "too old to edit")).toHaveCount(1);

  await closePair(alice.context, bob.context);
});

test("ACK timeout resends the same frame/clientMsgId without duplicate bubbles", async ({ browser }) => {
  const { backend, alice, bob } = await setupPair(browser);
  backend.dropNextSendAck = true;

  await sendMessage(alice.page, "ack-retry");
  await expect(exactText(bob.page, "ack-retry")).toHaveCount(1);
  await expect.poll(() => backend.receivedFrames.filter((f) => f.cmd === "msg.send").length).toBe(2);
  const sends = backend.receivedFrames.filter((f) => f.cmd === "msg.send");
  const clientIds = new Set(sends.map((f) => String(f.data?.clientMsgId ?? "")));
  expect(clientIds.size).toBe(1);
  const clientMsgId = [...clientIds][0]!;
  expect(backend.sendAttempts[`1:${clientMsgId}`]).toBe(2);

  await expect(exactText(alice.page, "ack-retry")).toHaveCount(1);
  await expect(alice.page.getByTestId("message-sending")).toHaveCount(0);
  await expect(exactText(bob.page, "ack-retry")).toHaveCount(1);

  await closePair(alice.context, bob.context);
});

test("disconnect reconnect pulls missed messages with a fresh ticket", async ({ browser }) => {
  const { backend, alice, bob } = await setupPair(browser);
  const ticketsBefore = backend.ticketRequests[2] ?? 0;

  backend.blockedTicketUsers.add(2);
  backend.dropUserConnections(2);
  await expect(bob.page.getByTestId("connection-label")).not.toHaveText("已连接");

  await sendMessage(alice.page, "offline-message");
  await expect(exactText(alice.page, "offline-message")).toHaveCount(1);
  await expect(exactText(bob.page, "offline-message")).toHaveCount(0);

  backend.blockedTicketUsers.delete(2);
  await expect(bob.page.getByTestId("connection-label")).toHaveText("已连接", {
    timeout: runtime.ws.reconnectMax + runtime.ws.reconnectJitter + runtime.http.timeout
  });
  await expect(exactText(bob.page, "offline-message")).toHaveCount(1);
  expect(backend.ticketRequests[2] ?? 0).toBeGreaterThan(ticketsBefore);

  await closePair(alice.context, bob.context);
});
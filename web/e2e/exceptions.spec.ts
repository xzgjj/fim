import { expect, test } from "@playwright/test";

import { runtime } from "../src/config/runtime";
import { loginAs, waitReconnectWindow } from "./helpers";
import { MockBackend } from "./mockBackend";

test("kick forces logout, shows notice and never reconnects", async ({ browser }) => {
  const backend = new MockBackend();
  const context = await browser.newContext();
  await backend.install(context);
  const page = await context.newPage();
  await loginAs(page, "alice");
  const ticketsBefore = backend.ticketRequests[1] ?? 0;
  const connectsBefore = backend.wsConnectCount[1] ?? 0;

  backend.kickUser(1, "测试踢下线");
  await expect(page).toHaveURL(/\/login$/);
  await expect(page.getByTestId("login-notice")).toContainText("测试踢下线");
  const session = await page.evaluate(() => window.localStorage.getItem("fim.session"));
  expect(session).toBeNull();

  await waitReconnectWindow(page);
  expect(backend.ticketRequests[1] ?? 0).toBe(ticketsBefore);
  expect(backend.wsConnectCount[1] ?? 0).toBe(connectsBefore);
  await context.close();
});

test("auth.expired refreshes token once and reconnects with a fresh ticket", async ({ browser }) => {
  const backend = new MockBackend();
  const context = await browser.newContext();
  await backend.install(context);
  const page = await context.newPage();
  await loginAs(page, "alice");
  const ticketsBefore = backend.ticketRequests[1] ?? 0;

  backend.expireAuth(1);
  await expect.poll(() => backend.refreshCalls).toBe(1);
  await expect(page.getByTestId("connection-label")).toHaveText("已连接", {
    timeout: runtime.ws.reconnectMax + runtime.http.timeout
  });
  expect(backend.ticketRequests[1] ?? 0).toBeGreaterThan(ticketsBefore);
  await expect(page.getByTestId("chat-view")).toBeVisible();
  await context.close();
});

test("auth.expired with failed refresh clears session and stops reconnecting", async ({ browser }) => {
  const backend = new MockBackend();
  const context = await browser.newContext();
  await backend.install(context);
  const page = await context.newPage();
  await loginAs(page, "alice");
  const ticketsBefore = backend.ticketRequests[1] ?? 0;
  backend.rejectRefresh = true;

  backend.expireAuth(1);
  await expect(page).toHaveURL(/\/login$/);
  await expect(page.getByTestId("login-notice")).toContainText("登录已失效");
  expect(backend.refreshCalls).toBe(1);
  const session = await page.evaluate(() => window.localStorage.getItem("fim.session"));
  expect(session).toBeNull();

  await waitReconnectWindow(page);
  expect(backend.ticketRequests[1] ?? 0).toBe(ticketsBefore);
  await context.close();
});

test("server.reconnect reconnects after the requested delay", async ({ browser }) => {
  const backend = new MockBackend();
  const context = await browser.newContext();
  await backend.install(context);
  const page = await context.newPage();
  await loginAs(page, "alice");
  const ticketsBefore = backend.ticketRequests[1] ?? 0;

  backend.sendServerReconnect(1, runtime.ws.reconnectBase);
  await expect.poll(() => backend.ticketRequests[1] ?? 0).toBeGreaterThan(ticketsBefore);
  await expect(page.getByTestId("connection-label")).toHaveText("已连接", {
    timeout: runtime.ws.reconnectBase + runtime.ws.reconnectJitter + runtime.http.timeout
  });
  await context.close();
});
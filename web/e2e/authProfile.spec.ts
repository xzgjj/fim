import { expect, test } from "@playwright/test";

import { fillLogin, loginAs } from "./helpers";
import { MockBackend } from "./mockBackend";

const TINY_PNG = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==",
  "base64"
);

test("registration auto-logs in and profile edits/avatar persist", async ({ browser }) => {
  const backend = new MockBackend();
  const context = await browser.newContext();
  await backend.install(context);
  const page = await context.newPage();

  await page.goto("/login");
  await page.getByTestId("auth-tab-register").click();
  await expect(page.getByTestId("auth-tab-register")).toHaveAttribute("aria-selected", "true");

  await page.getByTestId("login-account").fill("newuser01");
  await page.getByTestId("register-nickname").fill("新用户");
  await page.getByTestId("login-password").fill("Passw0rd123");
  await page.getByTestId("register-confirm").fill("Different123");
  await page.getByTestId("login-submit").click();
  await expect(page.getByTestId("login-error")).toHaveText("两次输入的密码不一致");

  await page.getByTestId("register-confirm").fill("Passw0rd123");
  await page.getByTestId("login-submit").click();
  await expect(page.getByTestId("chat-view")).toBeVisible();
  await expect(page.getByTestId("connection-label")).toHaveText("已连接");
  expect(backend.users.some((u) => u.account === "newuser01")).toBeTruthy();

  // Rail avatar opens the WeChat-style profile dialog.
  await page.locator(".rail-avatar").click();
  await expect(page.getByTestId("profile-dialog")).toBeVisible();
  await expect(page.getByTestId("profile-account")).toContainText("newuser01");

  await page.getByTestId("profile-nickname-input").fill("新昵称");
  await page.getByTestId("profile-signature-input").fill("微信风格资料卡");
  await page.getByTestId("profile-gender-select").selectOption("2");
  await page.getByTestId("save-profile").click();
  await expect(page.getByTestId("profile-dialog")).toBeHidden();
  await expect(page.getByTestId("user-avatar").first()).toHaveAttribute("title", "新昵称");

  // Uploading an avatar updates the account and loads through the avatar endpoint.
  await page.locator(".rail-avatar").click();
  await page.getByTestId("profile-avatar-input").setInputFiles({
    name: "avatar.png",
    mimeType: "image/png",
    buffer: TINY_PNG
  });
  await expect(page.getByTestId("profile-avatar-preview")).toBeVisible();
  await page.getByRole("button", { name: "取消" }).click();
  await page.locator(".rail-avatar").click();
  await expect(page.getByTestId("profile-dialog").getByTestId("avatar-img")).toBeVisible();
  const updated = backend.users.find((u) => u.account === "newuser01");
  expect(updated?.avatarFileId).toBeGreaterThan(0);

  // Logout returns to login and clears session.
  await page.getByTestId("profile-logout").click();
  await expect(page).toHaveURL(/\/login$/);
  await expect(page.getByPlaceholder("请输入账号")).toBeVisible();
  await context.close();
});

test("register validates accounts and rejects duplicates", async ({ browser }) => {
  const backend = new MockBackend();
  const context = await browser.newContext();
  await backend.install(context);
  const page = await context.newPage();
  await page.goto("/login");
  await page.getByTestId("auth-tab-register").click();
  backend.users.push({
    userId: 99,
    account: "dupuser01",
    password: "Passw0rd123",
    nickname: "Dup",
    avatarFileId: 0,
    signature: "",
    gender: 0
  });
  await page.getByTestId("login-account").fill("dupuser01");
  await page.getByTestId("register-nickname").fill("Alice2");
  await page.getByTestId("login-password").fill("Passw0rd123");
  await page.getByTestId("register-confirm").fill("Passw0rd123");
  await page.getByTestId("login-submit").click();
  await expect(page.getByTestId("login-error")).toContainText("已被注册");

  await page.getByTestId("login-account").fill("short");
  await page.getByTestId("login-submit").click();
  await expect(page.getByTestId("login-error")).toContainText("账号");
  await context.close();
});

test("contacts rail shows avatar/detail card and chat rail keeps layout", async ({ browser }) => {
  const backend = new MockBackend();
  const context = await browser.newContext();
  await backend.install(context);
  const page = await context.newPage();
  await loginAs(page, "alice");

  await page.getByTestId("nav-contacts").click();
  await expect(page.getByTestId("contacts-view")).toBeVisible();
  await page.getByTestId("friend-item").first().click();
  await expect(page.getByTestId("contact-detail")).toBeVisible();
  await expect(page.getByTestId("contact-detail")).toContainText("Bob");
  await expect(page.getByTestId("contact-detail").getByTestId("user-avatar")).toBeVisible();

  await page.getByTestId("detail-open-chat").click();
  await expect(page.getByTestId("chat-view")).toBeVisible();
  await expect(page.getByTestId("message-list")).toBeVisible();
  await expect(page.getByTestId("composer")).toBeVisible();
  await expect(page.getByTestId("composer-send")).toBeVisible();
  await context.close();
});
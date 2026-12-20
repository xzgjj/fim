import { expect, test, type Route } from "@playwright/test";

import { MockBackend } from "./mockBackend";

function ok(data: unknown): { status: number; body: string } {
  return { status: 200, body: JSON.stringify({ code: 0, message: "ok", data, traceId: "e2e" }) };
}

test("admin login, dashboard and user ban flow", async ({ browser }) => {
  const backend = new MockBackend();
  const context = await browser.newContext();
  await backend.install(context);
  let status = 0;
  await context.route("**/api/v1/admin/**", async (route: Route) => {
    const req = route.request();
    const path = new URL(req.url()).pathname.replace(/^\/api\/v1\/admin/, "");
    const result = path === "/login"
      ? ok({ token: "admin-token", expiresIn: 7200, admin: { adminId: 1, username: "root", role: "super" } })
      : path === "/stats/overview"
        ? ok({ totalUsers: 2, totalGroups: 1, todayNewUsers: 1, todayActiveUsers: 1, todayMessages: 3, todayFiles: 0, todayRecalls: 0, onlineConnections: 1 })
        : path === "/stats/daily"
          ? ok({ items: [{ date: "2026-12-19", newUsers: 1, activeUsers: 1, messages: 3, groups: 1, files: 0, recalls: 0 }] })
          : path.startsWith("/users/")
            ? ok({})
            : ok({ items: [{ userId: 7, account: "alice", nickname: "Alice", status, createdAt: 1 }], total: 1, hasMore: false });
    if (req.method() === "PUT" && path.startsWith("/users/")) {
      status = (JSON.parse(req.postData() ?? "{}") as { status?: number }).status ?? 1;
    }
    await route.fulfill({ status: result.status, contentType: "application/json", body: result.body });
  });
  const page = await context.newPage();
  await page.goto("/admin/login");
  await expect(page).toHaveURL(/\/admin\/login$/);
  await page.locator("input[autocomplete=username]").fill("root");
  await page.locator("input[autocomplete=current-password]").fill("pw");
  await page.getByRole("button", { name: "登录" }).click();
  await expect(page.getByRole("heading", { name: "概览" })).toBeVisible();
  await expect(page.getByText("用户总数")).toBeVisible();
  await page.getByRole("link", { name: "用户管理" }).click();
  await expect(page.getByRole("cell", { name: "alice", exact: true })).toBeVisible();
  await page.getByRole("button", { name: "封禁" }).click();
  const banDialog = page.getByRole("dialog");
  await expect(banDialog).toBeVisible();
  await banDialog.locator("input").fill("联调封禁原因");
  await banDialog.getByRole("button", { name: "确定" }).click();
  await expect(page.getByRole("cell", { name: "已封禁", exact: true })).toBeVisible();
  await page.getByRole("button", { name: "解封" }).click();
  const unbanDialog = page.getByRole("dialog");
  await expect(unbanDialog).toBeVisible();
  await unbanDialog.locator("input").fill("联调解封原因");
  await unbanDialog.getByRole("button", { name: "确定" }).click();
  await expect(page.getByRole("cell", { name: "正常", exact: true })).toBeVisible();

  // Cancelling a confirmation must not issue a write request.
  let writeCalls = 0;
  await context.route("**/api/v1/admin/users/*/status", async (route: Route) => {
    if (route.request().method() === "PUT") writeCalls += 1;
    await route.continue();
  });
  await page.getByRole("button", { name: "封禁" }).click();
  const cancelDialog = page.getByRole("dialog");
  await expect(cancelDialog).toBeVisible();
  await cancelDialog.getByRole("button", { name: "取消" }).click();
  await expect(page.getByRole("cell", { name: "正常", exact: true })).toBeVisible();
  expect(writeCalls).toBe(0);
  await context.close();
});

test("operator cannot open super-only admin pages or write", async ({ browser }) => {
  const backend = new MockBackend();
  const context = await browser.newContext();
  await backend.install(context);
  await context.route("**/api/v1/admin/**", async (route: Route) => {
    const req = route.request();
    const path = new URL(req.url()).pathname.replace(/^\/api\/v1\/admin/, "");
    if (path === "/login") {
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: ok({ token: "operator-token", expiresIn: 7200, admin: { adminId: 2, username: "ops", role: "operator" } }).body
      });
      return;
    }
    if (req.method() === "PUT") {
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ code: 20003, message: "无权限执行该操作", data: null, traceId: "e2e" })
      });
      return;
    }
    if (path === "/stats/overview") {
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: ok({ totalUsers: 1, totalGroups: 0, todayNewUsers: 0, todayActiveUsers: 0, todayMessages: 0, todayFiles: 0, todayRecalls: 0, onlineConnections: 0 }).body
      });
      return;
    }
    if (path === "/stats/daily") {
      await route.fulfill({ status: 200, contentType: "application/json", body: ok({ items: [] }).body });
      return;
    }
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: ok({ items: [{ userId: 7, account: "alice", nickname: "Alice", status: 0, createdAt: 1 }], total: 1, hasMore: false }).body
    });
  });
  const page = await context.newPage();
  await page.goto("/admin/login");
  await page.locator("input[autocomplete=username]").fill("ops");
  await page.locator("input[autocomplete=current-password]").fill("pw");
  await page.getByRole("button", { name: "登录" }).click();
  await expect(page.getByRole("heading", { name: "概览" })).toBeVisible();
  await expect(page.getByRole("link", { name: "系统配置" })).toHaveCount(0);
  await expect(page.getByRole("link", { name: "公告管理" })).toHaveCount(0);
  await page.goto("/admin/configs");
  await expect(page).toHaveURL(/\/admin\/dashboard$/);
  await page.getByRole("link", { name: "用户管理" }).click();
  await expect(page.getByRole("button", { name: "封禁" })).toHaveCount(0);
  await page.evaluate(() => {
    localStorage.setItem("fim.admin.session", JSON.stringify({
      token: "operator-token",
      admin: { adminId: 2, username: "ops", role: "operator" },
      expiresAt: Date.now() + 3600000
    }));
  });
  await context.close();
});

test("admin forced password change on first login", async ({ browser }) => {
  const backend = new MockBackend();
  const context = await browser.newContext();
  await backend.install(context);
  let changedBody: { oldPassword?: string; newPassword?: string } = {};
  await context.route("**/api/v1/admin/**", async (route: Route) => {
    const req = route.request();
    const path = new URL(req.url()).pathname.replace(/^\/api\/v1\/admin/, "");
    if (path === "/login") {
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: ok({
          token: "initial-token",
          expiresIn: 7200,
          admin: { adminId: 1, username: "admin", role: "super", mustChangePassword: true }
        }).body
      });
      return;
    }
    if (path === "/password") {
      expect(req.headers()["authorization"]).toBe("Bearer initial-token");
      changedBody = JSON.parse(req.postData() ?? "{}") as typeof changedBody;
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: ok({ token: "fresh-token", expiresIn: 7200, admin: { adminId: 1, username: "admin", role: "super" } }).body
      });
      return;
    }
    if (path === "/stats/overview") {
      expect(req.headers()["authorization"]).toBe("Bearer fresh-token");
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: ok({ totalUsers: 1, totalGroups: 0, todayNewUsers: 0, todayActiveUsers: 0, todayMessages: 0, todayFiles: 0, todayRecalls: 0, onlineConnections: 0 }).body
      });
      return;
    }
    await route.fulfill({ status: 200, contentType: "application/json", body: ok({ items: [] }).body });
  });
  const page = await context.newPage();
  await page.goto("/admin/login");
  await page.locator("input[autocomplete=username]").fill("admin");
  await page.locator("input[autocomplete=current-password]").fill("initial-pass1");
  await page.getByRole("button", { name: "登录" }).click();
  await expect(page).toHaveURL(/\/admin\/password$/);
  await expect(page.getByText("首次登录须修改初始密码")).toBeVisible();
  await page.goto("/admin/dashboard");
  await expect(page).toHaveURL(/\/admin\/password$/);
  await page.locator("input[autocomplete=current-password]").fill("initial-pass1");
  await page.locator("input[autocomplete=new-password]").first().fill("short1");
  await page.locator("input[autocomplete=new-password]").nth(1).fill("short1");
  await page.getByRole("button", { name: "修改密码" }).click();
  await expect(page.getByText("新密码长度需为 8-72 位")).toBeVisible();
  await page.locator("input[autocomplete=new-password]").first().fill("StrongPass123");
  await page.locator("input[autocomplete=new-password]").nth(1).fill("StrongPass123");
  await page.getByRole("button", { name: "修改密码" }).click();
  await expect(page).toHaveURL(/\/admin\/dashboard$/);
  expect(changedBody).toEqual({ oldPassword: "initial-pass1", newPassword: "StrongPass123" });
  await expect(page.getByRole("heading", { name: "概览" })).toBeVisible();
  const session = await page.evaluate(() => localStorage.getItem("fim.admin.session"));
  expect(session).toContain("fresh-token");
  await context.close();
});

test("admin 20003/20001 clears session and redirects to admin login", async ({ browser }) => {
  const backend = new MockBackend();
  const context = await browser.newContext();
  await backend.install(context);
  await context.route("**/api/v1/admin/stats/overview", async (route: Route) => {
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ code: 20003, message: "无权限执行该操作", data: null, traceId: "e2e" })
    });
  });
  const page = await context.newPage();
  await page.goto("/admin/login");
  await page.evaluate(() => {
    localStorage.setItem("fim.admin.session", JSON.stringify({
      token: "expired-token",
      admin: { adminId: 1, username: "root", role: "operator" },
      expiresAt: Date.now() + 3600000
    }));
  });
  await page.goto("/admin/dashboard");
  await expect(page).toHaveURL(/\/admin\/login$/);
  const session = await page.evaluate(() => localStorage.getItem("fim.admin.session"));
  expect(session).toBeNull();
  await context.close();
});
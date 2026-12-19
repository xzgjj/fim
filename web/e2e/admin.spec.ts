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
  await expect(page.getByRole("cell", { name: "已封禁", exact: true })).toBeVisible();
  await page.getByRole("button", { name: "解封" }).click();
  await expect(page.getByRole("cell", { name: "正常", exact: true })).toBeVisible();
  await context.close();
});
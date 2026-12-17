import { defineConfig, devices } from "@playwright/test";

import { runtime } from "./src/config/runtime";
import { WEB_DEV_PORT } from "./ports";

const baseURL = `http://127.0.0.1:${WEB_DEV_PORT}`;

export default defineConfig({
  testDir: "./e2e",
  timeout: runtime.http.timeout * 3,
  expect: { timeout: runtime.http.timeout },
  fullyParallel: false,
  workers: 1,
  reporter: [["list"]],
  outputDir: "../build/playwright-results",
  use: {
    baseURL,
    headless: true,
    trace: "off",
    screenshot: "off",
    video: "off"
  },
  projects: [{ name: "chromium", use: { ...devices["Desktop Chrome"] } }],
  webServer: {
    command: `pnpm exec vite --host 127.0.0.1 --port ${WEB_DEV_PORT}`,
    url: `${baseURL}/login`,
    reuseExistingServer: true,
    timeout: runtime.http.timeout * 3
  }
});
import { fileURLToPath, URL } from "node:url";

import vue from "@vitejs/plugin-vue";
import { defineConfig } from "vitest/config";

import { DEFAULT_BACKEND_PORT, WEB_DEV_PORT } from "./ports.ts";

const backendTarget = process.env.FIM_DEV_BACKEND ?? `http://127.0.0.1:${DEFAULT_BACKEND_PORT}`;

export default defineConfig({
  plugins: [vue()],
  resolve: {
    alias: {
      "@": fileURLToPath(new URL("./src", import.meta.url))
    }
  },
  server: {
    port: WEB_DEV_PORT,
    proxy: {
      "/api": { target: backendTarget, changeOrigin: true },
      "/ws": { target: backendTarget, ws: true, changeOrigin: true }
    }
  },
  build: {
    outDir: fileURLToPath(new URL("../build/web", import.meta.url)),
    emptyOutDir: true
  },
  test: {
    environment: "jsdom",
    include: ["tests/unit/**/*.spec.ts"],
    globals: true,
    setupFiles: ["tests/unit/setup.ts"],
    restoreMocks: true
  }
});
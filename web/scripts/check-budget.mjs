#!/usr/bin/env node
/**
 * Checks the built front-end asset size against runtime.ui.bundleBudgetKb.
 * Writes a machine-readable record to build/web-budget.json and exits non-zero
 * when the gzip total of JS + CSS assets exceeds the configured budget.
 */
import { existsSync, mkdirSync, readFileSync, readdirSync, statSync, writeFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { gzipSync } from "node:zlib";

const here = path.dirname(fileURLToPath(import.meta.url));
const webRoot = path.resolve(here, "..");
const buildRoot = path.resolve(webRoot, "..", "build");
const assetsDir = path.join(buildRoot, "web", "assets");

function fail(message) {
  console.error(`[check-budget] ${message}`);
  process.exit(1);
}

if (!existsSync(assetsDir)) {
  fail(`assets directory missing: ${assetsDir} (run pnpm build first)`);
}

const runtimeModule = await import(pathToFileURL(path.join(webRoot, "src", "config", "runtime.ts")).href);
const runtime = runtimeModule.runtime;
const budgetKb = runtime.ui.bundleBudgetKb;

const files = readdirSync(assetsDir)
  .filter((name) => name.endsWith(".js") || name.endsWith(".css"))
  .sort()
  .map((name) => {
    const full = path.join(assetsDir, name);
    const raw = readFileSync(full);
    return {
      name,
      rawBytes: statSync(full).size,
      gzipBytes: gzipSync(raw).length
    };
  });

if (files.length === 0) fail("no built JS/CSS assets found");

const totalRawBytes = files.reduce((sum, file) => sum + file.rawBytes, 0);
const totalGzipBytes = files.reduce((sum, file) => sum + file.gzipBytes, 0);
const budgetBytes = budgetKb * 1024;
const pass = totalGzipBytes <= budgetBytes;

const record = {
  measuredAt: new Date().toISOString(),
  metric: "gzip",
  scope: "build/web/assets/*.{js,css}",
  budgetKb,
  totalGzipKb: Number((totalGzipBytes / 1024).toFixed(2)),
  totalRawKb: Number((totalRawBytes / 1024).toFixed(2)),
  pass,
  files: files.map((file) => ({
    name: file.name,
    rawKb: Number((file.rawBytes / 1024).toFixed(2)),
    gzipKb: Number((file.gzipBytes / 1024).toFixed(2))
  }))
};

mkdirSync(buildRoot, { recursive: true });
writeFileSync(path.join(buildRoot, "web-budget.json"), `${JSON.stringify(record, null, 2)}\n`, "utf8");
console.log(
  `[check-budget] gzip=${record.totalGzipKb}KB raw=${record.totalRawKb}KB budget=${budgetKb}KB -> ${
    pass ? "PASS" : "FAIL"
  } (record: build/web-budget.json)`
);
if (!pass) process.exit(1);
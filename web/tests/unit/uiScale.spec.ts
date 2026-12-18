import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  applyUiScale,
  computeUiScale,
  installUiScale,
  setUiScaleMode,
  startUiScale,
  UI_SCALE_MAX,
  UI_SCALE_MIN
} from "@/composables/uiScale";

describe("computeUiScale", () => {
  it("以 1440x900 为基准返回 1", () => {
    expect(computeUiScale(1440, 900)).toBe(1);
  });

  it("取宽高需求中更小的一侧，保证内容完整可见", () => {
    // 宽 2880 想放大 2 倍，但高只有 900，只能按高度保持 1
    expect(computeUiScale(2880, 900)).toBe(1);
    // 高 1800 想放大 2 倍，但宽只有 1440
    expect(computeUiScale(1440, 1800)).toBe(1);
  });

  it("小屏按比例缩小并受下限约束", () => {
    expect(computeUiScale(1152, 720)).toBe(0.85);
    expect(computeUiScale(640, 480)).toBe(UI_SCALE_MIN);
  });

  it("大屏按比例放大并受上限约束", () => {
    expect(computeUiScale(2160, 1350)).toBe(1.25);
    expect(computeUiScale(3840, 2160)).toBe(UI_SCALE_MAX);
  });

  it("非法视口回退到 1", () => {
    expect(computeUiScale(0, 900)).toBe(1);
    expect(computeUiScale(-10, 900)).toBe(1);
    expect(computeUiScale(Number.NaN, 900)).toBe(1);
  });

  it("支持自定义基准与上下限", () => {
    expect(computeUiScale(1000, 1000, { baseWidth: 1000, baseHeight: 1000 })).toBe(1);
    expect(computeUiScale(400, 400, { baseWidth: 1000, baseHeight: 1000, min: 0.5 })).toBe(0.5);
  });
});

describe("applyUiScale", () => {
  it("把缩放写入根节点 CSS 变量", () => {
    applyUiScale(1.1);
    expect(document.documentElement.style.getPropertyValue("--ui-scale")).toBe("1.1");
    expect(document.documentElement.style.getPropertyValue("--app-w")).toContain("/ 1.1");
  });

  it("非法系数回退为 1", () => {
    applyUiScale(Number.NaN);
    expect(document.documentElement.style.getPropertyValue("--ui-scale")).toBe("1");
  });
});

describe("startUiScale", () => {
  beforeEach(() => {
    vi.stubGlobal("innerWidth", 1440);
    vi.stubGlobal("innerHeight", 900);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("自动模式响应 resize 并合并到下一帧", async () => {
    const handle = startUiScale("auto");
    expect(document.documentElement.style.getPropertyValue("--ui-scale")).toBe("1");
    vi.stubGlobal("innerWidth", 1152);
    vi.stubGlobal("innerHeight", 720);
    window.dispatchEvent(new Event("resize"));
    await new Promise((resolve) => requestAnimationFrame(() => resolve(null)));
    expect(document.documentElement.style.getPropertyValue("--ui-scale")).toBe("0.85");
    handle.dispose();
  });

  it("固定模式不响应 resize，但 setMode 会立即应用", async () => {
    const handle = startUiScale(1.2);
    expect(document.documentElement.style.getPropertyValue("--ui-scale")).toBe("1.2");
    window.dispatchEvent(new Event("resize"));
    await new Promise((resolve) => requestAnimationFrame(() => resolve(null)));
    expect(document.documentElement.style.getPropertyValue("--ui-scale")).toBe("1.2");
    handle.setMode("auto");
    expect(document.documentElement.style.getPropertyValue("--ui-scale")).toBe("1");
    handle.dispose();
  });
});

describe("installUiScale / setUiScaleMode", () => {
  beforeEach(() => {
    vi.stubGlobal("innerWidth", 1920);
    vi.stubGlobal("innerHeight", 1080);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("重复安装只保留最新一个监听，手动模式可改回自动", () => {
    installUiScale("auto");
    installUiScale(1.1);
    expect(document.documentElement.style.getPropertyValue("--ui-scale")).toBe("1.1");
    setUiScaleMode("auto");
    // 1920x1080 相对 1440x900 为 1.2，被上限 1.25 允许
    expect(document.documentElement.style.getPropertyValue("--ui-scale")).toBe("1.2");
    setUiScaleMode(0.9);
    expect(document.documentElement.style.getPropertyValue("--ui-scale")).toBe("0.9");
  });
});
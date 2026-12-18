/**
 * 视口自适应缩放（viewport adaptive scale）。
 *
 * 桌面端 IM 的阅读密度接近固定像素稿，直接在 1366×768 与 2560×1440 之间拉伸
 * 会出现“字太小/元素太大”的两种极端。这里按设计稿基准（1440×900）换算一个
 * 缩放系数，整屏等比放大或缩小，保证字号、间距、图标比例始终一致。
 */

/** 缩放系数的可调范围，避免超宽屏无限放大或小屏压缩到不可读。 */
export const UI_SCALE_MIN = 0.85;
export const UI_SCALE_MAX = 1.25;

/** 设计稿基准尺寸（与 styles.css 中固定像素稿一致）。 */
export const UI_BASE_WIDTH = 1440;
export const UI_BASE_HEIGHT = 900;

export interface UiScaleOptions {
  min?: number;
  max?: number;
  baseWidth?: number;
  baseHeight?: number;
}

function clamp(value: number, min: number, max: number): number {
  return Math.min(max, Math.max(min, value));
}

/**
 * 计算缩放系数：取宽、高两个方向需求中更小的一个，保证内容始终完整可见。
 * 非法或非正的视口尺寸回退到 1，便于 SSR / 测试环境稳定运行。
 */
export function computeUiScale(width: number, height: number, options: UiScaleOptions = {}): number {
  const min = options.min ?? UI_SCALE_MIN;
  const max = options.max ?? UI_SCALE_MAX;
  const baseWidth = options.baseWidth ?? UI_BASE_WIDTH;
  const baseHeight = options.baseHeight ?? UI_BASE_HEIGHT;
  if (!Number.isFinite(width) || !Number.isFinite(height) || width <= 0 || height <= 0) return 1;
  if (baseWidth <= 0 || baseHeight <= 0) return 1;
  const raw = Math.min(width / baseWidth, height / baseHeight);
  const rounded = Math.round(raw * 100) / 100;
  return clamp(rounded, min, max);
}

function viewportSize(): { width: number; height: number } {
  const doc = globalThis.document;
  if (doc?.documentElement) {
    return {
      width: doc.documentElement.clientWidth || globalThis.innerWidth || 0,
      height: doc.documentElement.clientHeight || globalThis.innerHeight || 0
    };
  }
  return { width: globalThis.innerWidth || 0, height: globalThis.innerHeight || 0 };
}

/**
 * 把缩放系数写到根节点 CSS 变量上；页面用 `--app-w/--app-h` 作为画布尺寸，
 * `#app` 通过 zoom 等比缩放，从而让 100% 宽度铺满真实视口。
 */
export function applyUiScale(scale: number): void {
  const root = globalThis.document?.documentElement;
  if (!root) return;
  const safe = Number.isFinite(scale) && scale > 0 ? scale : 1;
  const normalized = Math.round(safe * 1000) / 1000;
  root.style.setProperty("--ui-scale", String(normalized));
  root.style.setProperty("--app-w", `calc(100vw / ${normalized})`);
  root.style.setProperty("--app-h", `calc(100vh / ${normalized})`);
}

export interface UiScaleHandle {
  /** 手动固定缩放系数，传 "auto" 恢复按视口自适应。 */
  setMode(mode: "auto" | number): void;
  dispose(): void;
}

/**
 * 启动自适应缩放：自动模式下监听窗口尺寸变化（下一帧合并处理）。
 * 手动模式只应用固定系数，不再响应 resize。
 */
export function startUiScale(initial: "auto" | number = "auto"): UiScaleHandle {
  let mode: "auto" | number = initial;
  let frame = 0;
  const win = globalThis.window;

  const applyAuto = (): void => {
    const { width, height } = viewportSize();
    applyUiScale(computeUiScale(width, height));
  };

  const onResize = (): void => {
    if (mode !== "auto" || !win) return;
    if (frame) return;
    frame = win.requestAnimationFrame(() => {
      frame = 0;
      applyAuto();
    });
  };

  const setMode = (next: "auto" | number): void => {
    mode = next;
    if (next === "auto") applyAuto();
    else applyUiScale(next);
  };

  setMode(initial);
  win?.addEventListener("resize", onResize, { passive: true });

  return {
    setMode,
    dispose(): void {
      win?.removeEventListener("resize", onResize);
      if (frame && win) win.cancelAnimationFrame(frame);
      frame = 0;
    }
  };
}

/** 全局单例：应用启动时安装一次，设置页改缩放比例时复用同一个监听。 */
let activeHandle: UiScaleHandle | undefined;

export function installUiScale(mode: "auto" | number = "auto"): void {
  activeHandle?.dispose();
  activeHandle = startUiScale(mode);
}

export function setUiScaleMode(mode: "auto" | number): void {
  if (!activeHandle) {
    installUiScale(mode);
    return;
  }
  activeHandle.setMode(mode);
}
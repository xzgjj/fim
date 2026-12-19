/**
 * 浏览器端的“默认保存文件夹”能力封装。
 *
 * 使用 File System Access API 让用户显式选择文件夹并授权写入；句柄持久化在
 * IndexedDB，刷新后仍可恢复。浏览器不支持该 API 时降级为普通下载，由浏览器
 * 接管保存位置。
 */

import { t } from "@/i18n/locales";

export interface WritableFileLike {
  createWritable(): Promise<{ write(data: BlobPart): Promise<void>; close(): Promise<void> }>;
}

export interface SaveDirectoryHandle {
  name: string;
  getFileHandle(name: string, options?: { create?: boolean }): Promise<WritableFileLike>;
  queryPermission?(descriptor: { mode: "readwrite" }): Promise<PermissionState>;
  requestPermission?(descriptor: { mode: "readwrite" }): Promise<PermissionState>;
}

interface DirectoryPickerWindow extends Window {
  showDirectoryPicker?: (options?: { mode?: "read" | "readwrite" }) => Promise<SaveDirectoryHandle>;
  __FIM_OPEN_FOLDER__?: (name: string) => void;
}

export class FileManagerError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "FileManagerError";
  }
}

const DB_NAME = "fim-file-manager";
const STORE_NAME = "handles";
const HANDLE_KEY = "save-directory";
let activeHandle: SaveDirectoryHandle | null = null;
let restored = false;

function pickerWindow(): DirectoryPickerWindow | undefined {
  return typeof window === "undefined" ? undefined : (window as DirectoryPickerWindow);
}

export function supportsDirectoryPicker(): boolean {
  return typeof pickerWindow()?.showDirectoryPicker === "function";
}

function openDatabase(): Promise<IDBDatabase | undefined> {
  if (typeof indexedDB === "undefined") return Promise.resolve(undefined);
  return new Promise((resolve) => {
    let request: IDBOpenDBRequest;
    try {
      request = indexedDB.open(DB_NAME, 1);
    } catch {
      resolve(undefined);
      return;
    }
    request.onupgradeneeded = () => {
      const db = request.result;
      if (!db.objectStoreNames.contains(STORE_NAME)) db.createObjectStore(STORE_NAME);
    };
    request.onsuccess = () => resolve(request.result);
    request.onerror = () => resolve(undefined);
  });
}

async function persistHandle(handle: SaveDirectoryHandle): Promise<void> {
  const db = await openDatabase();
  if (!db) return;
  await new Promise<void>((resolve) => {
    try {
      const tx = db.transaction(STORE_NAME, "readwrite");
      tx.objectStore(STORE_NAME).put(handle, HANDLE_KEY);
      tx.oncomplete = () => resolve();
      tx.onerror = () => resolve();
    } catch {
      resolve();
    }
  });
}

async function loadStoredHandle(): Promise<SaveDirectoryHandle | null> {
  const db = await openDatabase();
  if (!db) return null;
  return new Promise((resolve) => {
    try {
      const request = db.transaction(STORE_NAME, "readonly").objectStore(STORE_NAME).get(HANDLE_KEY);
      request.onsuccess = () => resolve((request.result as SaveDirectoryHandle | undefined) ?? null);
      request.onerror = () => resolve(null);
    } catch {
      resolve(null);
    }
  });
}

/** 读取或惰性恢复已授权的保存文件夹句柄。 */
export async function ensureSaveDirectory(): Promise<SaveDirectoryHandle | null> {
  if (activeHandle) return activeHandle;
  if (restored) return null;
  restored = true;
  activeHandle = await loadStoredHandle();
  return activeHandle;
}

/** 让用户选择默认保存文件夹；取消返回 null。 */
export async function pickSaveDirectory(): Promise<string | null> {
  const picker = pickerWindow()?.showDirectoryPicker;
  if (!picker) throw new FileManagerError(t("当前浏览器不支持选择保存文件夹，请使用浏览器默认下载目录"));
  try {
    const handle = await picker({ mode: "readwrite" });
    activeHandle = handle;
    restored = true;
    await persistHandle(handle);
    return handle.name;
  } catch (err) {
    const name = (err as { name?: unknown } | null)?.name;
    if (name === "AbortError") return null;
    if (name === "SecurityError") {
      throw new FileManagerError(t("需要用户手势才能选择保存文件夹"));
    }
    throw new FileManagerError(t("选择保存文件夹失败，请重试"));
  }
}

async function ensureWritePermission(handle: SaveDirectoryHandle, allowPrompt: boolean): Promise<boolean> {
  if (typeof handle.queryPermission === "function") {
    const state = await handle.queryPermission({ mode: "readwrite" });
    if (state === "granted") return true;
    if (state === "denied" || !allowPrompt || typeof handle.requestPermission !== "function") return false;
  }
  if (typeof handle.requestPermission === "function") {
    return (await handle.requestPermission({ mode: "readwrite" })) === "granted";
  }
  return true;
}

/**
 * 把响应正文写入已选保存文件夹。未设置文件夹、权限不足或写入失败时返回 false，
 * 调用方据此回退到浏览器下载。
 */
export async function writeBlobToDirectory(
  filename: string,
  loadBlob: () => Promise<Blob>,
  options: { allowPrompt?: boolean } = {}
): Promise<boolean> {
  const handle = await ensureSaveDirectory();
  if (!handle) return false;
  try {
    if (!(await ensureWritePermission(handle, options.allowPrompt ?? false))) return false;
    const file = await handle.getFileHandle(filename, { create: true });
    const blob = await loadBlob();
    const writable = await file.createWritable();
    await writable.write(blob);
    await writable.close();
    return true;
  } catch {
    return false;
  }
}

/**
 * 激活并确认默认保存文件夹的可访问性，返回文件夹名。纯浏览器无法唤起系统文件
 * 管理器，若宿主注入了 __FIM_OPEN_FOLDER__ 桥接则交给宿主打开。
 */
export async function openSaveDirectory(): Promise<string | null> {
  const handle = await ensureSaveDirectory();
  if (!handle) return null;
  let granted = true;
  if (typeof handle.queryPermission === "function") {
    granted = (await handle.queryPermission({ mode: "readwrite" })) === "granted";
  }
  if (!granted && typeof handle.requestPermission === "function") {
    granted = (await handle.requestPermission({ mode: "readwrite" })) === "granted";
  }
  if (!granted) return null;
  pickerWindow()?.__FIM_OPEN_FOLDER__?.(handle.name);
  return handle.name;
}

/** 仅供单测重置模块内缓存。 */
export function resetFileManagerState(): void {
  activeHandle = null;
  restored = false;
}
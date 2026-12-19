import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { fileApi } from "@/api/file";
import { autoDownloadFile, DownloadError, downloadFile } from "@/media/download";
import {
  FileManagerError,
  openSaveDirectory,
  pickSaveDirectory,
  resetFileManagerState,
  supportsDirectoryPicker,
  writeBlobToDirectory
} from "@/media/fileStorage";

vi.mock("@/api/file", () => ({
  fileApi: {
    upload: vi.fn(),
    getAccess: vi.fn(),
    getDownloadAccess: vi.fn(),
    download: vi.fn(),
    deleteFile: vi.fn()
  }
}));

interface FakeDirectory {
  name: string;
  written: Map<string, BlobPart[]>;
  createWritable: () => Promise<{ write: (data: BlobPart) => Promise<void>; close: () => Promise<void> }>;
  queryPermission: () => Promise<PermissionState>;
  requestPermission: () => Promise<PermissionState>;
  getFileHandle: (name: string) => Promise<{ createWritable: FakeDirectory["createWritable"] }>;
}

function fakeDirectory(name = "FIM Files", permission: PermissionState = "granted"): FakeDirectory {
  const written = new Map<string, BlobPart[]>();
  const directory: FakeDirectory = {
    name,
    written,
    queryPermission: vi.fn(async () => permission),
    requestPermission: vi.fn(async () => "granted" as PermissionState),
    createWritable: async () => ({
      write: async (data: BlobPart) => undefined,
      close: async () => undefined
    }),
    getFileHandle: vi.fn(async (filename: string) => ({
      createWritable: async () => {
        const parts: BlobPart[] = [];
        written.set(filename, parts);
        return {
          write: async (data: BlobPart) => {
            parts.push(data);
          },
          close: async () => undefined
        };
      }
    }))
  };
  return directory;
}

function installPicker(handle: FakeDirectory | undefined): ReturnType<typeof vi.fn> {
  const picker = vi.fn(async () => {
    if (!handle) throw new DOMException("cancel", "AbortError");
    return handle;
  });
  Object.defineProperty(window, "showDirectoryPicker", {
    configurable: true,
    writable: true,
    value: picker
  });
  return picker;
}

const originalCreateObjectURL = URL.createObjectURL;
const originalRevokeObjectURL = URL.revokeObjectURL;

function fakeDownloadResponse(body = "original-bytes"): Response {
  return { ok: true, blob: async () => new Blob([body]) } as Response;
}

beforeEach(() => {
  resetFileManagerState();
  vi.mocked(fileApi.getDownloadAccess).mockReset();
  vi.mocked(fileApi.getDownloadAccess).mockImplementation(async (fileId: number) => ({
    fileId,
    name: "pc设备.docx",
    size: 12,
    mime: "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
    url: `https://oss.test/${fileId}?download=1`,
    expiresAt: Date.now() + 3_600_000
  }));
  vi.mocked(fileApi.download).mockReset();
  vi.mocked(fileApi.download).mockResolvedValue(fakeDownloadResponse());
  Object.defineProperty(URL, "createObjectURL", {
    configurable: true,
    writable: true,
    value: vi.fn(() => "blob:mock-download")
  });
  Object.defineProperty(URL, "revokeObjectURL", {
    configurable: true,
    writable: true,
    value: vi.fn()
  });
});

afterEach(() => {
  resetFileManagerState();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  Object.defineProperty(URL, "createObjectURL", {
    configurable: true,
    writable: true,
    value: originalCreateObjectURL
  });
  Object.defineProperty(URL, "revokeObjectURL", {
    configurable: true,
    writable: true,
    value: originalRevokeObjectURL
  });
  delete (window as unknown as { showDirectoryPicker?: unknown }).showDirectoryPicker;
});

describe("文件下载链路", () => {
  it("无授权文件夹时通过同源下载接口取回原始字节并按原文件名另存", async () => {
    const clicks: Array<{ href: string; download: string }> = [];
    vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) {
      clicks.push({ href: this.getAttribute("href") ?? "", download: this.download });
    });
    await downloadFile(11, { filename: "pc设备.docx" });
    expect(fileApi.getDownloadAccess).toHaveBeenCalledWith(11);
    expect(fileApi.download).toHaveBeenCalledWith(11);
    expect(clicks).toEqual([{ href: "blob:mock-download", download: "pc设备.docx" }]);
  });

  it("下载接口返回非 2xx 时抛出可展示的 DownloadError", async () => {
    vi.mocked(fileApi.download).mockResolvedValueOnce({ ok: false } as Response);
    await expect(downloadFile(16)).rejects.toThrow("文件下载失败，请稍后重试");
  });

  it("元数据没有文件名时解析 Content-Disposition 并保留原始扩展名", async () => {
    const clicks: Array<{ href: string; download: string }> = [];
    vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) {
      clicks.push({ href: this.getAttribute("href") ?? "", download: this.download });
    });
    vi.mocked(fileApi.getDownloadAccess).mockResolvedValueOnce({
      fileId: 21,
      name: "",
      mime: "",
      url: "https://oss.test/21?download=1",
      expiresAt: Date.now() + 3_600_000
    });
    vi.mocked(fileApi.download).mockResolvedValueOnce({
      ok: true,
      headers: new Headers({
        "Content-Disposition": "attachment; filename*=utf-8''%E8%81%8C%E5%9C%BA%E6%B2%9F%E9%80%9A.pdf",
        "Content-Type": "application/pdf"
      }),
      blob: async () => new Blob(["pdf"])
    } as Response);
    await downloadFile(21);
    expect(clicks).toEqual([{ href: "blob:mock-download", download: "职场沟通.pdf" }]);
  });

  it("原始文件名缺少扩展名时按 MIME 补齐，覆盖全部支持类型", async () => {
    const clicks: Array<{ href: string; download: string }> = [];
    vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) {
      clicks.push({ href: this.getAttribute("href") ?? "", download: this.download });
    });
    vi.mocked(fileApi.getDownloadAccess).mockResolvedValueOnce({
      fileId: 22,
      name: "readme",
      mime: "text/markdown",
      url: "https://oss.test/22?download=1",
      expiresAt: Date.now() + 3_600_000
    });
    await downloadFile(22);
    expect(clicks).toEqual([{ href: "blob:mock-download", download: "readme.md" }]);
  });

  it("下载接口失败时抛出可展示的 DownloadError", async () => {
    vi.mocked(fileApi.getDownloadAccess).mockRejectedValueOnce(new Error("offline"));
    await expect(downloadFile(12)).rejects.toBeInstanceOf(DownloadError);
    vi.mocked(fileApi.getDownloadAccess).mockRejectedValueOnce(new Error("offline"));
    await expect(downloadFile(12)).rejects.toThrow("文件下载链接获取失败，请稍后重试");
  });

  it("选择保存文件夹后把原始字节写入该文件夹而不是触发浏览器下载", async () => {
    const directory = fakeDirectory();
    installPicker(directory);
    expect(supportsDirectoryPicker()).toBe(true);
    expect(await pickSaveDirectory()).toBe("FIM Files");
    const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => undefined);
    await downloadFile(13);
    expect(directory.getFileHandle).toHaveBeenCalledWith("pc设备.docx", { create: true });
    const parts = directory.written.get("pc设备.docx") ?? [];
    expect(parts).toHaveLength(1);
    expect(parts[0]).toBeInstanceOf(Blob);
    expect((parts[0] as Blob).size).toBe("original-bytes".length);
    expect(click).not.toHaveBeenCalled();
  });

  it("未选择文件夹时自动下载不请求接口也不触发下载", async () => {
    expect(await autoDownloadFile(14, 1024)).toBe(false);
    expect(fileApi.getDownloadAccess).not.toHaveBeenCalled();
  });

  it("自动下载只在 200MB 以内且已授权文件夹时写入", async () => {
    const directory = fakeDirectory();
    installPicker(directory);
    await pickSaveDirectory();
    expect(await autoDownloadFile(15, 300 * 1024 * 1024)).toBe(false);
    expect(await autoDownloadFile(15, 1024)).toBe(true);
    expect(fileApi.download).toHaveBeenCalledWith(15);
    expect(directory.written.has("pc设备.docx")).toBe(true);
  });

  it("无写权限或写入失败时回退为 false，由手动下载走浏览器另存", async () => {
    const denied = fakeDirectory("Locked", "prompt");
    denied.requestPermission = vi.fn(async () => "denied" as PermissionState);
    installPicker(denied);
    await pickSaveDirectory();
    expect(
      await writeBlobToDirectory("a.txt", async () => new Blob(["x"]), { allowPrompt: true })
    ).toBe(false);
  });

  it("打开文件夹会重新确认权限并通知桌面桥接", async () => {
    const directory = fakeDirectory("FIM Files", "prompt");
    installPicker(directory);
    await pickSaveDirectory();
    const bridge = vi.fn();
    (window as unknown as { __FIM_OPEN_FOLDER__?: (name: string) => void }).__FIM_OPEN_FOLDER__ = bridge;
    expect(await openSaveDirectory()).toBe("FIM Files");
    expect(directory.requestPermission).toHaveBeenCalled();
    expect(bridge).toHaveBeenCalledWith("FIM Files");
    delete (window as unknown as { __FIM_OPEN_FOLDER__?: unknown }).__FIM_OPEN_FOLDER__;
  });

  it("取消选择返回 null，不支持 API 时抛出 FileManagerError", async () => {
    installPicker(undefined);
    expect(await pickSaveDirectory()).toBeNull();
    resetFileManagerState();
    delete (window as unknown as { showDirectoryPicker?: unknown }).showDirectoryPicker;
    expect(supportsDirectoryPicker()).toBe(false);
    await expect(pickSaveDirectory()).rejects.toBeInstanceOf(FileManagerError);
  });
});
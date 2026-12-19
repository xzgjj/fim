import { fileApi } from "@/api/file";
import { runtime } from "@/config/runtime";
import { t } from "@/i18n/locales";

import { ensureSaveDirectory, writeBlobToDirectory } from "./fileStorage";

export interface DownloadFileOptions {
  filename?: string;
  /** 自动下载不弹出文件夹授权请求，也未配置文件夹时不触发浏览器下载。 */
  auto?: boolean;
}

export class DownloadError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "DownloadError";
  }
}

function triggerBlobDownload(blob: Blob, filename: string): void {
  if (typeof document === "undefined") return;
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement("a");
  anchor.href = url;
  anchor.download = filename;
  anchor.rel = "noopener";
  anchor.style.display = "none";
  document.body.appendChild(anchor);
  anchor.click();
  anchor.remove();
  // The click synchronously starts the browser download; keep the blob URL alive briefly.
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

async function fetchFileBlob(fileId: number): Promise<Blob> {
  let response: Response;
  try {
    response = await fileApi.download(fileId);
  } catch {
    throw new DownloadError(t("文件下载失败，请稍后重试"));
  }
  if (!response.ok) throw new DownloadError(t("文件下载失败，请稍后重试"));
  return response.blob();
}

/**
 * 下载聊天文件并保留原始文件名、扩展名与字节：
 * 1. 从文件服务读取原始文件名；
 * 2. 已配置默认保存文件夹时直接写入该文件夹；
 * 3. 否则通过同源下载接口取回字节，再由浏览器按原始文件名另存，
 *    不依赖对象存储的跨域 Content-Disposition。
 */
export async function downloadFile(fileId: number, options: DownloadFileOptions = {}): Promise<void> {
  let access;
  try {
    access = await fileApi.getDownloadAccess(fileId);
  } catch {
    throw new DownloadError(t("文件下载链接获取失败，请稍后重试"));
  }
  const filename = options.filename || access.name || `file-${fileId}`;
  const saved = await writeBlobToDirectory(filename, () => fetchFileBlob(fileId), {
    allowPrompt: !options.auto
  });
  if (saved) return;
  if (options.auto) return;
  const blob = await fetchFileBlob(fileId);
  triggerBlobDownload(blob, filename);
}

/**
 * 收到文件消息时按“自动下载”设置尝试静默保存到默认文件夹。
 * 返回是否完成自动保存；用户未选择授权文件夹时不做任何事。
 */
export async function autoDownloadFile(fileId: number, size?: number): Promise<boolean> {
  if (size && size > runtime.file.autoDownloadMaxSize) return false;
  if (!(await ensureSaveDirectory())) return false;
  try {
    const access = await fileApi.getDownloadAccess(fileId);
    const filename = access.name || `file-${fileId}`;
    return await writeBlobToDirectory(filename, () => fetchFileBlob(fileId), { allowPrompt: false });
  } catch {
    return false;
  }
}
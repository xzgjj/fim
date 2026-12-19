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

function triggerBrowserDownload(url: string, filename: string): void {
  if (typeof document === "undefined") return;
  const anchor = document.createElement("a");
  anchor.href = url;
  anchor.download = filename;
  anchor.rel = "noopener";
  anchor.style.display = "none";
  document.body.appendChild(anchor);
  anchor.click();
  anchor.remove();
}

/**
 * 下载聊天文件并尽量保留原始文件名与字节：
 * 1. 先向后端申请带 Content-Disposition: attachment 的签名地址；
 * 2. 已配置默认保存文件夹时直接写入该文件夹；
 * 3. 否则交给浏览器按签名地址另存。
 */
export async function downloadFile(fileId: number, options: DownloadFileOptions = {}): Promise<void> {
  let access;
  try {
    access = await fileApi.getDownloadAccess(fileId);
  } catch {
    throw new DownloadError(t("文件下载链接获取失败，请稍后重试"));
  }
  if (!access.url) throw new DownloadError(t("文件下载链接无效"));
  const filename = options.filename || access.name || `file-${fileId}`;
  const saved = await writeBlobToDirectory(
    filename,
    async () => {
      const response = await fetch(access.url);
      if (!response.ok) throw new DownloadError(t("文件下载失败，请稍后重试"));
      return response.blob();
    },
    { allowPrompt: !options.auto }
  );
  if (saved) return;
  if (options.auto) return;
  triggerBrowserDownload(access.url, filename);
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
    if (!access.url) return false;
    const filename = access.name || `file-${fileId}`;
    return await writeBlobToDirectory(
      filename,
      async () => {
        const response = await fetch(access.url);
        if (!response.ok) throw new DownloadError(t("文件下载失败"));
        return response.blob();
      },
      { allowPrompt: false }
    );
  } catch {
    return false;
  }
}
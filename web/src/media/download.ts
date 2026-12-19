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

const MIME_EXTENSIONS: Record<string, string> = {
  "application/pdf": "pdf",
  "text/markdown": "md",
  "text/plain": "txt",
  "text/html": "html",
  "text/csv": "csv",
  "application/rtf": "rtf",
  "application/zip": "zip",
  "application/vnd.rar": "rar",
  "application/x-7z-compressed": "7z",
  "application/vnd.microsoft.portable-executable": "exe",
  "application/msword": "doc",
  "application/vnd.openxmlformats-officedocument.wordprocessingml.document": "docx",
  "application/vnd.ms-excel": "xls",
  "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet": "xlsx",
  "application/vnd.ms-powerpoint": "ppt",
  "application/vnd.openxmlformats-officedocument.presentationml.presentation": "pptx",
  "audio/mpeg": "mp3",
  "audio/wav": "wav",
  "audio/ogg": "ogg",
  "audio/opus": "opus",
  "audio/mp4": "m4a",
  "audio/aac": "aac",
  "image/png": "png",
  "image/jpeg": "jpg",
  "image/gif": "gif",
  "image/webp": "webp",
  "image/avif": "avif",
  "image/heic": "heic",
  "image/tiff": "tiff",
  "video/mp4": "mp4",
  "video/webm": "webm",
  "video/quicktime": "mov"
};

/** Parse RFC 5987/6266 Content-Disposition into its original filename. */
export function filenameFromContentDisposition(header: string | null | undefined): string {
  if (!header) return "";
  const extended = /filename\*\s*=\s*(?:utf-8|UTF-8)''([^;]+)/i.exec(header);
  if (extended?.[1]) {
    try {
      return decodeURIComponent(extended[1].trim().replace(/^"|"$/g, ""));
    } catch {
      // Malformed percent-encoding falls through to the plain parameter.
    }
  }
  const quoted = /filename\s*=\s*"((?:[^"\\]|\\.)*)"/i.exec(header);
  if (quoted?.[1] !== undefined) return quoted[1].replace(/\\(.)/g, "$1");
  const plain = /filename\s*=\s*([^;]+)/i.exec(header);
  return plain?.[1] ? plain[1].trim().replace(/^"|"$/g, "") : "";
}

/** Keep the original filename; only append an extension when the name has none. */
export function ensureFilenameExtension(filename: string, contentType?: string | null): string {
  const safe = filename.trim().replace(/[\\/]/g, "_");
  if (!safe) return safe;
  const dot = safe.lastIndexOf(".");
  if (dot > 0) return safe;
  const mime = (contentType ?? "").split(";")[0]?.trim().toLowerCase() ?? "";
  const ext = MIME_EXTENSIONS[mime];
  return ext ? `${safe}.${ext}` : safe;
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

async function fetchDownloadResponse(fileId: number): Promise<Response> {
  let response: Response;
  try {
    response = await fileApi.download(fileId);
  } catch {
    throw new DownloadError(t("文件下载失败，请稍后重试"));
  }
  if (!response.ok) throw new DownloadError(t("文件下载失败，请稍后重试"));
  return response;
}

function readHeader(response: Response, name: string): string | null {
  return typeof response.headers?.get === "function" ? response.headers.get(name) : null;
}

async function resolveFilename(
  fileId: number,
  preferred: string | undefined,
  preferredMime: string | undefined,
  loadResponse: () => Promise<Response>
): Promise<string> {
  if (preferred) return ensureFilenameExtension(preferred, preferredMime);
  const response = await loadResponse();
  const fromHeader = filenameFromContentDisposition(readHeader(response, "Content-Disposition"));
  return ensureFilenameExtension(fromHeader || `file-${fileId}`, readHeader(response, "Content-Type"));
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
  let responsePromise: Promise<Response> | undefined;
  const loadResponse = (): Promise<Response> => (responsePromise ??= fetchDownloadResponse(fileId));
  const filename = await resolveFilename(fileId, access.name || options.filename, access.mime, loadResponse);
  const saved = await writeBlobToDirectory(filename, async () => (await loadResponse()).blob(), {
    allowPrompt: !options.auto
  });
  if (saved) return;
  if (options.auto) return;
  const response = await loadResponse();
  const blob = await response.blob();
  triggerBlobDownload(blob, ensureFilenameExtension(filename, readHeader(response, "Content-Type")));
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
    let responsePromise: Promise<Response> | undefined;
    const loadResponse = (): Promise<Response> => (responsePromise ??= fetchDownloadResponse(fileId));
    const filename = await resolveFilename(fileId, access.name, access.mime, loadResponse);
    return await writeBlobToDirectory(filename, async () => (await loadResponse()).blob(), { allowPrompt: false });
  } catch {
    return false;
  }
}
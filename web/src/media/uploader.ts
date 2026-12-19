import { fileApi } from "@/api/file";
import { runtime } from "@/config/runtime";
import { t } from "@/i18n/locales";
import { ErrorCode, errorCodeOf, errorMessage } from "@/utils/error";

export type MediaKind = "image" | "file" | "voice" | "video";

const VIDEO_EXTENSIONS = new Set([
  "mp4", "m4v", "mov", "webm", "mkv", "avi", "wmv", "flv", "3gp", "mpg", "mpeg", "ts"
]);

export function fileExtensionOf(name: string): string {
  const dot = name.lastIndexOf(".");
  return dot > 0 ? name.slice(dot + 1).toLowerCase() : "";
}

export function isVideoFile(file: Blob): boolean {
  if (file.type.startsWith("video/")) return true;
  const name = typeof (file as File).name === "string" ? (file as File).name : "";
  return VIDEO_EXTENSIONS.has(fileExtensionOf(name));
}

/** Local pre-check so oversized files fail fast before opening a request. */
export function validateLocalFile(file: Blob, kind: MediaKind = "file"): string | undefined {
  if (file.size <= 0) return t("不能上传空文件");
  const video = kind === "video";
  const limit = video ? runtime.file.videoMaxSize : runtime.file.maxSize;
  if (file.size > limit) return video ? t("视频大小超出限制，请压缩后发送") : t("文件大小超出限制，请压缩后发送");
  return undefined;
}

export function mapUploadError(err: unknown): string {
  const code = errorCodeOf(err);
  if (code === ErrorCode.FILE_TOO_LARGE) return t("文件大小超出限制");
  if (code === ErrorCode.FILE_TYPE_NOT_ALLOWED) return t("不支持的文件类型");
  if (code === ErrorCode.UPLOAD_FAILED) return t("上传失败，请重试");
  if (code !== undefined) return errorMessage(code);
  return t("上传失败，请重试");
}

export class UploadCancelledError extends Error {
  constructor() {
    super(t("上传已取消"));
    this.name = "UploadCancelledError";
  }
}

export function isUploadCancelled(err: unknown): boolean {
  if (err instanceof UploadCancelledError) return true;
  if (!err || typeof err !== "object") return false;
  const name = (err as { name?: unknown }).name;
  const code = (err as { code?: unknown }).code;
  return name === "CanceledError" || name === "AbortError" || code === "ERR_CANCELED";
}

export interface MediaUploadRequest {
  file: Blob;
  filename: string;
  category: number;
  onProgress?: (percent: number) => void;
  signal?: AbortSignal;
}

export async function uploadMedia(req: MediaUploadRequest): Promise<import("@/types").UploadResult> {
  const kind: MediaKind = req.category === 4 ? "video" : req.category === 1 ? "image" : "file";
  const localError = validateLocalFile(req.file, kind);
  if (localError) throw new Error(localError);
  try {
    return await fileApi.upload(req.file, req.filename, req.category as import("@/types").FileCategory, {
      onProgress: req.onProgress,
      signal: req.signal
    });
  } catch (err) {
    if (isUploadCancelled(err) || req.signal?.aborted) throw new UploadCancelledError();
    throw new Error(mapUploadError(err));
  }
}
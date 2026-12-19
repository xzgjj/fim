import { fileApi } from "@/api/file";
import { runtime } from "@/config/runtime";
import { ErrorCode, errorCodeOf, errorMessage } from "@/utils/error";

export type MediaKind = "image" | "file" | "voice" | "video";

/** Local pre-check so oversized files fail fast before opening a request. */
export function validateLocalFile(file: Blob): string | undefined {
  if (file.size > runtime.file.maxSize) return "文件大小超出限制";
  if (file.size <= 0) return "不能上传空文件";
  return undefined;
}

export function mapUploadError(err: unknown): string {
  const code = errorCodeOf(err);
  if (code === ErrorCode.FILE_TOO_LARGE) return "文件大小超出限制";
  if (code === ErrorCode.FILE_TYPE_NOT_ALLOWED) return "不支持的文件类型";
  if (code === ErrorCode.UPLOAD_FAILED) return "上传失败，请重试";
  if (code !== undefined) return errorMessage(code);
  return "上传失败，请重试";
}

export class UploadCancelledError extends Error {
  constructor() {
    super("上传已取消");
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
  const localError = validateLocalFile(req.file);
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
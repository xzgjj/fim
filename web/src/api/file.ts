import { http } from "./http";
import type { FileAccess, FileCategory, UploadResult } from "@/types";

export interface UploadOptions {
  onProgress?: (percent: number) => void;
  signal?: AbortSignal;
}

/** REST client for spec4-1 file endpoints (`POST /files/upload`, `GET/DELETE /files/{id}`). */
export const fileApi = {
  upload(file: Blob, filename: string, category: FileCategory, options?: UploadOptions): Promise<UploadResult> {
    const form = new FormData();
    // category must precede the file part so the server can enforce limits while streaming.
    form.append("category", String(category));
    form.append("file", file, filename);
    return http.upload<UploadResult>("/files/upload", form, options);
  },
  getAccess(fileId: number): Promise<FileAccess> {
    return http.get<FileAccess>(`/files/${fileId}`);
  },
  getDownloadAccess(fileId: number): Promise<FileAccess> {
    return http.get<FileAccess>(`/files/${fileId}?download=1`);
  },
  /** Streams bytes through the gateway with original Content-Disposition. */
  download(fileId: number, options?: { signal?: AbortSignal }): Promise<Response> {
    return http.download(`/files/${fileId}/download`, options);
  },
  deleteFile(fileId: number): Promise<{ fileId: number }> {
    return http.delete<{ fileId: number }>(`/files/${fileId}`);
  }
};
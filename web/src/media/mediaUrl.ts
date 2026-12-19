import { fileApi } from "@/api/file";
import { runtime } from "@/config/runtime";
import { t } from "@/i18n/locales";
import type { FileAccess } from "@/types";

export class MediaUrlError extends Error {
  constructor(message = t("文件加载失败，请重试")) {
    super(message);
    this.name = "MediaUrlError";
  }
}

export interface MediaUrlDeps {
  getAccess: (fileId: number) => Promise<FileAccess>;
  now?: () => number;
  skewMs?: () => number;
}

interface CacheEntry {
  url: string;
  expiresAt: number;
  fetchedAt: number;
}

/**
 * Resolves short-lived signed URLs for files. Cache lives only in memory
 * (spec4-3 R-04: never persisted to localStorage). A URL is reused until its
 * `expiresAt` approaches; media 403/expiry errors may trigger at most one
 * forced refresh for the same failed URL.
 */
export class MediaUrlResolver {
  private readonly cache = new Map<number, CacheEntry>();
  private readonly refreshed = new Set<string>();
  private readonly now: () => number;
  private readonly skewMs: () => number;

  constructor(private readonly deps: MediaUrlDeps) {
    this.now = deps.now ?? (() => Date.now());
    this.skewMs = deps.skewMs ?? (() => Math.min(30_000, Math.max(0, runtime.file.urlTtl / 10)));
  }

  async resolve(fileId: number, options?: { force?: boolean }): Promise<string> {
    const cached = this.cache.get(fileId);
    const now = this.now();
    if (!options?.force && cached && now < cached.expiresAt - this.skewMs()) {
      return cached.url;
    }
    try {
      const access = await this.deps.getAccess(fileId);
      this.cache.set(fileId, { url: access.url, expiresAt: access.expiresAt, fetchedAt: now });
      return access.url;
    } catch {
      if (cached && !options?.force) return cached.url;
      throw new MediaUrlError();
    }
  }

  /** Called after a media element fails to load; refreshes at most once per failed URL. */
  async refreshOnce(fileId: number, failedUrl: string): Promise<string | null> {
    const key = `${fileId}|${failedUrl}`;
    if (this.refreshed.has(key)) return null;
    this.refreshed.add(key);
    try {
      return await this.resolve(fileId, { force: true });
    } catch {
      throw new MediaUrlError();
    }
  }

  isExpired(fileId: number): boolean {
    const cached = this.cache.get(fileId);
    return !cached || this.now() >= cached.expiresAt - this.skewMs();
  }

  clear(): void {
    this.cache.clear();
    this.refreshed.clear();
  }
}

export const mediaUrlResolver = new MediaUrlResolver({ getAccess: (fileId) => fileApi.getAccess(fileId) });
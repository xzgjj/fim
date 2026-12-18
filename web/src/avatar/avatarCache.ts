import { userApi } from "@/api/user";

interface AvatarEntry {
  url: string;
  expiresAt: number;
}

const cache = new Map<number, AvatarEntry>();
const inflight = new Map<number, Promise<string | null>>();
const urlTtl = 5 * 60 * 1000;

function now(): number {
  return Date.now();
}

/** Returns a short-lived signed avatar URL, or null when the user has no avatar. */
export async function resolveAvatarUrl(userId: number, force = false): Promise<string | null> {
  if (userId <= 0) return null;
  const cached = cache.get(userId);
  if (!force && cached && now() < cached.expiresAt - 30_000) return cached.url || null;
  const pending = inflight.get(userId);
  if (pending) return pending;
  const request = (async () => {
    try {
      const resp = await userApi.avatar(userId);
      if (!resp.url) {
        cache.set(userId, { url: "", expiresAt: now() + urlTtl });
        return null;
      }
      cache.set(userId, { url: resp.url, expiresAt: resp.expiresAt || now() + urlTtl });
      return resp.url;
    } catch {
      return cached?.url || null;
    } finally {
      inflight.delete(userId);
    }
  })();
  inflight.set(userId, request);
  return request;
}

export function invalidateAvatarUrl(userId: number): void {
  cache.delete(userId);
  inflight.delete(userId);
}

export function clearAvatarCache(): void {
  cache.clear();
  inflight.clear();
}
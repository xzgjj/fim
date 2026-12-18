import { groupAvatar } from "@/api/group";

/**
 * 群头像签名地址缓存（与用户头像缓存同构）。
 *
 * 群头像走 `GET /groups/{id}/avatar`，仅群成员可取；签名地址有有效期，
 * 因此缓存 key 同时包含 avatarFileId，群主换头像后自动失效。
 */
interface GroupAvatarEntry {
  url: string;
  expiresAt: number;
}

const cache = new Map<string, GroupAvatarEntry>();
const inflight = new Map<string, Promise<string | null>>();
const fallbackTtl = 5 * 60 * 1000;

function keyOf(groupId: number, avatarFileId: number): string {
  return `${groupId}:${avatarFileId}`;
}

export async function resolveGroupAvatarUrl(
  groupId: number,
  avatarFileId: number,
  force = false
): Promise<string | null> {
  if (groupId <= 0 || avatarFileId <= 0) return null;
  const key = keyOf(groupId, avatarFileId);
  const cached = cache.get(key);
  if (!force && cached && Date.now() < cached.expiresAt - 30_000) return cached.url || null;
  const pending = inflight.get(key);
  if (pending) return pending;
  const request = (async () => {
    try {
      const resp = await groupAvatar(groupId);
      if (!resp.url) {
        cache.set(key, { url: "", expiresAt: Date.now() + fallbackTtl });
        return null;
      }
      cache.set(key, { url: resp.url, expiresAt: resp.expiresAt || Date.now() + fallbackTtl });
      return resp.url;
    } catch {
      return cached?.url || null;
    } finally {
      inflight.delete(key);
    }
  })();
  inflight.set(key, request);
  return request;
}

export function invalidateGroupAvatar(groupId: number): void {
  for (const key of [...cache.keys()]) {
    if (key.startsWith(`${groupId}:`)) cache.delete(key);
  }
}

export function clearGroupAvatarCache(): void {
  cache.clear();
  inflight.clear();
}
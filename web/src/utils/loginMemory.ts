/**
 * 登录页本地记住的账号与密码（仅存本机浏览器 localStorage，不随请求上传）。
 * 读取时逐项校验，损坏数据静默回退为空列表。
 */
export interface SavedLogin {
  account: string;
  password: string;
  nickname?: string;
  updatedAt: number;
}

export const LOGIN_MEMORY_KEY = "fim.loginMemory";
const MAX_SAVED_LOGINS = 10;

function storage(): Storage | undefined {
  try {
    return globalThis.localStorage;
  } catch {
    return undefined;
  }
}

export function readSavedLogins(): SavedLogin[] {
  const raw = storage()?.getItem(LOGIN_MEMORY_KEY);
  if (!raw) return [];
  try {
    const parsed: unknown = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    const out: SavedLogin[] = [];
    for (const item of parsed) {
      if (typeof item !== "object" || item === null) continue;
      const row = item as Partial<SavedLogin>;
      if (typeof row.account !== "string" || typeof row.password !== "string") continue;
      const account = row.account.trim();
      if (!account || !row.password) continue;
      if (out.some((saved) => saved.account === account)) continue;
      out.push({
        account,
        password: row.password,
        nickname: typeof row.nickname === "string" && row.nickname.trim() ? row.nickname.trim() : undefined,
        updatedAt: typeof row.updatedAt === "number" ? row.updatedAt : 0
      });
      if (out.length >= MAX_SAVED_LOGINS) break;
    }
    return out;
  } catch {
    return [];
  }
}

function writeSavedLogins(list: SavedLogin[]): void {
  const store = storage();
  if (!store) return;
  try {
    if (list.length === 0) store.removeItem(LOGIN_MEMORY_KEY);
    else store.setItem(LOGIN_MEMORY_KEY, JSON.stringify(list));
  } catch {
    // 存储不可用（隐私模式/配额满）时忽略，不影响登录流程
  }
}

export function rememberLogin(account: string, password: string, nickname?: string): SavedLogin[] {
  const acc = account.trim();
  if (!acc || !password) return readSavedLogins();
  const rest = readSavedLogins().filter((item) => item.account !== acc);
  const next: SavedLogin[] = [
    {
      account: acc,
      password,
      nickname: nickname?.trim() || undefined,
      updatedAt: Date.now()
    },
    ...rest
  ].slice(0, MAX_SAVED_LOGINS);
  writeSavedLogins(next);
  return next;
}

export function forgetLogin(account: string): SavedLogin[] {
  const next = readSavedLogins().filter((item) => item.account !== account);
  writeSavedLogins(next);
  return next;
}
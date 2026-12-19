import { ref, readonly } from "vue";

export type LocaleMessages = Record<string, string>;

export interface LocaleDefinition {
  /** BCP 47 locale code, e.g. "zh-CN", "en-US". */
  code: string;
  /** Native display name shown in the settings selector. */
  label: string;
  /** Flat message map. Missing entries fall back to the built-in Chinese text. */
  messages: LocaleMessages;
}

export const DEFAULT_LOCALE = "zh-CN";
const STORAGE_KEY = "fim.locale.v1";

function readStoredLocale(): string {
  try {
    return globalThis.localStorage?.getItem(STORAGE_KEY) || DEFAULT_LOCALE;
  } catch {
    return DEFAULT_LOCALE;
  }
}

const registry = new Map<string, LocaleDefinition>();
const locale = ref<string>(DEFAULT_LOCALE);

/**
 * Register (or replace) a locale pack. Adding another language only requires
 * calling registerLocale with a code, native label and message map; all UI
 * text goes through t()/$t() and switches reactively.
 */
export function registerLocale(def: LocaleDefinition): void {
  if (!def.code || !def.label) throw new Error("locale code and label are required");
  registry.set(def.code, { code: def.code, label: def.label, messages: { ...def.messages } });
}

export function availableLocales(): LocaleDefinition[] {
  return [...registry.values()].map((item) => ({ ...item, messages: { ...item.messages } }));
}

export function hasLocale(code: string): boolean {
  return registry.has(code);
}

function syncDocumentLang(code: string): void {
  if (typeof document !== "undefined") document.documentElement.lang = code;
}

/** Switch the active locale; unknown codes are ignored and return false. */
export function setLocale(code: string): boolean {
  if (!registry.has(code)) return false;
  locale.value = code;
  syncDocumentLang(code);
  try {
    globalThis.localStorage?.setItem(STORAGE_KEY, code);
  } catch {
    // Storage can be unavailable in private mode; switching still works in memory.
  }
  return true;
}

export function resolveLocale(code: string): string {
  return registry.has(code) ? code : DEFAULT_LOCALE;
}

export function translate(code: string, key: string, params?: Record<string, string | number>): string {
  const active = resolveLocale(code);
  const text = registry.get(active)?.messages[key] ?? registry.get(DEFAULT_LOCALE)?.messages[key] ?? key;
  if (!params) return text;
  return text.replace(/\{(\w+)\}/g, (match, name: string) => {
    const value = params[name];
    return value === undefined ? match : String(value);
  });
}

/** Translate a Chinese source key with the active reactive locale. */
export function t(key: string, params?: Record<string, string | number>): string {
  return translate(locale.value, key, params);
}

export function useI18n() {
  return {
    locale: readonly(locale),
    t,
    setLocale,
    localeOptions: () => availableLocales()
  };
}

export function resetLocaleForTests(code: string = DEFAULT_LOCALE): void {
  locale.value = DEFAULT_LOCALE;
  setLocale(code);
}

/**
 * Template helper installed as app.config.globalProperties.$t and in test
 * mounts: $t("保存", { name }) reads locale.value so renders stay reactive.
 */
export const $t = t;

// Built-in packs are registered by locales/index.ts to avoid circular imports.
export function bootstrapLocale(packs: LocaleDefinition[]): void {
  for (const pack of packs) registerLocale(pack);
  if (typeof window !== "undefined") {
    const stored = readStoredLocale();
    locale.value = registry.has(stored) ? stored : DEFAULT_LOCALE;
    syncDocumentLang(locale.value);
  }
}
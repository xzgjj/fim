import { bootstrapLocale, type LocaleDefinition } from "@/i18n";
import { zhCN } from "@/i18n/locales/zh-CN";
import { enUS } from "@/i18n/locales/en-US";

export const BUILTIN_LOCALES: LocaleDefinition[] = [
  { code: "zh-CN", label: "简体中文", messages: zhCN },
  { code: "en-US", label: "English", messages: enUS }
];

bootstrapLocale(BUILTIN_LOCALES);

export { DEFAULT_LOCALE, $t, availableLocales, hasLocale, registerLocale, resetLocaleForTests, setLocale, t, translate, useI18n } from "@/i18n";
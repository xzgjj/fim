import { ElMessageBox } from "element-plus";

import { t } from "@/i18n/locales";

/** Shows a warning confirmation for an administrative write action. */
export async function adminConfirm(message: string, title: string): Promise<boolean> {
  try {
    await ElMessageBox.confirm(message, title, {
      type: "warning",
      confirmButtonText: t("确定"),
      cancelButtonText: t("取消")
    });
    return true;
  } catch {
    return false;
  }
}

/** Prompts for a required 1-255 character reason before a ban/unban action. */
export async function adminPromptReason(message: string, title: string): Promise<string | undefined> {
  try {
    const { value } = await ElMessageBox.prompt(message, title, {
      confirmButtonText: t("确定"),
      cancelButtonText: t("取消"),
      inputPlaceholder: t("请输入操作原因"),
      inputValidator: (raw: string) => {
        const reason = (raw ?? "").trim();
        if (reason.length === 0 || reason.length > 255) return t("请输入 1-255 字的原因");
        return true;
      }
    });
    const reason = (value ?? "").trim();
    return reason.length > 0 ? reason : undefined;
  } catch {
    return undefined;
  }
}
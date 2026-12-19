import { flushPromises, mount } from "@vue/test-utils";
import { ElMessage } from "element-plus";
import { createPinia, setActivePinia } from "pinia";
import { beforeEach, describe, expect, it, vi } from "vitest";

const router = vi.hoisted(() => ({ push: vi.fn(), replace: vi.fn() }));
const authApiMock = vi.hoisted(() => ({
  listSessions: vi.fn(),
  kickSession: vi.fn()
}));

vi.mock("vue-router", () => ({ useRouter: () => router }));
vi.mock("@/api/auth", () => ({ authApi: authApiMock }));

import SettingsDialog from "@/components/settings/SettingsDialog.vue";
import { setLocale, useI18n } from "@/i18n/locales";
import { useAuthStore } from "@/stores/auth";
import { usePreferencesStore } from "@/stores/preferences";

const DialogStub = {
  props: ["modelValue"],
  template: `<div v-if="modelValue"><slot /></div>`
};

const stubs = { ElDialog: DialogStub };

function login(): void {
  setActivePinia(createPinia());
  const auth = useAuthStore();
  auth.applyLogin({
    accessToken: "a",
    refreshToken: "r",
    expiresIn: 3600,
    user: { userId: 1, account: "alice", nickname: "Alice" }
  });
}

async function mountSettings() {
  const wrapper = mount(SettingsDialog, { props: { modelValue: false }, global: { stubs } });
  await wrapper.setProps({ modelValue: true });
  await flushPromises();
  return wrapper;
}

describe("SettingsDialog", () => {
  beforeEach(() => {
    localStorage.clear();
    login();
    authApiMock.listSessions.mockReset();
    authApiMock.listSessions.mockResolvedValue({ items: [] });
    authApiMock.kickSession.mockReset();
    vi.spyOn(ElMessage, "success").mockImplementation(() => undefined as never);
    vi.spyOn(ElMessage, "error").mockImplementation(() => undefined as never);
    vi.spyOn(ElMessage, "warning").mockImplementation(() => undefined as never);
  });

  it("按微信分组提供 7 个设置分区，且不含快捷键/插件/关于", async () => {
    const wrapper = await mountSettings();
    const nav = wrapper.get('[data-testid="settings-nav"]').text();
    for (const label of ["账号设置", "消息通知", "通用设置", "文件管理", "备份与恢复", "存储空间", "消息设置"]) {
      expect(nav).toContain(label);
    }
    expect(nav).not.toContain("快捷键");
    expect(nav).not.toContain("插件");
    expect(nav).not.toContain("关于微信");
  });

  it("打开时加载多端登录会话", async () => {
    authApiMock.listSessions.mockResolvedValue({
      items: [
        { deviceId: "d1", deviceName: "Windows 工作站", ip: "10.0.0.2", lastActiveAt: 1, current: true },
        { deviceId: "d2", deviceName: "MacBook", ip: "10.0.0.3", lastActiveAt: 2, current: false }
      ]
    });
    const wrapper = await mountSettings();
    expect(authApiMock.listSessions).toHaveBeenCalled();
    const text = wrapper.get('[data-testid="settings-sessions"]').text();
    expect(text).toContain("Windows 工作站");
    expect(text).toContain("MacBook");
    expect(text).toContain("当前设备");
  });

  it("登录设备按设备名去重且当前设备优先展示", async () => {
    authApiMock.listSessions.mockResolvedValue({
      items: [
        {
          deviceId: "d1",
          deviceName: "Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/120.0.0.0 Safari/537.36",
          ip: "127.0.0.1",
          lastActiveAt: 3,
          current: false
        },
        { deviceId: "d2", deviceName: "windows ·  chrome", ip: "127.0.0.1", lastActiveAt: 2, current: true },
        { deviceId: "d3", deviceName: "MacBook", ip: "10.0.0.3", lastActiveAt: 1, current: false }
      ]
    });
    const wrapper = await mountSettings();
    const sessionsBox = wrapper.get('[data-testid="settings-sessions"]');
    const rows = sessionsBox.findAll(".account-item");
    expect(rows).toHaveLength(2);
    expect(rows[0]?.text()).toContain("Windows · Chrome");
    expect(rows[0]?.text()).toContain("当前设备");
    expect(rows[1]?.text()).toContain("MacBook");
    expect(rows[0]?.text()).not.toContain("退出");
  });

  it("登录设备最多显示五台，超出部分折叠并可展开收起", async () => {
    authApiMock.listSessions.mockResolvedValue({
      items: Array.from({ length: 7 }, (_, index) => ({
        deviceId: `dev-${index}`,
        deviceName: `Device ${index}`,
        ip: `10.0.0.${index}`,
        lastActiveAt: 100 - index,
        current: index === 0
      }))
    });
    const wrapper = await mountSettings();
    const box = () => wrapper.get('[data-testid="settings-sessions"]');
    expect(box().findAll(".account-item")).toHaveLength(5);
    expect(box().get('[data-testid="sessions-toggle"]').text()).toBe("展开其余 2 台设备");
    await box().get('[data-testid="sessions-toggle"]').trigger("click");
    expect(box().findAll(".account-item")).toHaveLength(7);
    expect(box().get('[data-testid="sessions-toggle"]').text()).toBe("收起");
    await box().get('[data-testid="sessions-toggle"]').trigger("click");
    expect(box().findAll(".account-item")).toHaveLength(5);
  });

  it("通用设置可以改界面缩放并落盘", async () => {
    const wrapper = await mountSettings();
    await wrapper.get('[data-testid="settings-nav-general"]').trigger("click");
    const select = wrapper.get('[data-testid="select-ui-scale"]');
    await select.setValue("1.1");
    expect(usePreferencesStore().prefs.uiScale).toBe(1.1);
    expect(localStorage.getItem("fim.prefs.1")).toContain('"uiScale":1.1');
  });

  it("通用设置可以关闭群成员昵称", async () => {
    const wrapper = await mountSettings();
    await wrapper.get('[data-testid="settings-nav-general"]').trigger("click");
    await wrapper.get('[data-testid="switch-show-sender"]').trigger("click");
    expect(usePreferencesStore().prefs.showSenderName).toBe(false);
  });

  it("文件管理对齐微信：自动下载、只读打开、默认保存位置与更改/打开文件夹", async () => {
    const picker = vi.fn(async () => ({ name: "FIM Files" }));
    Object.defineProperty(window, "showDirectoryPicker", { configurable: true, writable: true, value: picker });
    const wrapper = await mountSettings();
    await wrapper.get('[data-testid="settings-nav-files"]').trigger("click");
    expect(wrapper.get('[data-testid="save-path-label"]').text()).toBe("浏览器默认下载目录");

    await wrapper.get('[data-testid="switch-auto-download"]').trigger("click");
    expect(usePreferencesStore().prefs.files.autoDownload).toBe(false);
    await wrapper.get('[data-testid="switch-open-readonly"]').trigger("click");
    expect(usePreferencesStore().prefs.files.openReadonly).toBe(false);

    await wrapper.get('[data-testid="change-save-path"]').trigger("click");
    await flushPromises();
    expect(picker).toHaveBeenCalled();
    expect(usePreferencesStore().prefs.files.savePath).toBe("FIM Files");
    expect(wrapper.get('[data-testid="save-path-label"]').text()).toBe("FIM Files");
    expect(localStorage.getItem("fim.prefs.1")).toContain('"savePath":"FIM Files"');

    await wrapper.get('[data-testid="open-save-folder"]').trigger("click");
    await flushPromises();
    expect(ElMessage.success).toHaveBeenCalledWith("当前保存文件夹：FIM Files");
    delete (window as unknown as { showDirectoryPicker?: unknown }).showDirectoryPicker;
  });

  it("文件管理可跳到聊天文件页", async () => {
    const wrapper = await mountSettings();
    await wrapper.get('[data-testid="settings-nav-files"]').trigger("click");
    await wrapper.get('[data-testid="open-chat-files"]').trigger("click");
    expect(router.push).toHaveBeenCalledWith({ name: "files" });
  });

  it("备份导出包含当前账号偏好", async () => {
    const wrapper = await mountSettings();
    await wrapper.get('[data-testid="settings-nav-backup"]').trigger("click");
    const createObjectURL = vi.fn(() => "blob:settings");
    vi.stubGlobal("URL", { ...URL, createObjectURL, revokeObjectURL: vi.fn() });
    const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => undefined);
    await wrapper.get('[data-testid="export-settings"]').trigger("click");
    expect(createObjectURL).toHaveBeenCalled();
    expect(click).toHaveBeenCalled();
    click.mockRestore();
    vi.unstubAllGlobals();
  });

  it("添加账号带 add=1 打开登录页", async () => {
    const wrapper = await mountSettings();
    await wrapper.get('[data-testid="add-account"]').trigger("click");
    expect(router.push).toHaveBeenCalledWith({ name: "login", query: { add: "1" } });
  });

  it("通用设置提供语言选项：默认中文、仅中文与英文、可扩展注册", async () => {
    const wrapper = await mountSettings();
    await wrapper.get('[data-testid="settings-nav-general"]').trigger("click");
    const select = wrapper.get('[data-testid="settings-language-select"]');
    expect((select.element as HTMLSelectElement).value).toBe("zh-CN");
    const options = select.findAll("option");
    expect(options.map((option) => option.text())).toEqual(["简体中文", "English"]);
    expect(options.map((option) => option.attributes("value"))).toEqual(["zh-CN", "en-US"]);
    expect(select.attributes("disabled")).toBeUndefined();
  });

  it("切换 English 后设置界面与全局文案立即更新并持久化", async () => {
    const wrapper = await mountSettings();
    await wrapper.get('[data-testid="settings-nav-general"]').trigger("click");
    const select = wrapper.get('[data-testid="settings-language-select"]');
    await select.setValue("en-US");
    expect(useI18n().locale.value).toBe("en-US");
    expect(localStorage.getItem("fim.locale.v1")).toBe("en-US");
    expect(document.documentElement.lang).toBe("en-US");
    expect(wrapper.get('[data-testid="settings-nav"]').text()).toContain("General");
    expect(wrapper.get('[data-testid="settings-content"]').text()).toContain("Interface zoom");
    expect(select.findAll("option").map((option) => option.text())).toEqual(["简体中文", "English"]);

    await select.setValue("zh-CN");
    expect(wrapper.get('[data-testid="settings-nav"]').text()).toContain("通用设置");
    expect(localStorage.getItem("fim.locale.v1")).toBe("zh-CN");
  });

  it("外部切换语言时打开的设置面板同步更新", async () => {
    const wrapper = await mountSettings();
    await wrapper.get('[data-testid="settings-nav-general"]').trigger("click");
    setLocale("en-US");
    await flushPromises();
    expect(wrapper.get('[data-testid="settings-nav"]').text()).toContain("Account settings");
    expect((wrapper.get('[data-testid="settings-language-select"]').element as HTMLSelectElement).value).toBe("en-US");
  });
});
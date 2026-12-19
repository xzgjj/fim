import { flushPromises, mount } from "@vue/test-utils";
import { ElMessage, ElMessageBox } from "element-plus";
import { createPinia, setActivePinia } from "pinia";
import { beforeEach, describe, expect, it, vi } from "vitest";

import GroupNoticePanel from "@/components/group/GroupNoticePanel.vue";
import { useGroupStore } from "@/stores/group";
import type { GroupNoticeDTO } from "@/types/social";

function notice(id: number, content: string): GroupNoticeDTO {
  return { noticeId: id, groupId: 5, publisherId: 1, content, createdAt: 1700000000000 + id };
}

function setup(notices: GroupNoticeDTO[] = [], canManage = true) {
  setActivePinia(createPinia());
  const groupStore = useGroupStore();
  groupStore.notices = notices;
  const publishNotice = vi.spyOn(groupStore, "publishNotice").mockResolvedValue(undefined);
  const updateNotice = vi.spyOn(groupStore, "updateNotice").mockResolvedValue(undefined);
  const deleteNotice = vi.spyOn(groupStore, "deleteNotice").mockResolvedValue(undefined);
  const wrapper = mount(GroupNoticePanel, {
    props: {
      groupId: 5,
      canManage,
      prefix: "notice",
      listTestId: "notice-list",
      inputTestId: "notice-input",
      publishTestId: "publish-notice"
    }
  });
  return { wrapper, groupStore, publishNotice, updateNotice, deleteNotice };
}

describe("GroupNoticePanel（群公告最多两条 + 编辑/删除/替换）", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    vi.spyOn(ElMessage, "success").mockImplementation(() => undefined as never);
    vi.spyOn(ElMessage, "error").mockImplementation(() => undefined as never);
  });

  it("未满两条时直接发布", async () => {
    const { wrapper, publishNotice, updateNotice } = setup([]);
    expect(wrapper.find('[data-testid="notice-limit-hint"]').exists()).toBe(false);
    await wrapper.get('[data-testid="notice-input"]').setValue("  第一条  ");
    await wrapper.get('[data-testid="publish-notice"]').trigger("click");
    await flushPromises();
    expect(publishNotice).toHaveBeenCalledWith(5, "第一条");
    expect(updateNotice).not.toHaveBeenCalled();
    expect((wrapper.get('[data-testid="notice-input"]').element as HTMLTextAreaElement).value).toBe("");
  });

  it("已满两条时展示替换选择器，发布走编辑替换而不是新增第三条", async () => {
    const { wrapper, publishNotice, updateNotice } = setup([notice(2, "第二条"), notice(1, "第一条")]);
    expect(wrapper.get('[data-testid="notice-limit-hint"]').text()).toContain("最多保留 2 条");
    const select = wrapper.get('[data-testid="notice-replace-select"]');
    expect((select.element as HTMLSelectElement).value).toBe("2");
    await wrapper.get('[data-testid="notice-input"]').setValue("替换后的公告");
    await select.setValue("1");
    await wrapper.get('[data-testid="publish-notice"]').trigger("click");
    await flushPromises();
    expect(updateNotice).toHaveBeenCalledWith(5, 1, "替换后的公告");
    expect(publishNotice).not.toHaveBeenCalled();
  });

  it("可编辑既有公告并保存", async () => {
    const { wrapper, updateNotice } = setup([notice(2, "第二条")]);
    await wrapper.get('[data-testid="notice-edit-2"]').trigger("click");
    const input = wrapper.get('[data-testid="notice-input"]');
    expect((input.element as HTMLTextAreaElement).value).toBe("第二条");
    await input.setValue("改过的第二条");
    await wrapper.get('[data-testid="notice-save-edit"]').trigger("click");
    await flushPromises();
    expect(updateNotice).toHaveBeenCalledWith(5, 2, "改过的第二条");
  });

  it("取消编辑恢复空白草稿", async () => {
    const { wrapper, updateNotice } = setup([notice(2, "第二条")]);
    await wrapper.get('[data-testid="notice-edit-2"]').trigger("click");
    await wrapper.get('[data-testid="notice-input"]').setValue("临时内容");
    const cancel = wrapper.findAll("button").find((b) => b.text() === "取消");
    expect(cancel).toBeTruthy();
    await cancel!.trigger("click");
    expect(wrapper.find('[data-testid="notice-save-edit"]').exists()).toBe(false);
    expect(updateNotice).not.toHaveBeenCalled();
  });

  it("删除公告需要确认，取消确认不调用接口", async () => {
    const { wrapper, deleteNotice } = setup([notice(2, "第二条")]);
    const confirm = vi.spyOn(ElMessageBox, "confirm").mockRejectedValueOnce(new Error("cancel"));
    await wrapper.get('[data-testid="notice-delete-2"]').trigger("click");
    await flushPromises();
    expect(confirm).toHaveBeenCalled();
    expect(deleteNotice).not.toHaveBeenCalled();

    confirm.mockResolvedValueOnce("confirm" as never);
    await wrapper.get('[data-testid="notice-delete-2"]').trigger("click");
    await flushPromises();
    expect(deleteNotice).toHaveBeenCalledWith(5, 2);
  });

  it("空内容与超长内容被拦截", async () => {
    const { wrapper, publishNotice } = setup([]);
    await wrapper.get('[data-testid="notice-input"]').setValue("   ");
    await wrapper.get('[data-testid="publish-notice"]').trigger("click");
    await wrapper.get('[data-testid="notice-input"]').setValue("a".repeat(1000));
    await wrapper.get('[data-testid="publish-notice"]').trigger("click");
    await flushPromises();
    expect(publishNotice).not.toHaveBeenCalled();
    expect(ElMessage.error).toHaveBeenCalled();
  });

  it("无管理权限时只读展示公告", () => {
    const { wrapper } = setup([notice(1, "第一条")], false);
    expect(wrapper.get('[data-testid="notice-list"]').text()).toContain("第一条");
    expect(wrapper.find('[data-testid="notice-input"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="notice-delete-1"]').exists()).toBe(false);
  });
});
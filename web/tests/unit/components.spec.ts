import { mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { nextTick } from "vue";

import Composer from "@/components/Composer.vue";
import ForwardDialog from "@/components/ForwardDialog.vue";
import MessageItem from "@/components/MessageItem.vue";
import StatusBanner from "@/components/StatusBanner.vue";
import { runtime } from "@/config/runtime";
import { useConnectionStore } from "@/stores/connection";
import type { LocalMessage } from "@/types";

function local(overrides: Partial<LocalMessage> = {}): LocalMessage {
  return {
    id: 1,
    conversationId: 10,
    seq: 1,
    senderId: 2,
    msgType: 1,
    content: { text: "hello" },
    clientMsgId: "c1",
    status: 0,
    createdAt: 1700000000000,
    ...overrides
  };
}

describe("Composer", () => {
  it("emits on Enter and clears the input", async () => {
    const wrapper = mount(Composer, { props: { disabled: false } });
    const input = wrapper.find('[data-testid="composer-input"]');
    await input.setValue("hello");
    await input.trigger("keydown", { key: "Enter" });
    expect(wrapper.emitted("send")).toEqual([["hello"]]);
    expect((input.element as HTMLTextAreaElement).value).toBe("");
  });

  it("keeps newline on Shift+Enter and does not send", async () => {
    const wrapper = mount(Composer, { props: { disabled: false } });
    const input = wrapper.find('[data-testid="composer-input"]');
    await input.setValue("hello");
    await input.trigger("keydown", { key: "Enter", shiftKey: true });
    expect(wrapper.emitted("send")).toBeUndefined();
  });

  it("blocks empty and overlong messages with hints", async () => {
    const wrapper = mount(Composer, { props: { disabled: false } });
    await wrapper.find('[data-testid="composer-send"]').trigger("click");
    expect(wrapper.emitted("send")).toBeUndefined();
    expect(wrapper.find('[data-testid="composer-hint"]').text()).toContain("消息不能为空");
    await wrapper.find('[data-testid="composer-input"]').setValue("x".repeat(runtime.msg.textMaxLen + 1));
    await wrapper.find('[data-testid="composer-send"]').trigger("click");
    expect(wrapper.emitted("send")).toBeUndefined();
    expect(wrapper.find('[data-testid="composer-hint"]').text()).toContain("不能超过");
  });

  it("does not send when disabled", async () => {
    const wrapper = mount(Composer, { props: { disabled: true } });
    await wrapper.find('[data-testid="composer-input"]').setValue("hi");
    await wrapper.find('[data-testid="composer-send"]').trigger("click");
    expect(wrapper.emitted("send")).toBeUndefined();
  });
});

describe("MessageItem rendering and safety", () => {
  it("renders user HTML as plain text and never creates executable DOM", () => {
    const xss = '<img src=x onerror="window.__xss=1">';
    const wrapper = mount(MessageItem, {
      props: {
        message: local({ content: { text: xss } }),
        selfId: 1,
        peerReadSeq: 0
      }
    });
    expect(wrapper.find("img").exists()).toBe(false);
    expect(wrapper.find('[data-testid="message-text"]').text()).toBe(xss);
  });

  it("renders recalled and system tips", () => {
    const recalled = mount(MessageItem, {
      props: { message: local({ status: 1 }), selfId: 1, peerReadSeq: 0 }
    });
    expect(recalled.find('[data-testid="message-recalled"]').text()).toContain("消息已撤回");
    const system = mount(MessageItem, {
      props: { message: local({ msgType: 7, content: { text: "系统提示" } }), selfId: 1, peerReadSeq: 0 }
    });
    expect(system.find('[data-testid="message-system"]').text()).toContain("系统提示");
  });

  it("emits retry and recall for the corresponding states", async () => {
    const failed = mount(MessageItem, {
      props: { message: local({ id: -1, seq: 0, failed: true }), selfId: 2, peerReadSeq: 0 }
    });
    await failed.find('[data-testid="retry-message"]').trigger("click");
    expect(failed.emitted("retry")).toEqual([["c1"]]);
    const own = mount(MessageItem, {
      props: { message: local({ id: 9, senderId: 1 }), selfId: 1, peerReadSeq: 0 },
      global: { stubs: { Teleport: true } }
    });
    await own.find('[data-testid="message-row"]').trigger("contextmenu", { clientX: 20, clientY: 20 });
    await own.find('[data-testid="recall-message"]').trigger("click");
    expect(own.emitted("recall")).toEqual([[9]]);
  });

  it("shows message actions only in the right-click context menu", async () => {
    const wrapper = mount(MessageItem, {
      props: { message: local({ id: 21, senderId: 1 }), selfId: 1, peerReadSeq: 0 },
      global: { stubs: { Teleport: true } }
    });
    const row = wrapper.find('[data-testid="message-row"]');
    expect(wrapper.find('[data-testid="message-context-menu"]').exists()).toBe(false);
    expect(row.find('[data-testid="reply-message"]').exists()).toBe(false);
    expect(row.find('[data-testid="favorite-message"]').exists()).toBe(false);
    expect(row.find('[data-testid="forward-message"]').exists()).toBe(false);
    expect(row.find('[data-testid="recall-message"]').exists()).toBe(false);

    await row.trigger("contextmenu", { clientX: 40, clientY: 30 });
    const menu = wrapper.find('[data-testid="message-context-menu"]');
    expect(menu.exists()).toBe(true);
    expect(menu.attributes("role")).toBe("menu");
    expect(menu.findAll('[role="menuitem"]').map((item) => item.text())).toEqual(["回复", "转发", "收藏", "编辑", "撤回"]);

    await wrapper.find('[data-testid="reply-message"]').trigger("click");
    expect(wrapper.emitted("reply")).toEqual([[21]]);
    expect(wrapper.find('[data-testid="message-context-menu"]').exists()).toBe(false);

    await row.trigger("contextmenu", { clientX: 40, clientY: 30 });
    await wrapper.find('[data-testid="favorite-message"]').trigger("click");
    expect(wrapper.emitted("favorite")).toEqual([[21]]);

    await row.trigger("contextmenu", { clientX: 40, clientY: 30 });
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
    await wrapper.vm.$nextTick();
    expect(wrapper.find('[data-testid="message-context-menu"]').exists()).toBe(false);

    await row.trigger("contextmenu", { clientX: 40, clientY: 30 });
    document.body.dispatchEvent(new MouseEvent("pointerdown", { bubbles: true }));
    await wrapper.vm.$nextTick();
    expect(wrapper.find('[data-testid="message-context-menu"]').exists()).toBe(false);
  });

  it("supports inline edit, edit validation and the edited marker", async () => {
    const wrapper = mount(MessageItem, {
      props: {
        message: local({ id: 31, senderId: 1, content: { text: "before" }, editedAt: 1234 }),
        selfId: 1,
        peerReadSeq: 0,
        editing: true
      },
      global: { stubs: { Teleport: true, BaseIcon: true } }
    });
    expect(wrapper.find('[data-testid="message-edited"]').text()).toBe("已编辑");
    const input = wrapper.find('[data-testid="message-edit-input"]');
    expect((input.element as HTMLTextAreaElement).value).toBe("before");

    await input.setValue("   ");
    await wrapper.find('[data-testid="message-edit-save"]').trigger("click");
    expect(wrapper.find('[data-testid="message-edit-error"]').text()).toBe("消息不能为空");
    expect(wrapper.emitted("submit-edit")).toBeUndefined();

    await input.setValue("after");
    await wrapper.find('[data-testid="message-edit-save"]').trigger("click");
    expect(wrapper.emitted("submit-edit")).toEqual([[{ messageId: 31, text: "after" }]]);
    await wrapper.find('[data-testid="message-edit-cancel"]').trigger("click");
    expect(wrapper.emitted("cancel-edit")).toEqual([[]]);

    const saving = mount(MessageItem, {
      props: { message: local({ id: 32, senderId: 1, content: { text: "x" } }), selfId: 1, peerReadSeq: 0, editing: true, editSaving: true, editError: "超过24小时不可编辑" },
      global: { stubs: { Teleport: true, BaseIcon: true } }
    });
    expect(saving.find('[data-testid="message-edit-error"]').text()).toBe("超过24小时不可编辑");
    await saving.find('[data-testid="message-edit-save"]').trigger("click");
    expect(saving.emitted("submit-edit")).toBeUndefined();
  });

  it("omits recall for peer messages and shows no menu on recalled or tip rows", async () => {
    const peer = mount(MessageItem, {
      props: { message: local({ id: 22, senderId: 2 }), selfId: 1, peerReadSeq: 0 },
      global: { stubs: { Teleport: true } }
    });
    await peer.find('[data-testid="message-row"]').trigger("contextmenu", { clientX: 15, clientY: 15 });
    expect(peer.find('[data-testid="message-context-menu"]').exists()).toBe(true);
    expect(peer.find('[data-testid="recall-message"]').exists()).toBe(false);
    expect(peer.find('[data-testid="edit-message"]').exists()).toBe(false);
    const recalled = mount(MessageItem, {
      props: { message: local({ id: 23, status: 1 }), selfId: 1, peerReadSeq: 0 },
      global: { stubs: { Teleport: true } }
    });
    await recalled.find('[data-testid="message-recalled"]').trigger("contextmenu", { clientX: 15, clientY: 15 });
    expect(recalled.find('[data-testid="message-context-menu"]').exists()).toBe(false);
  });

  it("renders URLs as safe clickable links and keeps other text plain", () => {
    const wrapper = mount(MessageItem, {
      props: {
        message: local({ content: { text: "看 https://example.com/docs?a=1，谢谢" } }),
        selfId: 1,
        peerReadSeq: 0
      }
    });
    const anchor = wrapper.find('[data-testid="message-text"] a.message-link');
    expect(anchor.exists()).toBe(true);
    expect(anchor.attributes("href")).toBe("https://example.com/docs?a=1");
    expect(anchor.attributes("target")).toBe("_blank");
    expect(anchor.attributes("rel")).toBe("noopener noreferrer");
    expect(anchor.text()).toBe("https://example.com/docs?a=1");
    expect(wrapper.find('[data-testid="message-text"]').text()).toBe("看 https://example.com/docs?a=1，谢谢");

    const unsafe = mount(MessageItem, {
      props: { message: local({ content: { text: "javascript:alert(1)" } }), selfId: 1, peerReadSeq: 0 }
    });
    expect(unsafe.find('[data-testid="message-text"] a').exists()).toBe(false);
  });

  it("emits forward only for forwardable normal messages", async () => {
    const text = mount(MessageItem, {
      props: { message: local({ id: 12 }), selfId: 1, peerReadSeq: 0 },
      global: { stubs: { Teleport: true } }
    });
    await text.find('[data-testid="message-row"]').trigger("contextmenu", { clientX: 10, clientY: 10 });
    await text.find('[data-testid="forward-message"]').trigger("click");
    expect(text.emitted("forward")).toEqual([[12]]);
    const media = mount(MessageItem, {
      props: { message: local({ id: 13, msgType: 2, content: { fileId: 9 } }), selfId: 1, peerReadSeq: 0 },
      global: { stubs: { Teleport: true } }
    });
    await media.find('[data-testid="message-row"]').trigger("contextmenu", { clientX: 10, clientY: 10 });
    expect(media.find('[data-testid="forward-message"]').exists()).toBe(true);
    const recalled = mount(MessageItem, {
      props: { message: local({ id: 14, status: 1 }), selfId: 1, peerReadSeq: 0 },
      global: { stubs: { Teleport: true } }
    });
    expect(recalled.find('[data-testid="forward-message"]').exists()).toBe(false);
    const call = mount(MessageItem, {
      props: { message: local({ id: 15, msgType: 8, content: {} }), selfId: 1, peerReadSeq: 0 },
      global: { stubs: { Teleport: true } }
    });
    await call.find('[data-testid="message-row"]').trigger("contextmenu", { clientX: 10, clientY: 10 });
    expect(call.find('[data-testid="forward-message"]').exists()).toBe(false);
    expect(call.find('[data-testid="reply-message"]').exists()).toBe(true);
  });

  it("shows sending and read states", () => {
    const sending = mount(MessageItem, {
      props: { message: local({ senderId: 1, sending: true }), selfId: 1, peerReadSeq: 0 }
    });
    expect(sending.find('[data-testid="message-sending"]').exists()).toBe(true);
    const read = mount(MessageItem, {
      props: { message: local({ senderId: 1, seq: 3 }), selfId: 1, peerReadSeq: 3 }
    });
    expect(read.find('[data-testid="message-read"]').exists()).toBe(true);
  });
});

describe("ForwardDialog", () => {
  it("filters targets, selects one and emits confirm", async () => {
    const wrapper = mount(ForwardDialog, {
      props: {
        modelValue: true,
        targets: [
          { id: 1, title: "Bob" },
          { id: 2, title: "转发目标群" }
        ]
      },
      attachTo: document.body
    });
    await nextTick();
    expect(document.querySelectorAll(".forward-target")).toHaveLength(2);
    const confirm = document.querySelector('[data-testid="forward-confirm"]') as HTMLButtonElement;
    expect(confirm.disabled).toBe(true);
    (document.querySelector('[data-testid="forward-target-2"]') as HTMLButtonElement).click();
    await nextTick();
    expect(confirm.disabled).toBe(false);
    confirm.click();
    await nextTick();
    expect(wrapper.emitted("confirm")).toEqual([[2]]);
    wrapper.unmount();
  });
});

describe("StatusBanner", () => {
  beforeEach(() => setActivePinia(createPinia()));

  it("shows state labels and kick reason", async () => {
    const store = useConnectionStore();
    const wrapper = mount(StatusBanner);
    expect(wrapper.text()).toContain("未连接");
    store.setState("open");
    await wrapper.vm.$nextTick();
    expect(wrapper.text()).toContain("已连接");
    store.setKicked("banned", "账号已被封禁");
    await wrapper.vm.$nextTick();
    expect(wrapper.text()).toContain("被踢下线");
    expect(wrapper.find('[data-testid="connection-extra"]').text()).toContain("账号已被封禁");
  });
});
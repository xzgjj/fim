import { mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";

import Composer from "@/components/Composer.vue";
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
      props: { message: local({ msgType: 2, content: { text: "系统提示" } }), selfId: 1, peerReadSeq: 0 }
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
      props: { message: local({ id: 9, senderId: 1 }), selfId: 1, peerReadSeq: 0 }
    });
    await own.find('[data-testid="recall-message"]').trigger("click");
    expect(own.emitted("recall")).toEqual([[9]]);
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
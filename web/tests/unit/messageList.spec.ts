import { flushPromises, shallowMount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import MessageList from "@/components/MessageList.vue";
import type { LocalMessage } from "@/types";

function msg(id: number, senderId: number, extra: Partial<LocalMessage> = {}): LocalMessage {
  return {
    id,
    clientMsgId: `c-${id}`,
    conversationId: 10,
    senderId,
    seq: id,
    msgType: 1,
    content: `m${id}`,
    createdAt: 1700000000000 + id,
    sending: false,
    failed: false,
    ...extra
  } as LocalMessage;
}

const SCROLL_HEIGHT = 1000;
const CLIENT_HEIGHT = 300;
let resizeCallback: (() => void) | null = null;

class FakeResizeObserver {
  constructor(callback: ResizeObserverCallback) {
    resizeCallback = () => callback([], this as unknown as ResizeObserver);
  }
  observe(): void {}
  unobserve(): void {}
  disconnect(): void {}
}

function mountList(messages: LocalMessage[]) {
  return shallowMount(MessageList, {
    props: { messages, selfId: 1, peerReadSeq: 0, hasMore: false, loadingMore: false }
  });
}

describe("MessageList 自动滚动", () => {
  beforeEach(() => {
    resizeCallback = null;
    Object.defineProperty(HTMLElement.prototype, "scrollHeight", {
      configurable: true,
      get() {
        return SCROLL_HEIGHT;
      }
    });
    Object.defineProperty(HTMLElement.prototype, "clientHeight", {
      configurable: true,
      get() {
        return CLIENT_HEIGHT;
      }
    });
    vi.stubGlobal("ResizeObserver", FakeResizeObserver);
    vi.stubGlobal("requestAnimationFrame", (cb: FrameRequestCallback) => {
      cb(0);
      return 1;
    });
    vi.stubGlobal("cancelAnimationFrame", () => undefined);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  function scrollerOf(wrapper: ReturnType<typeof mountList>): HTMLElement {
    return wrapper.get('[data-testid="message-list"]').element as HTMLElement;
  }

  it("首次挂载后滚动到底部并贴底", async () => {
    const wrapper = mountList([msg(1, 2), msg(2, 1)]);
    await flushPromises();
    expect(scrollerOf(wrapper).scrollTop).toBe(SCROLL_HEIGHT);
  });

  it("停留在底部时，收到对方新消息会自动滚到底部", async () => {
    const wrapper = mountList([msg(1, 2)]);
    await flushPromises();
    await wrapper.setProps({ messages: [msg(1, 2), msg(2, 2)] });
    await flushPromises();
    expect(scrollerOf(wrapper).scrollTop).toBe(SCROLL_HEIGHT);
  });

  it("用户上滑查看历史时不强制滚动，但自己发送的新消息仍滚到底部", async () => {
    const wrapper = mountList([msg(1, 2), msg(2, 2)]);
    await flushPromises();
    const el = scrollerOf(wrapper);
    el.scrollTop = 100;
    await wrapper.get('[data-testid="message-list"]').trigger("scroll");
    expect(el.scrollTop).toBe(100);

    await wrapper.setProps({ messages: [msg(1, 2), msg(2, 2), msg(3, 2)] });
    await flushPromises();
    expect(el.scrollTop).toBe(100);

    await wrapper.setProps({ messages: [msg(1, 2), msg(2, 2), msg(3, 2), msg(4, 1)] });
    await flushPromises();
    expect(el.scrollTop).toBe(SCROLL_HEIGHT);
  });

  it("消息内容高度变化（ResizeObserver）在贴底时自动保持底部", async () => {
    const wrapper = mountList([msg(1, 2)]);
    await flushPromises();
    const el = scrollerOf(wrapper);
    el.scrollTop = 50;
    resizeCallback?.();
    // 贴底状态下高度变化立即回到底部
    expect(el.scrollTop).toBe(SCROLL_HEIGHT);

    await wrapper.get('[data-testid="message-list"]').trigger("scroll");
    el.scrollTop = 100;
    await wrapper.get('[data-testid="message-list"]').trigger("scroll");
    resizeCallback?.();
    expect(el.scrollTop).toBe(100);
  });

  it("卸载时断开 ResizeObserver，避免泄漏", async () => {
    const disconnect = vi.spyOn(FakeResizeObserver.prototype, "disconnect");
    const wrapper = mountList([msg(1, 2)]);
    await flushPromises();
    wrapper.unmount();
    expect(disconnect).toHaveBeenCalled();
  });

  it("加载更早消息（前插）即便末条是自己发的，上滑后也不强制滚到底", async () => {
    const wrapper = mountList([msg(3, 1), msg(4, 1)]);
    await flushPromises();
    const el = scrollerOf(wrapper);
    el.scrollTop = 0;
    await wrapper.get('[data-testid="message-list"]').trigger("scroll");
    await wrapper.setProps({ messages: [msg(1, 2), msg(2, 2), msg(3, 1), msg(4, 1)] });
    await flushPromises();
    expect(el.scrollTop).toBe(0);
  });

  it("末条消息由发送中变为成功（同长度 key 变化）时仍贴底", async () => {
    const wrapper = mountList([msg(1, 2), msg(2, 1, { sending: true })]);
    await flushPromises();
    const el = scrollerOf(wrapper);
    el.scrollTop = 100;
    await wrapper.get('[data-testid="message-list"]').trigger("scroll");
    // 上滑后发送完成状态更新不自作主张滚动
    await wrapper.setProps({ messages: [msg(1, 2), msg(2, 1, { sending: false })] });
    await flushPromises();
    expect(el.scrollTop).toBe(100);
    // 但已贴底（scrollTop=SCROLL_HEIGHT 时 gap<0）时状态更新会保持底部
    el.scrollTop = SCROLL_HEIGHT;
    await wrapper.get('[data-testid="message-list"]').trigger("scroll");
    await wrapper.setProps({ messages: [msg(1, 2), msg(2, 1, { sending: false, failed: false, clientMsgId: "c-2b" })] });
    await flushPromises();
    expect(el.scrollTop).toBe(SCROLL_HEIGHT);
  });
});
import { mount } from "@vue/test-utils";
import { describe, expect, it } from "vitest";

import CallOverlay from "@/call/CallOverlay.vue";
import type { CallState } from "@/types";

function state(partial: Partial<CallState> & { name: CallState["name"] }): CallState {
  return { callId: "c1", peerUserId: 9, media: "video", ...partial } as CallState;
}

describe("CallOverlay dialing flow", () => {
  it("shows the waiting card and no video frames before the peer answers", () => {
    const wrapper = mount(CallOverlay, {
      props: {
        state: state({ name: "calling" }),
        peerName: "Bob",
        localStream: null,
        remoteStream: null,
        muted: false,
        cameraEnabled: true
      }
    });
    expect(wrapper.find('[data-testid="call-waiting"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="call-status"]').text()).toContain("正在等待对方接受邀请");
    expect(wrapper.find('[data-testid="remote-video"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="local-video"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="call-hangup"]').text()).toContain("取消");
    expect(wrapper.find('[data-testid="call-toggle-mute"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="call-toggle-camera"]').exists()).toBe(false);
  });

  it("renders remote and local video only after the call is connected", async () => {
    const wrapper = mount(CallOverlay, {
      props: {
        state: state({ name: "connected" }),
        peerName: "Bob",
        localStream: null,
        remoteStream: null,
        muted: false,
        cameraEnabled: true
      }
    });
    expect(wrapper.find('[data-testid="call-waiting"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="remote-video"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="local-video"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="call-elapsed"]').text()).toBe("00:00");

    await wrapper.setProps({ cameraEnabled: false });
    expect(wrapper.find('[data-testid="local-video"]').exists()).toBe(false);
    await wrapper.setProps({ cameraEnabled: true });
    expect(wrapper.find('[data-testid="local-video"]').exists()).toBe(true);
  });

  it("keeps the audio call free of video elements and shows the elapsed time", () => {
    const wrapper = mount(CallOverlay, {
      props: {
        state: state({ name: "connected", media: "audio" }),
        peerName: "Bob",
        localStream: null,
        remoteStream: null,
        muted: true,
        cameraEnabled: true
      }
    });
    expect(wrapper.find('[data-testid="remote-video"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="local-video"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="call-toggle-mute"]').text()).toContain("取消静音");
  });
});
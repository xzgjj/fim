import { flushPromises, mount } from "@vue/test-utils";
import { ElMessage, ElMessageBox } from "element-plus";
import { createPinia, setActivePinia } from "pinia";
import { nextTick } from "vue";

import FriendRequestList from "@/components/contact/FriendRequestList.vue";
import ContactsView from "@/views/ContactsView.vue";
import { useAuthStore } from "@/stores/auth";
import { useContactStore } from "@/stores/contact";
import { useGroupStore } from "@/stores/group";
import type { FriendRequestDTO } from "@/types/social";

const router = vi.hoisted(() => ({ push: vi.fn(), replace: vi.fn() }));

vi.mock("vue-router", () => ({ useRouter: () => router }));

const DropdownStub = {
  template: `<div><slot /><slot name="dropdown" /></div>`
};
const DropdownMenuStub = {
  template: `<div><slot /></div>`
};
const DropdownItemStub = {
  template: `<button type="button" class="dropdown-item" @click="$emit('click')"><slot /></button>`
};
const DialogStub = {
  props: ["modelValue"],
  template: `<div v-if="modelValue"><slot /><slot name="footer" /></div>`
};

const stubs = {
  AppNav: true,
  ElDropdown: DropdownStub,
  ElDropdownMenu: DropdownMenuStub,
  ElDropdownItem: DropdownItemStub,
  ElDialog: DialogStub
};

function setupStores() {
  setActivePinia(createPinia());
  const auth = useAuthStore();
  auth.applyLogin({
    accessToken: "a",
    refreshToken: "r",
    expiresIn: 3600,
    user: { userId: 1, account: "alice", nickname: "Alice" }
  });
  return { contact: useContactStore(), group: useGroupStore() };
}

function request(overrides: Partial<FriendRequestDTO> = {}): FriendRequestDTO {
  return {
    requestId: 7,
    fromUserId: 1,
    toUserId: 3,
    message: "hi",
    status: 0,
    createdAt: 1,
    handledAt: 0,
    fromNickname: "Alice",
    fromAccount: "a***e",
    toNickname: "Carol",
    toAccount: "c***l",
    ...overrides
  };
}

function stubMessages() {
  vi.spyOn(ElMessage, "success").mockImplementation(() => undefined as never);
  vi.spyOn(ElMessage, "error").mockImplementation(() => undefined as never);
}

beforeEach(() => {
  vi.restoreAllMocks();
  router.push.mockReset();
  router.replace.mockReset();
});

describe("contacts view", () => {
  it("shows sent requests and withdraws through the UI", async () => {
    const { contact } = setupStores();
    vi.spyOn(contact, "fetchFriends").mockResolvedValue(undefined);
    const fetchRequests = vi.spyOn(contact, "fetchRequests").mockResolvedValue(undefined);
    stubMessages();
    const wrapper = mount(ContactsView, { global: { stubs } });
    await flushPromises();
    expect(fetchRequests).toHaveBeenCalledWith("sent");
    contact.requestsSent = [request()];
    await nextTick();
    const sent = wrapper.findAllComponents(FriendRequestList).find((c) => c.props("mode") === "sent");
    expect(sent).toBeTruthy();
    expect(sent!.text()).toContain("待处理");
    const cancel = vi.spyOn(contact, "cancelRequest").mockResolvedValue(undefined);
    await sent!.find('[data-testid="cancel-request"]').trigger("click");
    await flushPromises();
    expect(cancel).toHaveBeenCalledWith(7);
  });
});
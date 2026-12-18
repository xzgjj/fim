import { ref } from "vue";

const visible = ref(false);

/** Shared profile dialog state so the rail avatar and social pages can open the same dialog. */
export function useProfileDialog(): { visible: typeof visible; open: () => void; close: () => void } {
  return {
    visible,
    open: () => {
      visible.value = true;
    },
    close: () => {
      visible.value = false;
    }
  };
}
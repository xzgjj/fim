import { ref, watch } from "vue";

import { MediaUrlResolver, mediaUrlResolver } from "./mediaUrl";

/** Loads a signed URL for a fileId and refreshes it at most once on expiry/403. */
export function useMediaUrl(source: () => number | null | undefined, resolver: MediaUrlResolver = mediaUrlResolver) {
  const url = ref("");
  const failed = ref(false);
  const loading = ref(false);
  let generation = 0;
  let refreshed = false;

  async function load(): Promise<void> {
    const fileId = source();
    const current = ++generation;
    refreshed = false;
    failed.value = false;
    url.value = "";
    if (!fileId) return;
    loading.value = true;
    try {
      const resolved = await resolver.resolve(fileId);
      if (current === generation) url.value = resolved;
    } catch {
      if (current === generation) failed.value = true;
    } finally {
      if (current === generation) loading.value = false;
    }
  }

  async function handleMediaError(): Promise<void> {
    const fileId = source();
    if (!fileId || failed.value || !url.value) return;
    if (refreshed) {
      failed.value = true;
      return;
    }
    refreshed = true;
    const failedUrl = url.value;
    const current = generation;
    try {
      const next = await resolver.refreshOnce(fileId, failedUrl);
      if (current !== generation) return;
      if (!next) {
        failed.value = true;
        return;
      }
      url.value = next;
    } catch {
      if (current === generation) failed.value = true;
    }
  }

  watch(source, () => void load(), { immediate: true });

  return { url, failed, loading, reload: load, handleMediaError };
}
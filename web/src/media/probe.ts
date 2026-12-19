export interface ImageMeta {
  width: number;
  height: number;
}

export interface VideoMeta {
  duration: number;
  width: number;
  height: number;
}

function objectUrl(blob: Blob): string {
  return URL.createObjectURL(blob);
}

/** Reads image dimensions with createImageBitmap, falling back to an <img> probe. */
export async function probeImage(file: Blob): Promise<ImageMeta> {
  if (typeof createImageBitmap === "function") {
    const bitmap = await createImageBitmap(file);
    const meta = { width: bitmap.width, height: bitmap.height };
    bitmap.close?.();
    return meta;
  }
  const src = objectUrl(file);
  try {
    return await new Promise<ImageMeta>((resolve, reject) => {
      const img = new Image();
      img.onload = () => resolve({ width: img.naturalWidth, height: img.naturalHeight });
      img.onerror = () => reject(new Error("图片解析失败"));
      img.src = src;
    });
  } finally {
    URL.revokeObjectURL(src);
  }
}

function waitEvent(target: HTMLVideoElement, event: string, timeoutMs = 8000): Promise<void> {
  return new Promise((resolve, reject) => {
    const cleanup = (): void => {
      target.removeEventListener(event, onOk);
      target.removeEventListener("error", onErr);
      clearTimeout(timer);
    };
    const onOk = (): void => {
      cleanup();
      resolve();
    };
    const onErr = (): void => {
      cleanup();
      reject(new Error("视频解析失败"));
    };
    const timer = setTimeout(() => {
      cleanup();
      reject(new Error("视频解析超时"));
    }, timeoutMs);
    target.addEventListener(event, onOk);
    target.addEventListener("error", onErr);
  });
}

async function loadVideoElement(file: Blob): Promise<HTMLVideoElement> {
  const video = document.createElement("video");
  video.preload = "metadata";
  video.muted = true;
  video.playsInline = true;
  const src = objectUrl(file);
  video.src = src;
  try {
    await waitEvent(video, "loadedmetadata");
    return video;
  } catch (err) {
    URL.revokeObjectURL(src);
    throw err;
  }
}

/** Reads duration/width/height from loadedmetadata (seconds rounded down to integer). */
export async function probeVideo(file: Blob): Promise<VideoMeta> {
  const video = await loadVideoElement(file);
  try {
    const duration = Number.isFinite(video.duration) ? Math.max(0, Math.round(video.duration)) : 0;
    return { duration, width: video.videoWidth, height: video.videoHeight };
  } finally {
    URL.revokeObjectURL(video.src);
  }
}

/** Captures the first frame as a JPEG poster; optional and returns undefined on failure. */
export async function captureVideoPoster(file: Blob): Promise<Blob | undefined> {
  let video: HTMLVideoElement | undefined;
  try {
    video = await loadVideoElement(file);
    const canvas = document.createElement("canvas");
    canvas.width = video.videoWidth || 320;
    canvas.height = video.videoHeight || 180;
    const ctx = canvas.getContext("2d");
    if (!ctx) return undefined;
    ctx.drawImage(video, 0, 0, canvas.width, canvas.height);
    return await new Promise<Blob | undefined>((resolve) => {
      canvas.toBlob((blob) => resolve(blob ?? undefined), "image/jpeg", 0.8);
    });
  } catch {
    return undefined;
  } finally {
    if (video) URL.revokeObjectURL(video.src);
  }
}
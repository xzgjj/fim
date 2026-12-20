import axios, { type AxiosError, type AxiosRequestConfig, type AxiosResponse, type InternalAxiosRequestConfig } from "axios";

import { runtime } from "@/config/runtime";
import type { ApiEnvelope } from "@/types";
import { ApiError, ErrorCode, errorMessage } from "@/utils/error";

export interface HttpHooks {
  getAccessToken: () => string | undefined;
  getDeviceId: () => string | undefined;
  /** Single-flight refresh; returns true when a new access token is stored. */
  refresh: () => Promise<boolean>;
  onSessionExpired: () => void;
  /** Clears admin session when an admin request returns 20001/20003. */
  onAdminAuthExpired?: () => void;
}

interface RetryableConfig extends InternalAxiosRequestConfig {
  skipAuthRefresh?: boolean;
  adminAuth?: boolean;
  __retried?: boolean;
}

let hooks: HttpHooks = {
  getAccessToken: () => undefined,
  getDeviceId: () => undefined,
  refresh: async () => false,
  onSessionExpired: () => undefined
};

export function configureHttpHooks(next: HttpHooks): void {
  hooks = next;
}

export function resetHttpHooks(): void {
  hooks = {
    getAccessToken: () => undefined,
    getDeviceId: () => undefined,
    refresh: async () => false,
    onSessionExpired: () => undefined
  };
}

function attachHeaders(config: InternalAxiosRequestConfig, forceAuth = false): void {
  const existingAuth = typeof config.headers.get === "function" ? config.headers.get("Authorization") : undefined;
  if (forceAuth || !existingAuth) {
    const token = hooks.getAccessToken();
    if (token) config.headers.set("Authorization", `Bearer ${token}`);
  }
  const deviceId = hooks.getDeviceId();
  if (deviceId) config.headers.set("X-Device-Id", deviceId);
}

async function handleBusinessError(config: RetryableConfig, envelope: ApiEnvelope<unknown>): Promise<unknown> {
  const sessionInvalid =
    envelope.code === ErrorCode.UNAUTHORIZED || envelope.code === ErrorCode.SESSION_REVOKED;
  if (
    config.adminAuth &&
    (sessionInvalid || envelope.code === ErrorCode.FORBIDDEN)
  ) {
    hooks.onAdminAuthExpired?.();
    throw new ApiError(envelope.code, errorMessage(envelope.code, envelope.message));
  }
  if (sessionInvalid && !config.skipAuthRefresh && !config.__retried) {
    config.__retried = true;
    const refreshed = await hooks.refresh();
    if (refreshed) {
      attachHeaders(config, true);
      return client.request(config);
    }
    hooks.onSessionExpired();
  }
  throw new ApiError(envelope.code, errorMessage(envelope.code, envelope.message));
}

const client = axios.create({
  validateStatus: () => true,
  timeout: runtime.http.timeout
});

client.interceptors.request.use((raw) => {
  const config = raw as RetryableConfig;
  config.timeout = runtime.http.timeout;
  attachHeaders(config);
  return config;
});

client.interceptors.response.use(
  (async (response: AxiosResponse) => {
    const config = response.config as RetryableConfig;
    const envelope = response.data as ApiEnvelope<unknown> | undefined;
    if (!envelope || typeof envelope !== "object" || typeof envelope.code !== "number") {
      throw new ApiError(ErrorCode.INTERNAL_ERROR, "响应格式错误");
    }
    if (envelope.code === 0) return envelope.data;
    return handleBusinessError(config, envelope);
  }) as unknown as (response: AxiosResponse) => AxiosResponse | Promise<AxiosResponse>,
  (error: AxiosError) => {
    const maybe = error as { code?: string; name?: string } | undefined;
    if (maybe?.code === "ERR_CANCELED" || maybe?.name === "CanceledError") return Promise.reject(error);
    return Promise.reject(new ApiError(ErrorCode.INTERNAL_ERROR, "网络错误，请稍后重试"));
  }
);

function urlWithBase(url: string): string {
  if (/^https?:\/\//.test(url)) return url;
  return `${runtime.apiBaseUrl.replace(/\/$/, "")}/${url.replace(/^\//, "")}`;
}

interface RequestOptions {
  skipAuthRefresh?: boolean;
  adminAuth?: boolean;
  headers?: Record<string, string>;
}

export interface UploadOptions {
  onProgress?: (percent: number) => void;
  signal?: AbortSignal;
}

async function send<T>(method: string, url: string, data?: unknown, options?: RequestOptions): Promise<T> {
  const config: AxiosRequestConfig & { skipAuthRefresh?: boolean; adminAuth?: boolean } = {
    method,
    url: urlWithBase(url),
    data,
    headers: options?.headers,
    skipAuthRefresh: options?.skipAuthRefresh,
    adminAuth: options?.adminAuth
  };
  return client.request(config as AxiosRequestConfig) as unknown as Promise<T>;
}

async function rawGet(url: string, options?: { signal?: AbortSignal }): Promise<Response> {
  const run = (): Promise<Response> => {
    const headers: Record<string, string> = {};
    const token = hooks.getAccessToken();
    if (token) headers.Authorization = `Bearer ${token}`;
    const deviceId = hooks.getDeviceId();
    if (deviceId) headers["X-Device-Id"] = deviceId;
    return fetch(urlWithBase(url), { method: "GET", headers, signal: options?.signal });
  };
  let response = await run();
  if (response.status === 401) {
    const refreshed = await hooks.refresh();
    if (refreshed) response = await run();
    else hooks.onSessionExpired();
  }
  const contentType = response.headers.get("Content-Type") || "";
  if (!response.ok || contentType.includes("application/json")) {
    let envelope: ApiEnvelope<unknown> | undefined;
    try {
      envelope = (await response.clone().json()) as ApiEnvelope<unknown>;
    } catch {
      envelope = undefined;
    }
    if (envelope && typeof envelope.code === "number") {
      if (envelope.code === ErrorCode.UNAUTHORIZED || envelope.code === ErrorCode.SESSION_REVOKED) {
        hooks.onSessionExpired();
      }
      throw new ApiError(envelope.code, errorMessage(envelope.code, envelope.message));
    }
    throw new ApiError(ErrorCode.INTERNAL_ERROR, "网络错误，请稍后重试");
  }
  return response;
}

export const http = {
  get: <T>(url: string, options?: RequestOptions): Promise<T> => send<T>("GET", url, undefined, options),
  /** Same-origin binary download; auth headers and error envelopes are handled like JSON requests. */
  download: (url: string, options?: { signal?: AbortSignal }): Promise<Response> => rawGet(url, options),
  post: <T>(url: string, body?: unknown, options?: RequestOptions): Promise<T> =>
    send<T>("POST", url, body ?? {}, options),
  put: <T>(url: string, body?: unknown, options?: RequestOptions): Promise<T> =>
    send<T>("PUT", url, body ?? {}, options),
  delete: <T>(url: string, options?: RequestOptions): Promise<T> => send<T>("DELETE", url, undefined, options),
  /** Multipart upload with progress and cancellation support (spec4-3 W-07). */
  upload: <T>(url: string, form: FormData, options?: UploadOptions): Promise<T> => {
    const config: AxiosRequestConfig = {
      method: "POST",
      url: urlWithBase(url),
      data: form,
      signal: options?.signal,
      onUploadProgress: options?.onProgress
        ? (event) => {
            if (event.total && event.total > 0) {
              options.onProgress?.(Math.min(100, Math.round((event.loaded / event.total) * 100)));
            }
          }
        : undefined
    };
    return client.request(config) as unknown as Promise<T>;
  }
};
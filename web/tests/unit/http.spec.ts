import type { AxiosRequestConfig } from "axios";
import type { Mock } from "vitest";

const hoisted = vi.hoisted(() => {
  type Handler = (value: never) => unknown;
  return {
    requestHandlers: [] as Handler[],
    responseOk: undefined as Handler | undefined,
    responseErr: undefined as Handler | undefined,
    transport: undefined as ((config: AxiosRequestConfig) => Promise<unknown>) | undefined
  };
});

function makeHeaders(initial: unknown): { map: Map<string, string>; set(k: string, v: string): void; get(k: string): string | undefined } {
  const source = typeof initial === "object" && initial !== null ? (initial as Record<string, string>) : {};
  const map = new Map(Object.entries(source));
  return {
    map,
    set(k: string, v: string): void {
      map.set(k, v);
    },
    get(k: string): string | undefined {
      return map.get(k);
    }
  };
}

vi.mock("axios", () => {
  const fake = {
    interceptors: {
      request: {
        use(handler: (v: never) => unknown): void {
          hoisted.requestHandlers.push(handler);
        }
      },
      response: {
        use(ok: (v: never) => unknown, err: (v: never) => unknown): void {
          hoisted.responseOk = ok;
          hoisted.responseErr = err;
        }
      }
    },
    async request(config: AxiosRequestConfig & Record<string, unknown>): Promise<unknown> {
      let prepared: Record<string, unknown> = {
        ...config,
        headers:
          config.headers && typeof (config.headers as { set?: unknown }).set === "function"
            ? config.headers
            : makeHeaders(config.headers)
      };
      for (const handler of hoisted.requestHandlers) {
        prepared = (handler(prepared as never) as Record<string, unknown>) ?? prepared;
      }
      let response: unknown;
      try {
        if (!hoisted.transport) throw new Error("no transport");
        response = await hoisted.transport(prepared as unknown as AxiosRequestConfig);
      } catch (err) {
        return hoisted.responseErr?.(err as never);
      }
      return hoisted.responseOk?.(response as never);
    }
  };
  return { default: { create: () => fake } };
});

import { configureHttpHooks, http, resetHttpHooks } from "@/api/http";
import { runtime } from "@/config/runtime";
import { ApiError, ErrorCode } from "@/utils/error";

interface RecordedConfig {
  url?: string;
  headers: { get(name: string): string | undefined; set(name: string, value: string): void };
  timeout?: number;
  skipAuthRefresh?: boolean;
  __retried?: boolean;
}

function ok(data: unknown) {
  return (config: RecordedConfig) => ({
    data: { code: 0, message: "ok", data, traceId: "t" },
    status: 200,
    statusText: "OK",
    headers: {},
    config,
    request: {}
  });
}

function businessError(code: number, message = "") {
  return (config: RecordedConfig) => ({
    data: { code, message, data: null, traceId: "t" },
    status: 200,
    statusText: "OK",
    headers: {},
    config,
    request: {}
  });
}

function rawResponse(status: number, contentType: string, body: string): Response {
  return {
    status,
    ok: status >= 200 && status < 300,
    headers: { get: (name: string) => (name.toLowerCase() === "content-type" ? contentType : null) },
    clone: () => rawResponse(status, contentType, body),
    json: async () => JSON.parse(body) as unknown,
    blob: async () => new Blob([body])
  } as Response;
}

describe("http raw download", () => {
  let refresh: Mock<() => Promise<boolean>>;
  let onSessionExpired: Mock<() => void>;
  let token: string;

  beforeEach(() => {
    token = "access-1";
    refresh = vi.fn<() => Promise<boolean>>(async () => true);
    onSessionExpired = vi.fn<() => void>();
    configureHttpHooks({
      getAccessToken: () => token,
      getDeviceId: () => "device-1",
      refresh,
      onSessionExpired
    });
  });

  afterEach(() => {
    resetHttpHooks();
    vi.unstubAllGlobals();
  });

  it("fetches binary bytes with auth headers and skips JSON envelope parsing", async () => {
    const pdf = rawResponse(200, "application/pdf", "%PDF-1.7");
    const fetchMock = vi.fn(async () => pdf);
    vi.stubGlobal("fetch", fetchMock);
    const response = await http.download("/files/8/download");
    expect(response).toBe(pdf);
    expect(fetchMock).toHaveBeenCalledWith(`${runtime.apiBaseUrl}/files/8/download`, {
      method: "GET",
      headers: { Authorization: "Bearer access-1", "X-Device-Id": "device-1" },
      signal: undefined
    });
  });

  it("refreshes once on HTTP 401 and replays with the new token", async () => {
    const unauthorized = rawResponse(401, "application/json", JSON.stringify({ code: 20001, message: "未登录" }));
    const file = rawResponse(200, "application/pdf", "%PDF-1.7");
    const calls: Array<{ headers: Record<string, string> }> = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (_url: string, init?: { headers?: Record<string, string> }) => {
        calls.push({ headers: init?.headers ?? {} });
        return calls.length === 1 ? unauthorized : file;
      })
    );
    refresh.mockImplementation(async () => {
      token = "access-2";
      return true;
    });
    await expect(http.download("/files/8/download")).resolves.toBe(file);
    expect(refresh).toHaveBeenCalledTimes(1);
    expect(calls).toHaveLength(2);
    expect(calls[1]?.headers.Authorization).toBe("Bearer access-2");
  });

  it("rejects JSON error envelopes from the download endpoint with ApiError", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        rawResponse(200, "application/json", JSON.stringify({ code: ErrorCode.FILE_NOT_FOUND, message: "" }))
      )
    );
    await expect(http.download("/files/999/download")).rejects.toMatchObject({
      code: ErrorCode.FILE_NOT_FOUND,
      message: "文件不存在或已失效"
    });
  });
});

describe("http wrapper", () => {
  let calls: RecordedConfig[];
  let refresh: Mock<() => Promise<boolean>>;
  let onSessionExpired: Mock<() => void>;
  let token: string;

  beforeEach(() => {
    calls = [];
    token = "access-1";
    refresh = vi.fn<() => Promise<boolean>>(async () => true);
    onSessionExpired = vi.fn<() => void>();
    configureHttpHooks({
      getAccessToken: () => token,
      getDeviceId: () => "device-1",
      refresh,
      onSessionExpired
    });
  });

  afterEach(() => {
    resetHttpHooks();
    vi.unstubAllGlobals();
    hoisted.transport = undefined;
  });

  function recordTransport() {
    hoisted.transport = async (config) => {
      const copied = config as unknown as RecordedConfig;
      calls.push(copied);
      return ok({ ok: true })(copied);
    };
  }

  it("attaches headers and unwraps code=0 envelope", async () => {
    recordTransport();
    const result = await http.get<{ ok: boolean }>("/ping");
    expect(result).toEqual({ ok: true });
    expect(calls).toHaveLength(1);
    expect(calls[0]?.url).toBe(`${runtime.apiBaseUrl}/ping`);
    expect(calls[0]?.headers.get("Authorization")).toBe("Bearer access-1");
    expect(calls[0]?.headers.get("X-Device-Id")).toBe("device-1");
    expect(calls[0]?.timeout).toBe(runtime.http.timeout);
  });

  it("maps business error codes to ApiError copy", async () => {
    hoisted.transport = async (config) => businessError(ErrorCode.RATE_LIMITED)(config as unknown as RecordedConfig);
    await expect(http.get("/x")).rejects.toMatchObject({ code: ErrorCode.RATE_LIMITED, message: "操作过于频繁" });
    hoisted.transport = async (config) => businessError(ErrorCode.RECALL_EXPIRED)(config as unknown as RecordedConfig);
    await expect(http.get("/x")).rejects.toMatchObject({ code: ErrorCode.RECALL_EXPIRED, message: "超过24小时不可撤回" });
    hoisted.transport = async (config) => businessError(12345)(config as unknown as RecordedConfig);
    await expect(http.get("/x")).rejects.toMatchObject({ code: 12345, message: "操作失败" });
  });

  it("refreshes once on 20001 and replays with the new token", async () => {
    hoisted.transport = async (config) => {
      const copied = config as unknown as RecordedConfig;
      calls.push(copied);
      if (calls.length === 1) return businessError(ErrorCode.UNAUTHORIZED)(copied);
      expect(copied.headers.get("Authorization")).toBe("Bearer access-2");
      return ok({ replayed: true })(copied);
    };
    refresh.mockImplementation(async () => {
      token = "access-2";
      return true;
    });
    await expect(http.get("/secure")).resolves.toEqual({ replayed: true });
    expect(refresh).toHaveBeenCalledTimes(1);
    expect(calls).toHaveLength(2);
    expect(calls[1]?.__retried).toBe(true);
    expect(onSessionExpired).not.toHaveBeenCalled();
  });

  it("calls onSessionExpired and rejects when refresh fails", async () => {
    hoisted.transport = async (config) => {
      calls.push(config as unknown as RecordedConfig);
      return businessError(ErrorCode.UNAUTHORIZED)(config as unknown as RecordedConfig);
    };
    refresh.mockResolvedValue(false);
    await expect(http.get("/secure")).rejects.toMatchObject({ code: ErrorCode.UNAUTHORIZED });
    expect(refresh).toHaveBeenCalledTimes(1);
    expect(onSessionExpired).toHaveBeenCalledTimes(1);
  });

  it("stops after one replay when retried request still returns 20001", async () => {
    hoisted.transport = async (config) => {
      calls.push(config as unknown as RecordedConfig);
      return businessError(ErrorCode.UNAUTHORIZED)(config as unknown as RecordedConfig);
    };
    await expect(http.get("/secure")).rejects.toMatchObject({ code: ErrorCode.UNAUTHORIZED });
    expect(refresh).toHaveBeenCalledTimes(1);
    expect(calls).toHaveLength(2);
  });

  it("does not refresh for skipAuthRefresh requests", async () => {
    hoisted.transport = async (config) => {
      calls.push(config as unknown as RecordedConfig);
      return businessError(ErrorCode.UNAUTHORIZED)(config as unknown as RecordedConfig);
    };
    await expect(
      http.post("/auth/login", { account: "a" }, { skipAuthRefresh: true })
    ).rejects.toMatchObject({ code: ErrorCode.UNAUTHORIZED });
    expect(refresh).not.toHaveBeenCalled();
    expect(calls).toHaveLength(1);
  });

  it("clears admin session on admin 20003 without refreshing the user token", async () => {
    const onAdminAuthExpired = vi.fn<() => void>();
    configureHttpHooks({
      getAccessToken: () => token,
      getDeviceId: () => "device-1",
      refresh,
      onSessionExpired,
      onAdminAuthExpired
    });
    hoisted.transport = async (config) => {
      calls.push(config as unknown as RecordedConfig);
      return businessError(ErrorCode.FORBIDDEN)(config as unknown as RecordedConfig);
    };
    await expect(
      http.get("/admin/users", { skipAuthRefresh: true, adminAuth: true })
    ).rejects.toMatchObject({ code: ErrorCode.FORBIDDEN });
    expect(onAdminAuthExpired).toHaveBeenCalledTimes(1);
    expect(refresh).not.toHaveBeenCalled();
    expect(calls).toHaveLength(1);
  });

  it("maps network failures and malformed envelopes to internal errors", async () => {
    hoisted.transport = async () => {
      throw new Error("offline");
    };
    await expect(http.get("/x")).rejects.toMatchObject({
      code: ErrorCode.INTERNAL_ERROR,
      message: "服务暂不可用，请稍后重试"
    });
    hoisted.transport = async () => ({ data: "bad", status: 200, config: {} });
    const error = await http.get("/x").catch((err: unknown) => err);
    expect(error).toBeInstanceOf(ApiError);
    expect((error as ApiError).code).toBe(ErrorCode.INTERNAL_ERROR);
  });
});
import { configureRuntime, initRuntime, resetRuntime, runtime, wsEndpoint } from "@/config/runtime";

describe("runtime config", () => {
  afterEach(() => resetRuntime());

  it("exposes defaults for every tunable parameter", () => {
    expect(runtime.ws.reconnectBase).toBeGreaterThan(0);
    expect(runtime.ws.reconnectMax).toBeGreaterThanOrEqual(runtime.ws.reconnectBase);
    expect(runtime.ws.ackTimeout).toBeGreaterThan(0);
    expect(runtime.ws.heartbeatInterval).toBeGreaterThan(0);
    expect(runtime.msg.textMaxLen).toBeGreaterThan(0);
    expect(runtime.conv.historyPageSize).toBeGreaterThan(0);
    expect(runtime.conv.syncMaxConvs).toBeGreaterThan(0);
    expect(runtime.ui.virtualScrollThreshold).toBeGreaterThan(0);
  });

  it("accepts camelCase overrides", () => {
    configureRuntime({ ws: { ackTimeout: 123 } });
    expect(runtime.ws.ackTimeout).toBe(123);
    expect(runtime.ws.ackRetryMax).toBeGreaterThan(0);
  });

  it("accepts snake_case /config.json keys", async () => {
    const fetcher = vi.fn(async () => ({
      ok: true,
      json: async () => ({
        ws: { reconnect_base: 11, reconnect_max: 22, reconnect_jitter: 33, ack_timeout: 44, ack_retry_max: 5, client_heartbeat_interval: 66 },
        ui: { virtual_scroll_threshold: 77, bundle_budget: 88 },
        msg: { text_max_len: 99 },
        conv: { history_page_size: 12, sync_max_convs: 13, sync_max_per_conv: 14 }
      })
    })) as unknown as typeof fetch;
    await initRuntime(fetcher);
    expect(fetcher).toHaveBeenCalledWith("/config.json");
    expect(runtime.ws).toMatchObject({
      reconnectBase: 11, reconnectMax: 22, reconnectJitter: 33, ackTimeout: 44, ackRetryMax: 5, heartbeatInterval: 66
    });
    expect(runtime.ui.virtualScrollThreshold).toBe(77);
    expect(runtime.ui.bundleBudgetKb).toBe(88);
    expect(runtime.msg.textMaxLen).toBe(99);
    expect(runtime.conv).toMatchObject({ historyPageSize: 12, syncMaxConvs: 13, syncMaxPerConv: 14 });
  });

  it("ignores config.json failures and merges window override", async () => {
    window.__FIM_CONFIG__ = { ws: { ack_timeout: 321 } };
    const fetcher = vi.fn(async () => Promise.reject(new Error("offline"))) as unknown as typeof fetch;
    await initRuntime(fetcher);
    expect(runtime.ws.ackTimeout).toBe(321);
    delete window.__FIM_CONFIG__;
  });

  it("builds encoded ws endpoints", () => {
    configureRuntime({ wsBaseUrl: "ws://example.test/" });
    expect(wsEndpoint("a b/c")).toBe("ws://example.test/ws?ticket=a%20b%2Fc");
  });
});
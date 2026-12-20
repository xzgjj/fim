/**
 * Single source of truth for every tunable numeric parameter in the web app.
 * Values marked [需实测/查询硬件手册后填写] are placeholders until measured.
 * Runtime override precedence: defaults < VITE_* env < /config.json < window.__FIM_CONFIG__.
 */
export interface RuntimeConfig {
  apiBaseUrl: string;
  wsBaseUrl: string;
  http: {
    /** [需实测/查询硬件手册后填写] REST request timeout in ms */
    timeout: number;
  };
  ws: {
    /** [需实测/查询硬件手册后填写] exponential backoff base in ms */
    reconnectBase: number;
    /** [需实测/查询硬件手册后填写] backoff cap in ms */
    reconnectMax: number;
    /** [需实测/查询硬件手册后填写] additional random jitter in ms */
    reconnectJitter: number;
    /** [需实测/查询硬件手册后填写] ack wait timeout in ms */
    ackTimeout: number;
    /** [需实测/查询硬件手册后填写] ack retry count */
    ackRetryMax: number;
    /** [需实测/查询硬件手册后填写] ping interval in ms */
    heartbeatInterval: number;
  };
  ui: {
    /** [需实测/查询硬件手册后填写] messages before virtual scrolling is enabled */
    virtualScrollThreshold: number;
    /** [需实测/查询硬件手册后填写] fixed row height in px for the virtual list */
    messageRowHeight: number;
    /** [需实测/查询硬件手册后填写] extra rows rendered around the viewport */
    virtualOverscan: number;
    /** [需实测/查询硬件手册后填写] distance from bottom in px that still counts as "at bottom" */
    scrollBottomThreshold: number;
    /** [需实测/查询硬件手册后填写] first-screen bundle budget in KB */
    bundleBudgetKb: number;
    /** [需实测/查询硬件手册后填写] search input debounce in ms */
    interactionDebounceMs: number;
  };
  msg: {
    /** [需实测/查询硬件手册后填写] text message max length */
    textMaxLen: number;
  };
  conv: {
    /** [需实测/查询硬件手册后填写] history page size */
    historyPageSize: number;
    /** [需实测/查询硬件手册后填写] max messages per conversation per sync item */
    syncMaxPerConv: number;
    /** [需实测/查询硬件手册后填写] conversations per sync batch */
    syncMaxConvs: number;
  };
  search: {
    /** [需实测/查询硬件手册后填写] max results returned by user/group search */
    maxResults: number;
  };
  page: {
    /** [需实测/查询硬件手册后填写] max page size for social lists */
    maxSize: number;
  };
  group: {
    /** [需实测/查询硬件手册后填写] max members in a group */
    maxMember: number;
    /** [需实测/查询硬件手册后填写] max single mute duration in minutes */
    muteMaxMinutes: number;
    /** [需实测/查询硬件手册后填写] max group notice length */
    noticeMaxLen: number;
    /** [需实测/查询硬件手册后填写] max group name length */
    nameMaxLen: number;
    /** [需实测/查询硬件手册后填写] member count above which events omit memberIds */
    broadcastThreshold: number;
  };
  file: {
    /** max upload size in bytes for documents, images and voice; mirrors server file.max_size */
    maxSize: number;
    /** max upload size in bytes for videos; mirrors server file.video_max_size */
    videoMaxSize: number;
    /** max files attached to one send action */
    maxCount: number;
    /** files at or below this size may be auto-downloaded */
    autoDownloadMaxSize: number;
    /** signed URL TTL hint in ms; mirrors server file.url_ttl */
    urlTtl: number;
  };
  voice: {
    /** [需实测/查询硬件手册后填写] max recording duration in seconds; mirrors server voice.max_duration */
    maxDuration: number;
  };
  admin: {
    /** admin list page size */
    pageSize: number;
    /** dashboard daily chart range in days */
    dashboardRangeDays: number;
  };
  call: {
    /** [需实测/查询硬件手册后填写] ring timeout in ms; mirrors server call.ring_timeout */
    ringTimeout: number;
    /** [需实测/查询硬件手册后填写] TURN credential TTL in ms; mirrors server call.turn_credential_ttl */
    turnCredentialTtl: number;
    /** [需实测/查询硬件手册后填写] how long a failed/disconnected ICE state may linger before hanging up */
    iceDisconnectTimeout: number;
  };
}

export type RuntimeOverrides = {
  [K in keyof RuntimeConfig]?: RuntimeConfig[K] extends object
    ? Partial<RuntimeConfig[K]>
    : RuntimeConfig[K];
};

const DEFAULTS: RuntimeConfig = {
  apiBaseUrl: "/api/v1",
  wsBaseUrl: "",
  http: {
    timeout: 10000 // [需实测/查询硬件手册后填写]
  },
  ws: {
    reconnectBase: 300, // [需实测/查询硬件手册后填写]
    reconnectMax: 5000, // [需实测/查询硬件手册后填写]
    reconnectJitter: 200, // [需实测/查询硬件手册后填写]
    ackTimeout: 1500, // [需实测/查询硬件手册后填写]
    ackRetryMax: 2, // [需实测/查询硬件手册后填写]
    heartbeatInterval: 15000 // [需实测/查询硬件手册后填写]
  },
  ui: {
    virtualScrollThreshold: 50, // [需实测/查询硬件手册后填写]
    messageRowHeight: 76, // [需实测/查询硬件手册后填写]
    virtualOverscan: 5, // [需实测/查询硬件手册后填写]
    scrollBottomThreshold: 80, // [需实测/查询硬件手册后填写]
    bundleBudgetKb: 512, // [需实测/查询硬件手册后填写]
    interactionDebounceMs: 300 // [需实测/查询硬件手册后填写]
  },
  msg: {
    textMaxLen: 2000 // [需实测/查询硬件手册后填写]
  },
  conv: {
    historyPageSize: 30, // [需实测/查询硬件手册后填写]
    syncMaxPerConv: 100, // [需实测/查询硬件手册后填写]
    syncMaxConvs: 10 // [需实测/查询硬件手册后填写]
  },
  search: {
    maxResults: 20 // [需实测/查询硬件手册后填写]
  },
  page: {
    maxSize: 50 // [需实测/查询硬件手册后填写]
  },
  group: {
    maxMember: 500, // [需实测/查询硬件手册后填写]
    muteMaxMinutes: 10080, // [需实测/查询硬件手册后填写]
    noticeMaxLen: 500, // [需实测/查询硬件手册后填写]
    nameMaxLen: 30, // [需实测/查询硬件手册后填写]
    broadcastThreshold: 200 // [需实测/查询硬件手册后填写]
  },
  file: {
    maxSize: 100 * 1024 * 1024,
    videoMaxSize: 500 * 1024 * 1024,
    maxCount: 20,
    autoDownloadMaxSize: 200 * 1024 * 1024,
    urlTtl: 5 * 60 * 1000
  },
  voice: {
    maxDuration: 60 // [需实测/查询硬件手册后填写]
  },
  admin: {
    pageSize: 20,
    dashboardRangeDays: 7
  },
  call: {
    ringTimeout: 30 * 1000, // [需实测/查询硬件手册后填写]
    turnCredentialTtl: 10 * 60 * 1000, // [需实测/查询硬件手册后填写]
    iceDisconnectTimeout: 5 * 1000 // [需实测/查询硬件手册后填写]
  }
};

function cloneConfig(cfg: RuntimeConfig): RuntimeConfig {
  return {
    ...cfg,
    http: { ...cfg.http },
    ws: { ...cfg.ws },
    ui: { ...cfg.ui },
    msg: { ...cfg.msg },
    conv: { ...cfg.conv },
    search: { ...cfg.search },
    page: { ...cfg.page },
    group: { ...cfg.group },
    file: { ...cfg.file },
    voice: { ...cfg.voice },
    admin: { ...cfg.admin },
    call: { ...cfg.call }
  };
}

export const runtime: RuntimeConfig = cloneConfig(DEFAULTS);

function mergeSection<T extends object>(target: T, patch: unknown): void {
  if (!patch || typeof patch !== "object") return;
  for (const [key, value] of Object.entries(patch)) {
    if (value !== undefined && value !== null && key in target) {
      (target as Record<string, unknown>)[key] = value;
    }
  }
}

/** Merges snake_case runtime JSON keys (as specified in spec2-3) or camelCase keys. */
function applyOverrides(patch: unknown): void {
  if (!patch || typeof patch !== "object") return;
  const source = patch as Record<string, unknown>;
  if (typeof source.apiBaseUrl === "string") runtime.apiBaseUrl = source.apiBaseUrl;
  if (typeof source.wsBaseUrl === "string") runtime.wsBaseUrl = source.wsBaseUrl;
  applySnakeSections(source);
  if (source.http) mergeSection(runtime.http, source.http);
  if (source.ws) mergeSection(runtime.ws, source.ws);
  if (source.ui) mergeSection(runtime.ui, source.ui);
  if (source.msg) mergeSection(runtime.msg, source.msg);
  if (source.conv) mergeSection(runtime.conv, source.conv);
  if (source.search) mergeSection(runtime.search, source.search);
  if (source.page) mergeSection(runtime.page, source.page);
  if (source.group) mergeSection(runtime.group, source.group);
  if (source.file) mergeSection(runtime.file, source.file);
  if (source.voice) mergeSection(runtime.voice, source.voice);
  if (source.admin) mergeSection(runtime.admin, source.admin);
  if (source.call) mergeSection(runtime.call, source.call);
}

function applySnakeSections(source: Record<string, unknown>): void {
  const ws = source.ws as Record<string, unknown> | undefined;
  if (ws) {
    if (typeof ws.reconnect_base === "number") runtime.ws.reconnectBase = ws.reconnect_base;
    if (typeof ws.reconnect_max === "number") runtime.ws.reconnectMax = ws.reconnect_max;
    if (typeof ws.reconnect_jitter === "number") runtime.ws.reconnectJitter = ws.reconnect_jitter;
    if (typeof ws.ack_timeout === "number") runtime.ws.ackTimeout = ws.ack_timeout;
    if (typeof ws.ack_retry_max === "number") runtime.ws.ackRetryMax = ws.ack_retry_max;
    if (typeof ws.client_heartbeat_interval === "number") {
      runtime.ws.heartbeatInterval = ws.client_heartbeat_interval;
    }
  }
  const ui = source.ui as Record<string, unknown> | undefined;
  if (ui) {
    if (typeof ui.virtual_scroll_threshold === "number") {
      runtime.ui.virtualScrollThreshold = ui.virtual_scroll_threshold;
    }
    if (typeof ui.bundle_budget === "number") runtime.ui.bundleBudgetKb = ui.bundle_budget;
    if (typeof ui.interaction_debounce_ms === "number") {
      runtime.ui.interactionDebounceMs = ui.interaction_debounce_ms;
    }
  }
  const search = source.search as Record<string, unknown> | undefined;
  if (search && typeof search.max_results === "number") runtime.search.maxResults = search.max_results;
  const page = source.page as Record<string, unknown> | undefined;
  if (page && typeof page.max_size === "number") runtime.page.maxSize = page.max_size;
  const group = source.group as Record<string, unknown> | undefined;
  if (group) {
    if (typeof group.max_member === "number") runtime.group.maxMember = group.max_member;
    if (typeof group.mute_max_minutes === "number") runtime.group.muteMaxMinutes = group.mute_max_minutes;
    if (typeof group.notice_max_len === "number") runtime.group.noticeMaxLen = group.notice_max_len;
    if (typeof group.name_max_len === "number") runtime.group.nameMaxLen = group.name_max_len;
    if (typeof group.broadcast_threshold === "number") {
      runtime.group.broadcastThreshold = group.broadcast_threshold;
    }
  }
  const msg = source.msg as Record<string, unknown> | undefined;
  if (msg && typeof msg.text_max_len === "number") runtime.msg.textMaxLen = msg.text_max_len;
  const conv = source.conv as Record<string, unknown> | undefined;
  if (conv) {
    if (typeof conv.history_page_size === "number") runtime.conv.historyPageSize = conv.history_page_size;
    if (typeof conv.sync_max_per_conv === "number") runtime.conv.syncMaxPerConv = conv.sync_max_per_conv;
    if (typeof conv.sync_max_convs === "number") runtime.conv.syncMaxConvs = conv.sync_max_convs;
  }
  applyMediaSnakeSections(source);
}

function applyMediaSnakeSections(source: Record<string, unknown>): void {
  const file = source.file as Record<string, unknown> | undefined;
  if (file) {
    if (typeof file.max_size === "number") runtime.file.maxSize = file.max_size;
    if (typeof file.video_max_size === "number") runtime.file.videoMaxSize = file.video_max_size;
    if (typeof file.max_count === "number") runtime.file.maxCount = file.max_count;
    if (typeof file.auto_download_max_size === "number") {
      runtime.file.autoDownloadMaxSize = file.auto_download_max_size;
    }
    if (typeof file.url_ttl === "number") runtime.file.urlTtl = file.url_ttl;
  }
  const voice = source.voice as Record<string, unknown> | undefined;
  if (voice && typeof voice.max_duration === "number") runtime.voice.maxDuration = voice.max_duration;
  const admin = source.admin as Record<string, unknown> | undefined;
  if (admin) {
    if (typeof admin.page_size === "number") runtime.admin.pageSize = admin.page_size;
    if (typeof admin.dashboard_range_days === "number") runtime.admin.dashboardRangeDays = admin.dashboard_range_days;
  }
  const call = source.call as Record<string, unknown> | undefined;
  if (!call) return;
  if (typeof call.ring_timeout === "number") runtime.call.ringTimeout = call.ring_timeout;
  if (typeof call.turn_credential_ttl === "number") {
    runtime.call.turnCredentialTtl = call.turn_credential_ttl;
  }
  if (typeof call.ice_disconnect_timeout === "number") {
    runtime.call.iceDisconnectTimeout = call.ice_disconnect_timeout;
  }
}

export function configureRuntime(overrides: RuntimeOverrides | Record<string, unknown>): void {
  applyOverrides(overrides);
}

export function resetRuntime(): void {
  Object.assign(runtime, cloneConfig(DEFAULTS));
}

/** Loads build-time env and runtime /config.json (best-effort). */
export async function initRuntime(fetcher: typeof fetch = fetch): Promise<void> {
  const env = import.meta.env ?? {};
  if (env.VITE_API_BASE_URL) runtime.apiBaseUrl = env.VITE_API_BASE_URL;
  if (env.VITE_WS_BASE_URL) runtime.wsBaseUrl = env.VITE_WS_BASE_URL;
  try {
    const resp = await fetcher("/config.json");
    if (resp.ok) applyOverrides(await resp.json());
  } catch {
    // Runtime config file is optional; defaults remain in effect.
  }
  if (typeof window !== "undefined" && window.__FIM_CONFIG__) {
    applyOverrides(window.__FIM_CONFIG__);
  }
}

export function wsEndpoint(ticket: string): string {
  const base = runtime.wsBaseUrl || deriveWsBase();
  return `${base.replace(/\/$/, "")}/ws?ticket=${encodeURIComponent(ticket)}`;
}

function deriveWsBase(): string {
  const loc = globalThis.location;
  if (!loc) return "ws://127.0.0.1:8888";
  const scheme = loc.protocol === "https:" ? "wss" : "ws";
  return `${scheme}://${loc.host}`;
}
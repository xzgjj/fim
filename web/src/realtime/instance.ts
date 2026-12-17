import type { RealtimeClient } from "./RealtimeClient";

let activeClient: RealtimeClient | undefined;

/** Wires the single RealtimeClient instance during app bootstrap. */
export function setRealtimeClient(client: RealtimeClient | undefined): void {
  activeClient = client;
}

export function getRealtimeClient(): RealtimeClient {
  if (!activeClient) throw new Error("RealtimeClient 尚未初始化");
  return activeClient;
}

export function hasRealtimeClient(): boolean {
  return activeClient !== undefined;
}
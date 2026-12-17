import { monotonicFactory } from "ulid";

const factory = monotonicFactory();

/** Generates a monotonically increasing ULID for clientMsgId/reqId. */
export function nextId(): string {
  return factory();
}
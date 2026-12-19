/** Frozen frame command names; mirrors pkg/wsproto/wsproto.go. */
export const Cmd = {
  ping: "ping",
  pong: "pong",
  error: "error",
  kick: "kick",
  serverReconnect: "server.reconnect",
  authExpired: "auth.expired",
  msgSend: "msg.send",
  msgAck: "msg.ack",
  msgPush: "msg.push",
  msgRecall: "msg.recall",
  msgEdit: "msg.edit",
  msgRead: "msg.read",
  msgSync: "msg.sync",
  convPin: "conv.pin",
  convUpdate: "conv.update",
  presenceUpdate: "presence.update",
  friendApply: "friend.apply",
  friendAccept: "friend.accept",
  friendDelete: "friend.delete",
  groupNotify: "group.notify",
  typing: "typing",
  callInvite: "call.invite",
  callAccept: "call.accept",
  callAnswer: "call.answer",
  callReject: "call.reject",
  callCandidate: "call.candidate",
  callHangup: "call.hangup",
  callTimeout: "call.timeout",
  callBusy: "call.busy",
  callOffline: "call.offline"
} as const;

export type CmdName = (typeof Cmd)[keyof typeof Cmd];

/** Maps an outbound request command to the inbound frame that completes it. */
export const RESPONSE_CMD: Record<string, string> = {
  [Cmd.msgSend]: Cmd.msgAck,
  [Cmd.msgRecall]: Cmd.msgRecall,
  [Cmd.msgEdit]: Cmd.msgEdit,
  [Cmd.msgRead]: Cmd.msgRead,
  [Cmd.convPin]: Cmd.convUpdate
};
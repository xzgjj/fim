import { defineStore } from "pinia";

import { conversationApi } from "@/api/conversation";
import { runtime } from "@/config/runtime";
import { t } from "@/i18n/locales";
import { uploadMedia, validateLocalFile, isUploadCancelled, UploadCancelledError } from "@/media/uploader";
import { Cmd } from "@/realtime/frames";
import { RealtimeRequestError } from "@/realtime/RealtimeClient";
import { getRealtimeClient } from "@/realtime/instance";
import type { FileCategory, Frame, LocalMessage, MessageDTO, SyncItem, UploadResult } from "@/types";
import {
  FILE_CATEGORY_IMAGE,
  MSG_STATUS_RECALLED,
  MSG_TYPE_FILE,
  MSG_TYPE_IMAGE,
  MSG_TYPE_TEXT,
  MSG_TYPE_VIDEO,
  MSG_TYPE_VOICE
} from "@/types";
import { nextId } from "@/utils/ulid";
import { useAuthStore } from "./auth";
import { useConversationStore } from "./conversation";

export interface MessageBucket {
  byId: Map<number, LocalMessage>;
  byClient: Map<string, LocalMessage>;
  maxSeq: number;
  hasMore: boolean;
  nextCursor?: number;
  loaded: boolean;
  loadingMore: boolean;
  readSeq: number;
  peerReadSeq: number;
  hole: boolean;
  syncingAfterSeq?: number;
}

function clientKey(senderId: number, clientMsgId: string): string {
  return `${senderId}:${clientMsgId}`;
}

function newBucket(): MessageBucket {
  return {
    byId: new Map<number, LocalMessage>(),
    byClient: new Map<string, LocalMessage>(),
    maxSeq: 0,
    hasMore: false,
    loaded: false,
    loadingMore: false,
    readSeq: 0,
    peerReadSeq: 0,
    hole: false
  };
}

function sortedSeqs(bucket: MessageBucket): number[] {
  return [...bucket.byId.keys()].filter((id) => id > 0).sort((a, b) => a - b);
}

function hasInternalGap(seqs: number[]): boolean {
  for (let i = 1; i < seqs.length; i += 1) {
    if (seqs[i]! - seqs[i - 1]! > 1) return true;
  }
  return false;
}

function contiguousEnd(seqs: number[]): number {
  if (seqs.length === 0) return 0;
  let end = seqs[0]!;
  for (let i = 1; i < seqs.length; i += 1) {
    if (seqs[i]! !== end + 1) break;
    end = seqs[i]!;
  }
  return end;
}

function mergeServerMessage(bucket: MessageBucket, incoming: MessageDTO): LocalMessage {
  const byClient = incoming.clientMsgId
    ? bucket.byClient.get(clientKey(incoming.senderId, incoming.clientMsgId))
    : undefined;
  const existing = bucket.byId.get(incoming.id) ?? byClient;
  const target: LocalMessage = existing ?? { ...incoming };
  Object.assign(target, incoming, { sending: false, failed: false, uploading: false, uploadError: undefined });
  bucket.byId.set(incoming.id, target);
  if (incoming.clientMsgId) bucket.byClient.set(clientKey(incoming.senderId, incoming.clientMsgId), target);
  bucket.maxSeq = Math.max(bucket.maxSeq, incoming.seq);
  return target;
}

function dataOf(frame: Frame): Record<string, unknown> {
  if (!frame.data || typeof frame.data !== "object") return {};
  return frame.data as Record<string, unknown>;
}

function num(value: unknown, fallback = 0): number {
  return typeof value === "number" && Number.isFinite(value) ? value : fallback;
}

/** In-flight uploads keyed by `${senderId}:${clientMsgId}` so cancellation can abort the request. */
const uploadAborts = new Map<string, AbortController>();
/** Retained upload input so a failed upload can be retried without reselecting the file. */
const uploadInputs = new Map<string, SendMediaInput>();

function dropUploadTask(key: string): void {
  uploadAborts.delete(key);
  uploadInputs.delete(key);
}

export interface SendMediaInput {
  msgType: typeof MSG_TYPE_IMAGE | typeof MSG_TYPE_FILE | typeof MSG_TYPE_VOICE | typeof MSG_TYPE_VIDEO;
  file: Blob;
  filename: string;
  category: FileCategory;
  width?: number;
  height?: number;
  duration?: number;
  poster?: Blob;
  posterFilename?: string;
}

function buildDisplayContent(
  result: UploadResult,
  msgType: SendMediaInput["msgType"],
  input: SendMediaInput,
  posterFileId?: number
): Record<string, unknown> {
  const content: Record<string, unknown> = {
    fileId: result.fileId,
    name: result.name,
    size: result.size,
    mime: result.mime
  };
  if (msgType === MSG_TYPE_FILE) return content;
  if (msgType === MSG_TYPE_VOICE) {
    content.duration = Math.max(1, Math.round(input.duration ?? 1));
    return content;
  }
  content.duration = Math.max(0, Math.round(input.duration ?? 0));
  if (input.width && input.width > 0) content.width = Math.round(input.width);
  if (input.height && input.height > 0) content.height = Math.round(input.height);
  if (msgType === MSG_TYPE_VIDEO && posterFileId && posterFileId > 0) content.posterFileId = posterFileId;
  return content;
}

/** Gateway MediaGuard only accepts whitelisted wire fields (spec4-2 V-01); display metadata stays local. */
function buildSendContent(msgType: SendMediaInput["msgType"], content: Record<string, unknown>): Record<string, unknown> {
  const fileId = num(content.fileId);
  if (msgType === MSG_TYPE_FILE) return { fileId };
  if (msgType === MSG_TYPE_VOICE) return { fileId, duration: num(content.duration) };
  if (msgType === MSG_TYPE_IMAGE) {
    const out: Record<string, unknown> = { fileId };
    if (num(content.width) > 0) out.width = num(content.width);
    if (num(content.height) > 0) out.height = num(content.height);
    return out;
  }
  const out: Record<string, unknown> = {
    fileId,
    duration: num(content.duration),
    width: num(content.width),
    height: num(content.height)
  };
  if (num(content.posterFileId) > 0) out.posterFileId = num(content.posterFileId);
  return out;
}

function revokePreview(msg: LocalMessage | undefined): void {
  if (msg?.previewUrl && msg.previewUrl.startsWith("blob:")) {
    try {
      URL.revokeObjectURL(msg.previewUrl);
    } catch {
      // Object URL may already be revoked.
    }
  }
}

export const useMessageStore = defineStore("message", {
  state: () => ({
    buckets: {} as Record<number, MessageBucket>,
    nextLocalId: -1
  }),
  actions: {
    ensureBucket(conversationId: number): MessageBucket {
      const existing = this.buckets[conversationId];
      if (existing) return existing;
      const created = newBucket();
      this.buckets[conversationId] = created;
      return this.buckets[conversationId]!;
    },
    sortedMessages(conversationId: number): LocalMessage[] {
      const bucket = this.buckets[conversationId];
      if (!bucket) return [];
      const seen = new Set<LocalMessage>();
      for (const msg of bucket.byId.values()) seen.add(msg);
      for (const msg of bucket.byClient.values()) {
        if (!bucket.byId.has(msg.id)) seen.add(msg);
      }
      return [...seen].sort((a, b) => {
        if (a.seq !== b.seq) return a.seq - b.seq;
        return a.createdAt - b.createdAt;
      });
    },
    refreshGapState(bucket: MessageBucket, conversationId: number, jumpAfterSeq?: number): void {
      const seqs = sortedSeqs(bucket);
      const internalGap = hasInternalGap(seqs);
      const gap = internalGap || jumpAfterSeq !== undefined;
      bucket.hole = gap;
      if (!gap) {
        bucket.syncingAfterSeq = undefined;
        return;
      }
      if (bucket.syncingAfterSeq !== undefined) return;
      const internalAfter = contiguousEnd(seqs);
      const afterSeq = jumpAfterSeq !== undefined ? Math.min(jumpAfterSeq, internalAfter) : internalAfter;
      bucket.syncingAfterSeq = afterSeq;
      try {
        getRealtimeClient().send(Cmd.msgSync, {
          conversationId,
          afterSeq,
          limit: runtime.conv.syncMaxPerConv
        });
      } catch {
        bucket.syncingAfterSeq = undefined;
      }
    },
    receiveMessage(conversationId: number, incoming: MessageDTO): void {
      const bucket = this.ensureBucket(conversationId);
      const previousMax = bucket.maxSeq;
      const senderKey = incoming.clientMsgId ? clientKey(incoming.senderId, incoming.clientMsgId) : "";
      const existed = bucket.byId.has(incoming.id) || (senderKey !== "" && bucket.byClient.has(senderKey));
      mergeServerMessage(bucket, incoming);
      const jumpAfter = incoming.seq > previousMax + 1 ? previousMax : undefined;
      this.refreshGapState(bucket, conversationId, jumpAfter);
      const conv = useConversationStore();
      const auth = useAuthStore();
      conv.applyMessage(conversationId, incoming, conv.activeId === conversationId, auth.userId, !existed);
    },
    handleFrame(frame: Frame): void {
      const data = dataOf(frame);
      switch (frame.cmd) {
        case Cmd.msgPush:
          this.handlePush(data);
          break;
        case Cmd.msgRecall:
          this.applyRecall(data);
          break;
        case Cmd.msgEdit:
          this.applyEdit(data);
          break;
        case Cmd.msgRead:
          this.applyRead(data);
          break;
        case Cmd.convUpdate:
          if (data.conversation && typeof data.conversation === "object") {
            useConversationStore().applyConversationUpdate(data.conversation as Record<string, unknown>);
          }
          break;
        case Cmd.presenceUpdate:
          useConversationStore().applyPresence(data);
          break;
        default:
          break;
      }
    },
    handlePush(data: Record<string, unknown>): void {
      const message = data.message;
      if (!message || typeof message !== "object") return;
      const dto = message as MessageDTO;
      if (typeof dto.id !== "number" || typeof dto.conversationId !== "number") return;
      this.receiveMessage(dto.conversationId, dto);
    },
    applyRecall(data: Record<string, unknown>): void {
      const conversationId = num(data.conversationId);
      const messageId = num(data.messageId);
      const bucket = this.buckets[conversationId];
      if (bucket) {
        const msg = bucket.byId.get(messageId);
        if (msg) msg.status = MSG_STATUS_RECALLED;
      }
      const conv = useConversationStore();
      const existing = conv.list.find((c) => c.id === conversationId);
      if (existing?.lastMessage && existing.lastMessage.id === messageId) {
        existing.lastMessage = { ...existing.lastMessage, status: MSG_STATUS_RECALLED };
      }
    },
    applyEdit(data: Record<string, unknown>): void {
      const message = data.message;
      if (!message || typeof message !== "object") return;
      const dto = message as MessageDTO;
      if (typeof dto.id !== "number" || typeof dto.conversationId !== "number") return;
      const bucket = this.ensureBucket(dto.conversationId);
      mergeServerMessage(bucket, dto);
      const conv = useConversationStore();
      const existing = conv.list.find((c) => c.id === dto.conversationId);
      if (existing?.lastMessage && existing.lastMessage.id === dto.id) {
        existing.lastMessage = { ...existing.lastMessage, ...dto };
      }
    },
    applyRead(data: Record<string, unknown>): void {
      const conversationId = num(data.conversationId);
      const userId = num(data.userId);
      const readSeq = num(data.readSeq);
      const bucket = this.buckets[conversationId];
      const auth = useAuthStore();
      if (userId === auth.userId) {
        if (bucket) bucket.readSeq = Math.max(bucket.readSeq, readSeq);
        useConversationStore().markReadLocal(conversationId);
        return;
      }
      if (!bucket) return;
      bucket.peerReadSeq = Math.max(bucket.peerReadSeq, readSeq);
    },
    async loadHistory(conversationId: number): Promise<void> {
      const bucket = this.ensureBucket(conversationId);
      const page = await conversationApi.listMessages(conversationId, undefined, runtime.conv.historyPageSize);
      for (const item of page.items) mergeServerMessage(bucket, item);
      bucket.loaded = true;
      bucket.hasMore = page.hasMore;
      bucket.nextCursor = typeof page.nextCursor === "number" ? page.nextCursor : undefined;
      this.refreshGapState(bucket, conversationId);
    },
    async loadMore(conversationId: number): Promise<void> {
      const bucket = this.ensureBucket(conversationId);
      if (!bucket.hasMore || bucket.loadingMore) return;
      bucket.loadingMore = true;
      try {
        const seqs = sortedSeqs(bucket);
        const beforeSeq = bucket.nextCursor ?? (seqs.length > 0 ? seqs[0] : undefined);
        const page = await conversationApi.listMessages(
          conversationId,
          beforeSeq,
          runtime.conv.historyPageSize
        );
        for (const item of page.items) mergeServerMessage(bucket, item);
        bucket.hasMore = page.hasMore;
        bucket.nextCursor = typeof page.nextCursor === "number" ? page.nextCursor : undefined;
        this.refreshGapState(bucket, conversationId);
      } finally {
        bucket.loadingMore = false;
      }
    },
    async resyncAll(): Promise<void> {
      const conv = useConversationStore();
      const ids = new Set<number>(conv.list.map((c) => c.id));
      for (const key of Object.keys(this.buckets)) ids.add(Number(key));
      const items: SyncItem[] = [];
      for (const id of ids) {
        const bucket = this.buckets[id];
        const convItem = conv.list.find((c) => c.id === id);
        items.push({
          conversationId: id,
          afterSeq: bucket?.maxSeq ?? convItem?.lastSeq ?? 0,
          limit: runtime.conv.syncMaxPerConv
        });
      }
      let pending = items;
      while (pending.length > 0) {
        const batch = pending.slice(0, runtime.conv.syncMaxConvs);
        const requested = new Map(batch.map((item) => [item.conversationId, item.afterSeq]));
        const resp = await conversationApi.sync(batch);
        pending = pending.slice(batch.length);
        for (const result of resp.items) {
          const bucket = this.ensureBucket(result.conversationId);
          for (const message of result.messages) mergeServerMessage(bucket, message);
          bucket.maxSeq = Math.max(bucket.maxSeq, result.lastSeq);
          this.refreshGapState(bucket, result.conversationId);
          conv.upsertConversation({
            id: result.conversationId,
            lastSeq: Math.max(
              bucket.maxSeq,
              conv.list.find((c) => c.id === result.conversationId)?.lastSeq ?? 0
            )
          });
          const afterSeq = requested.get(result.conversationId) ?? 0;
          // Guard against a misbehaving server that keeps hasMore without progress.
          if (result.hasMore && result.lastSeq > afterSeq) {
            pending.push({
              conversationId: result.conversationId,
              afterSeq: result.lastSeq,
              limit: runtime.conv.syncMaxPerConv
            });
          }
        }
      }
    },
    async sendText(conversationId: number, text: string, replyToId = 0): Promise<void> {
      if (text.length === 0) throw new Error(t("消息不能为空"));
      if (text.length > runtime.msg.textMaxLen) throw new Error(t("消息内容过长"));
      const auth = useAuthStore();
      const bucket = this.ensureBucket(conversationId);
      const clientMsgId = nextId();
      const local: LocalMessage = {
        id: this.nextLocalId,
        conversationId,
        seq: 0,
        senderId: auth.userId,
        msgType: MSG_TYPE_TEXT,
        content: { text },
        clientMsgId,
        replyToId: replyToId > 0 ? replyToId : 0,
        status: 0,
        createdAt: Date.now(),
        sending: true
      };
      this.nextLocalId -= 1;
      bucket.byClient.set(clientKey(auth.userId, clientMsgId), local);
      await this.dispatchSend(bucket, local);
    },
    enqueueMedia(conversationId: number, input: SendMediaInput): string {
      const localError = validateLocalFile(input.file);
      if (localError) throw new Error(localError);
      const auth = useAuthStore();
      const bucket = this.ensureBucket(conversationId);
      const clientMsgId = nextId();
      const senderKey = clientKey(auth.userId, clientMsgId);
      const local: LocalMessage = {
        id: this.nextLocalId,
        conversationId,
        seq: 0,
        senderId: auth.userId,
        msgType: input.msgType,
        content: {},
        clientMsgId,
        replyToId: 0,
        status: 0,
        createdAt: Date.now(),
        sending: true,
        uploading: true,
        uploadProgress: 0,
        uploadName: input.filename
      };
      this.nextLocalId -= 1;
      bucket.byClient.set(senderKey, local);
      uploadInputs.set(senderKey, input);
      return clientMsgId;
    },
    async processMedia(conversationId: number, clientMsgId: string): Promise<void> {
      const auth = useAuthStore();
      const bucket = this.buckets[conversationId];
      const senderKey = clientKey(auth.userId, clientMsgId);
      const local = bucket?.byClient.get(senderKey);
      const input = uploadInputs.get(senderKey);
      if (!bucket || !local || !input) return;
      if (uploadAborts.has(senderKey)) return;
      const abort = new AbortController();
      uploadAborts.set(senderKey, abort);
      local.uploading = true;
      local.sending = true;
      local.failed = false;
      local.uploadError = "";
      local.uploadProgress = 0;
      try {
        let posterFileId: number | undefined;
        if (input.msgType === MSG_TYPE_VIDEO && input.poster && input.poster.size > 0) {
          try {
            const posterResult = await uploadMedia({
              file: input.poster,
              filename: input.posterFilename ?? "poster.jpg",
              category: FILE_CATEGORY_IMAGE,
              signal: abort.signal
            });
            posterFileId = posterResult.fileId;
          } catch (err) {
            if (isUploadCancelled(err) || abort.signal.aborted) throw new UploadCancelledError();
            // Poster is optional: keep sending the video without it.
          }
        }
        const result = await uploadMedia({
          file: input.file,
          filename: input.filename,
          category: input.category,
          signal: abort.signal,
          onProgress: (percent) => {
            const tracked = bucket.byClient.get(senderKey);
            if (tracked) tracked.uploadProgress = percent;
          }
        });
        if (abort.signal.aborted) throw new UploadCancelledError();
        const tracked = bucket.byClient.get(senderKey);
        if (!tracked) return;
        tracked.uploading = false;
        tracked.uploadProgress = 100;
        tracked.uploadError = "";
        tracked.content = buildDisplayContent(result, input.msgType, input, posterFileId);
        uploadAborts.delete(senderKey);
        uploadInputs.delete(senderKey);
        await this.dispatchSend(bucket, tracked);
      } catch (err) {
        if (uploadAborts.get(senderKey) === abort) uploadAborts.delete(senderKey);
        if (isUploadCancelled(err) || abort.signal.aborted) return;
        const tracked = bucket.byClient.get(senderKey);
        if (!tracked) return;
        // Keep the optimistic bubble with its filename so the user can retry the upload.
        tracked.uploading = false;
        tracked.sending = false;
        tracked.failed = true;
        tracked.uploadError = err instanceof Error && err.message ? err.message : t("上传失败，请重试");
      }
    },
    /** Optimistic upload + send used by voice and callers that do not pre-enqueue. */
    async sendMedia(conversationId: number, input: SendMediaInput): Promise<void> {
      const clientMsgId = this.enqueueMedia(conversationId, input);
      await this.processMedia(conversationId, clientMsgId);
    },
    cancelUpload(conversationId: number, clientMsgId: string): void {
      const auth = useAuthStore();
      const bucket = this.buckets[conversationId];
      const senderKey = clientKey(auth.userId, clientMsgId);
      const abort = uploadAborts.get(senderKey);
      abort?.abort();
      dropUploadTask(senderKey);
      if (!bucket) return;
      const local = bucket.byClient.get(senderKey);
      revokePreview(local);
      bucket.byClient.delete(senderKey);
    },
    async dispatchSend(bucket: MessageBucket, local: LocalMessage): Promise<void> {
      const content =
        local.msgType === MSG_TYPE_TEXT
          ? local.content
          : buildSendContent(local.msgType as SendMediaInput["msgType"], (local.content ?? {}) as Record<string, unknown>);
      const payload = {
        clientMsgId: local.clientMsgId,
        conversationId: local.conversationId,
        msgType: local.msgType,
        content,
        replyToId: local.replyToId ?? 0
      };
      try {
        const frame = await getRealtimeClient().request(Cmd.msgSend, payload);
        this.applyAck(bucket, local.senderId, local.clientMsgId ?? "", dataOf(frame));
        return;
      } catch {
        // Fall through to REST degradation with the same clientMsgId (R-04).
      }
      try {
        const message = await conversationApi.sendMessage(local.conversationId, {
          clientMsgId: local.clientMsgId ?? "",
          msgType: local.msgType,
          content,
          replyToId: local.replyToId ?? 0
        });
        this.receiveMessage(local.conversationId, message);
      } catch {
        local.sending = false;
        local.failed = true;
      }
    },
    applyAck(bucket: MessageBucket, senderId: number, clientMsgId: string, data: Record<string, unknown>): void {
      const local = bucket.byClient.get(clientKey(senderId, clientMsgId));
      if (!local) return;
      const previousMax = bucket.maxSeq;
      local.id = num(data.messageId);
      local.seq = num(data.seq);
      local.createdAt = num(data.createdAt, local.createdAt);
      local.sending = false;
      local.failed = false;
      if (local.id > 0) bucket.byId.set(local.id, local);
      bucket.maxSeq = Math.max(bucket.maxSeq, local.seq);
      const jumpAfter = local.seq > previousMax + 1 ? previousMax : undefined;
      this.refreshGapState(bucket, local.conversationId, jumpAfter);
      const conv = useConversationStore();
      const auth = useAuthStore();
      conv.applyMessage(local.conversationId, local, conv.activeId === local.conversationId, auth.userId);
    },
    async retryMessage(conversationId: number, clientMsgId: string): Promise<void> {
      const auth = useAuthStore();
      const bucket = this.buckets[conversationId];
      const senderKey = clientKey(auth.userId, clientMsgId);
      const local = bucket?.byClient.get(senderKey);
      if (!bucket || !local || !local.failed) return;
      if (uploadInputs.has(senderKey)) {
        await this.processMedia(conversationId, clientMsgId);
        return;
      }
      local.failed = false;
      local.sending = true;
      await this.dispatchSend(bucket, local);
    },
    async recall(conversationId: number, messageId: number): Promise<void> {
      try {
        await getRealtimeClient().request(Cmd.msgRecall, { messageId });
      } catch (err) {
        // 业务拒绝（如超过 24 小时不可撤回）直接回传给界面，不再降级重试 REST。
        if (err instanceof RealtimeRequestError) throw err;
        await conversationApi.recall(messageId);
      }
      this.applyRecall({ conversationId, messageId, operatorId: useAuthStore().userId });
    },
    async editText(conversationId: number, messageId: number, text: string): Promise<void> {
      if (!text.trim()) throw new Error(t("消息不能为空"));
      if (text.length > runtime.msg.textMaxLen) throw new Error(t("消息内容过长"));
      let updated: MessageDTO | undefined;
      try {
        const frame = await getRealtimeClient().request(Cmd.msgEdit, { messageId, content: { text } });
        const message = dataOf(frame).message;
        if (message && typeof message === "object") updated = message as MessageDTO;
      } catch (err) {
        // 业务拒绝（如超过 24 小时不可编辑）直接回传界面，不再降级重试 REST。
        if (err instanceof RealtimeRequestError) throw err;
        updated = await conversationApi.editMessage(messageId, { text });
      }
      if (updated && typeof updated.id === "number" && typeof updated.conversationId === "number") {
        this.applyEdit({ message: updated });
      }
    },
    async forwardMessage(sourceMessageId: number, targetConversationId: number): Promise<void> {
      if (sourceMessageId <= 0) throw new Error(t("消息无效"));
      if (targetConversationId <= 0) throw new Error(t("请选择转发目标"));
      const message = await conversationApi.forwardMessage(sourceMessageId, {
        conversationId: targetConversationId,
        clientMsgId: nextId()
      });
      this.receiveMessage(targetConversationId, message);
    },
    async markRead(conversationId: number): Promise<void> {
      const bucket = this.ensureBucket(conversationId);
      const seq = bucket.maxSeq;
      if (seq <= bucket.readSeq) return;
      bucket.readSeq = seq;
      useConversationStore().markReadLocal(conversationId);
      try {
        await conversationApi.markRead(conversationId, seq);
      } catch {
        // Read receipts are best-effort; local state already reflects the read position.
      }
    },
    reset(): void {
      for (const abort of uploadAborts.values()) abort.abort();
      uploadAborts.clear();
      uploadInputs.clear();
      this.buckets = {};
    }
  }
});
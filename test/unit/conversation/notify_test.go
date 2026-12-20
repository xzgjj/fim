package conversation_test

import (
	"sync/atomic"
	"testing"

	"fim/app/conversation/rpc/logic"
	convpb "fim/app/conversation/rpc/pb"
	"fim/pkg/errno"
)

func TestSendMessagePrechecksBeforeTxAndNotifiesOnCreate(t *testing.T) {
	var notified atomic.Int32
	svc, st, _, clock := newService(t, func(o *logic.Options) {
		o.NotifyOutbox = func() { notified.Add(1) }
	})
	seedSingle(st, 10, 1, 2, 0, clock.Now())

	valid := &convpb.SendMessageReq{ConversationID: 10, SenderID: 1, ClientMsgID: "pre-1", MsgType: 1, Content: textContent("hi")}

	// Read-only validation failures must not open a transaction or wake the relay.
	badContent := *valid
	badContent.Content = textContent("")
	_, err := svc.SendMessage(ctx, &badContent)
	wantCode(t, err, errno.InvalidParam)

	badReply := *valid
	badReply.ClientMsgID = "pre-reply"
	badReply.ReplyToID = 9999
	_, err = svc.SendMessage(ctx, &badReply)
	wantCode(t, err, errno.MessageNotFound)

	nonMember := *valid
	nonMember.SenderID = 3
	nonMember.ClientMsgID = "pre-member"
	_, err = svc.SendMessage(ctx, &nonMember)
	wantCode(t, err, errno.NotConversationMember)

	noConv := *valid
	noConv.ConversationID = 99
	_, err = svc.SendMessage(ctx, &noConv)
	wantCode(t, err, errno.ConversationNotFound)

	require(t, st.txCount.Load() == 0 && notified.Load() == 0, "precheck failures opened tx=%d notified=%d", st.txCount.Load(), notified.Load())

	resp, err := svc.SendMessage(ctx, valid)
	noErr(t, err, "send")
	require(t, resp.Seq == 1 && st.txCount.Load() == 1 && notified.Load() == 1, "send tx=%d notified=%d", st.txCount.Load(), notified.Load())

	// Idempotent replay returns before the transaction and does not re-notify.
	dup, err := svc.SendMessage(ctx, valid)
	noErr(t, err, "replay")
	require(t, dup.MessageID == resp.MessageID && st.txCount.Load() == 1 && notified.Load() == 1, "replay tx=%d notified=%d", st.txCount.Load(), notified.Load())
}

func TestOutboxNotifyAfterCommittedWrites(t *testing.T) {
	var notified atomic.Int32
	svc, st, _, clock := newService(t, func(o *logic.Options) {
		o.NotifyOutbox = func() { notified.Add(1) }
	})
	seedSingle(st, 10, 1, 2, 0, clock.Now())

	sent, err := svc.SendMessage(ctx, &convpb.SendMessageReq{ConversationID: 10, SenderID: 1, ClientMsgID: "n-1", MsgType: 1, Content: textContent("hello")})
	noErr(t, err, "send")
	require(t, notified.Load() == 1, "send notify=%d", notified.Load())

	_, err = svc.EditMessage(ctx, &convpb.EditMessageReq{UserID: 1, MessageID: sent.MessageID, Content: textContent("edited")})
	noErr(t, err, "edit")
	require(t, notified.Load() == 2, "edit notify=%d", notified.Load())

	_, err = svc.MarkRead(ctx, &convpb.MarkReadReq{UserID: 1, ConversationID: 10, ReadSeq: 1})
	noErr(t, err, "mark read")
	require(t, notified.Load() == 3, "read notify=%d", notified.Load())

	_, err = svc.PinConversation(ctx, &convpb.PinConversationReq{UserID: 1, ConversationID: 10, Pinned: true})
	noErr(t, err, "pin")
	require(t, notified.Load() == 4, "pin notify=%d", notified.Load())

	_, err = svc.RecallMessage(ctx, &convpb.RecallMessageReq{UserID: 1, MessageID: sent.MessageID})
	noErr(t, err, "recall")
	require(t, notified.Load() == 5, "recall notify=%d", notified.Load())

	_, err = svc.DeleteConversation(ctx, &convpb.DeleteConversationReq{UserID: 1, ConversationID: 10})
	noErr(t, err, "delete")
	require(t, notified.Load() == 6, "delete notify=%d", notified.Load())

	// Failed writes must not wake the relay.
	_, err = svc.MarkRead(ctx, &convpb.MarkReadReq{UserID: 3, ConversationID: 10, ReadSeq: 1})
	wantCode(t, err, errno.NotConversationMember)
	require(t, notified.Load() == 6, "failed write notified=%d", notified.Load())
}

func TestCallRecordNotifiesOnlyOnCreate(t *testing.T) {
	var notified atomic.Int32
	svc, st, _, _ := newService(t, func(o *logic.Options) {
		o.NotifyOutbox = func() { notified.Add(1) }
	})
	req := &convpb.AppendCallRecordReq{CallerID: 1, CalleeID: 2, CallID: "call-notify", Media: "audio", Duration: 5, Status: 1}
	resp, err := svc.AppendCallRecord(ctx, req)
	noErr(t, err, "append")
	require(t, resp.MessageID != 0 && notified.Load() == 1, "append notified=%d", notified.Load())

	again, err := svc.AppendCallRecord(ctx, req)
	noErr(t, err, "duplicate append")
	require(t, again.MessageID == resp.MessageID && notified.Load() == 1, "duplicate append notified=%d", notified.Load())
	require(t, st.txCount.Load() >= 1, "append did not use store")
}

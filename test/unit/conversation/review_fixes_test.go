package conversation_test

import (
	"testing"

	"fim/app/conversation/rpc/model"
	convpb "fim/app/conversation/rpc/pb"
	"fim/pkg/errno"
)

func TestSendMessageAckCarriesDTOAndDuplicateReplay(t *testing.T) {
	svc, st, _, clock := newService(t, nil)
	seedSingle(st, 10, 1, 2, 0, clock.Now())
	req := &convpb.SendMessageReq{ConversationID: 10, SenderID: 1, ClientMsgID: "ack-dto", MsgType: 1, Content: textContent("hi")}
	resp, err := svc.SendMessage(ctx, req)
	require(t, err == nil && resp.Message != nil && resp.Message.ID == resp.MessageID,
		"ack should carry message dto: %+v err=%v", resp, err)
	dup, err := svc.SendMessage(ctx, req)
	require(t, err == nil && dup.Message != nil && dup.Message.ID == resp.MessageID && dup.Seq == resp.Seq,
		"duplicate replay should carry dto: %+v err=%v", dup, err)
}

func TestSendRejectedWhenConversationDissolved(t *testing.T) {
	svc, st, _, clock := newService(t, nil)
	seedSingle(st, 10, 1, 2, 0, clock.Now())
	st.convs[10].Status = 1
	_, err := svc.SendMessage(ctx, &convpb.SendMessageReq{
		ConversationID: 10, SenderID: 1, ClientMsgID: "dissolved", MsgType: 1, Content: textContent("hi"),
	})
	wantCode(t, err, errno.ConversationNotFound)
	if _, err := svc.MarkRead(ctx, &convpb.MarkReadReq{UserID: 1, ConversationID: 10, ReadSeq: 1}); err == nil {
		t.Fatal("mark read should reject dissolved conversation")
	}
}

func TestPinIdempotentSkipsDuplicateEvent(t *testing.T) {
	svc, st, _, clock := newService(t, nil)
	seedSingle(st, 10, 1, 2, 0, clock.Now())
	first, err := svc.PinConversation(ctx, &convpb.PinConversationReq{UserID: 1, ConversationID: 10, Pinned: true})
	require(t, err == nil && first.Pinned, "first pin: %+v err=%v", first, err)
	events := len(st.events)
	second, err := svc.PinConversation(ctx, &convpb.PinConversationReq{UserID: 1, ConversationID: 10, Pinned: true})
	require(t, err == nil && second.PinnedAt == first.PinnedAt, "second pin keeps pinnedAt: %+v err=%v", second, err)
	require(t, len(st.events) == events, "no-op pin must not enqueue event, got %d want %d", len(st.events), events)
}

func TestSyncSkipsOnlyFailedConversation(t *testing.T) {
	svc, st, _, clock := newService(t, nil)
	seedSingle(st, 10, 1, 2, 0, clock.Now())
	seedSingle(st, 11, 3, 4, 0, clock.Now())
	res, err := svc.SyncMessages(ctx, &convpb.SyncMessagesReq{UserID: 1, Items: []convpb.SyncItem{
		{ConversationID: 10}, {ConversationID: 11},
	}})
	require(t, err == nil && len(res.Results) == 1 && res.Results[0].ConversationID == 10,
		"sync should return only authorized conversation: %+v err=%v", res, err)
	_ = model.TypeSingle
}

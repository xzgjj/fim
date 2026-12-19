package conversation_test

import (
	"errors"
	"testing"
	"time"

	"fim/app/conversation/rpc/logic"
	"fim/app/conversation/rpc/model"
	convpb "fim/app/conversation/rpc/pb"
	"fim/pkg/errno"
)

func sendForEdit(t *testing.T, svc *logic.Service, clientMsgID, text string) *convpb.SendMessageResp {
	t.Helper()
	resp, err := svc.SendMessage(ctx, &convpb.SendMessageReq{
		ConversationID: 10, SenderID: 1, ClientMsgID: clientMsgID, MsgType: 1, Content: textContent(text),
	})
	noErr(t, err, "send "+clientMsgID)
	return resp
}

func TestEditMessageValidationAndOwnership(t *testing.T) {
	svc, st, _, clock := newService(t, nil)
	seedSingle(st, 10, 1, 2, 0, clock.Now())
	sent := sendForEdit(t, svc, "edit-invalid", "original")

	// Input validation paths.
	for _, req := range []*convpb.EditMessageReq{
		nil,
		{UserID: 0, MessageID: 1, Content: textContent("x")},
		{UserID: 1, MessageID: 0, Content: textContent("x")},
		{UserID: 1, MessageID: sent.MessageID, Content: []byte(`{}`)},
		{UserID: 1, MessageID: sent.MessageID, Content: []byte(`not-json`)},
		{UserID: 1, MessageID: sent.MessageID, Content: textContent("   ")},
		{UserID: 1, MessageID: sent.MessageID, Content: textContent("12345678901")},
	} {
		wantCode(t, editErr(svc, req), errno.InvalidParam)
	}

	// Missing message and non-owner are rejected.
	wantCode(t, editErr(svc, &convpb.EditMessageReq{UserID: 1, MessageID: 9999, Content: textContent("x")}), errno.MessageNotFound)
	other := editErr(svc, &convpb.EditMessageReq{UserID: 2, MessageID: sent.MessageID, Content: textContent("x")})
	wantCode(t, other, errno.EditNotAllowed)
	require(t, errno.FromError(other).Msg == "仅本人消息可编辑", "unexpected non-owner message: %q", errno.FromError(other).Msg)
}

func TestEditMessageSuccessAndValidation(t *testing.T) {
	svc, st, _, clock := newService(t, nil)
	seedSingle(st, 10, 1, 2, 0, clock.Now())
	sent := sendForEdit(t, svc, "edit-ok", "original")
	seqBefore := st.convs[10].LastSeq

	// Successful edit within window: same seq, normalized text, edited_at, and event payload.
	resp, err := svc.EditMessage(ctx, &convpb.EditMessageReq{UserID: 1, MessageID: sent.MessageID, Content: textContent("updated")})
	noErr(t, err, "edit")
	require(t, resp.MessageID == sent.MessageID && resp.ConversationID == 10 && resp.OperatorID == 1 && resp.EditedAt != 0, "unexpected edit resp %+v", resp)
	require(t, resp.Message != nil && resp.Message.ID == sent.MessageID && resp.Message.Seq == sent.Seq && resp.Message.EditedAt == resp.EditedAt, "unexpected edit DTO %+v", resp.Message)
	require(t, string(resp.Message.Content) == `{"text":"updated"}`, "content=%s", string(resp.Message.Content))

	stored, err := st.GetMessage(ctx, uint64(sent.MessageID))
	noErr(t, err, "get edited message")
	require(t, string(stored.Content) == `{"text":"updated"}` && stored.EditedAt != nil && stored.Status == model.MessageNormal, "stored=%+v", stored)
	require(t, st.convs[10].LastSeq == seqBefore && st.convs[10].LastMessageID == uint64(sent.MessageID), "edit must not change conversation tail: %+v", st.convs[10])

	require(t, len(st.events) == 2 && st.events[1].EventType == "message.edited" && st.events[1].Topic == logic.TopicIMEvent, "edit event missing: %+v", st.events)
	payload, ok := st.events[1].Payload.(logic.EditEventPayload)
	require(t, ok, "event payload type %T", st.events[1].Payload)
	require(t, payload.MessageID == sent.MessageID && payload.OperatorID == 1 && payload.EditedAt == resp.EditedAt, "payload=%+v", payload)
	require(t, payload.Message.EditedAt == resp.EditedAt && payload.Conversation.LastMessageID == sent.MessageID, "payload=%+v", payload)
}

func TestEditMessageRejectsRecalledAndNonText(t *testing.T) {
	svc, st, _, clock := newService(t, nil)
	seedSingle(st, 10, 1, 2, 0, clock.Now())

	// Recalled and non-text messages cannot be edited.
	recalled := sendForEdit(t, svc, "edit-recalled", "recall-me")
	noErr(t, recallErr2(svc, 1, recalled.MessageID), "recall")
	recalledErr := editErr(svc, &convpb.EditMessageReq{UserID: 1, MessageID: recalled.MessageID, Content: textContent("x")})
	wantCode(t, recalledErr, errno.EditNotAllowed)
	require(t, errno.FromError(recalledErr).Msg == "已撤回消息不可编辑", "unexpected recalled message: %q", errno.FromError(recalledErr).Msg)

	nonText := sendForEdit(t, svc, "edit-file", "make-file")
	st.msgs[uint64(nonText.MessageID)].MsgType = model.MsgTypeFile
	nonTextErr := editErr(svc, &convpb.EditMessageReq{UserID: 1, MessageID: nonText.MessageID, Content: textContent("x")})
	wantCode(t, nonTextErr, errno.EditNotAllowed)
	require(t, errno.FromError(nonTextErr).Msg == "仅文本消息可编辑", "unexpected non-text message: %q", errno.FromError(nonTextErr).Msg)
}

func TestEditMessageWindowIs24Hours(t *testing.T) {
	svc, st, _, clock := newService(t, func(o *logic.Options) {
		o.Limits.EditWindow = 24 * time.Hour
	})
	seedSingle(st, 10, 1, 2, 0, clock.Now())
	first := sendForEdit(t, svc, "edit-24-in", "within")
	clock.t = clock.t.Add(24 * time.Hour)
	if _, err := svc.EditMessage(ctx, &convpb.EditMessageReq{UserID: 1, MessageID: first.MessageID, Content: textContent("boundary")}); err != nil {
		t.Fatalf("edit exactly at 24h should succeed: %v", err)
	}

	second := sendForEdit(t, svc, "edit-24-out", "expired")
	clock.t = clock.t.Add(24*time.Hour + time.Millisecond)
	expired := editErr(svc, &convpb.EditMessageReq{UserID: 1, MessageID: second.MessageID, Content: textContent("too-late")})
	wantCode(t, expired, errno.EditExpired)
	require(t, errno.FromError(expired).Msg == "超过24小时不可编辑", "expired message=%q", errno.FromError(expired).Msg)
	stored, _ := st.GetMessage(ctx, uint64(second.MessageID))
	require(t, string(stored.Content) == `{"text":"expired"}` && stored.EditedAt == nil, "expired edit must not persist: %+v", stored)
}

func TestEditMessageStoreFailuresAndDissolvedConversation(t *testing.T) {
	st := newMemStore()
	cache := newFakeCache()
	clock := &testClock{t: time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)}
	ids := &fakeIDs{next: 2000}
	hook := &hookStore{memStore: st}
	svc, err := logic.New(logic.Options{
		Store: hook, Cache: cache, IDs: ids.Next, Now: clock.Now, Limits: baseLimits(), Producer: "conversation",
	})
	noErr(t, err, "new service")
	seedSingle(st, 10, 1, 2, 0, clock.Now())
	sent := sendForEdit(t, svc, "edit-fail", "before")

	hook.hook = func(op string) error {
		if op == "MarkMessageEdited" {
			return errors.New("db down")
		}
		return nil
	}
	wantCode(t, editErr(svc, &convpb.EditMessageReq{UserID: 1, MessageID: sent.MessageID, Content: textContent("boom")}), errno.InternalError)
	stored, _ := st.GetMessage(ctx, uint64(sent.MessageID))
	require(t, string(stored.Content) == `{"text":"before"}` && stored.EditedAt == nil, "failed transaction must roll back: %+v", stored)

	hook.hook = nil
	st.convs[10].Status = model.ConversationDissolved
	wantCode(t, editErr(svc, &convpb.EditMessageReq{UserID: 1, MessageID: sent.MessageID, Content: textContent("dissolved")}), errno.ConversationNotFound)
}

func editErr(svc *logic.Service, req *convpb.EditMessageReq) error {
	_, err := svc.EditMessage(ctx, req)
	return err
}

func recallErr2(svc *logic.Service, uid, mid int64) error {
	_, err := svc.RecallMessage(ctx, &convpb.RecallMessageReq{UserID: uid, MessageID: mid})
	return err
}

//go:build integration

package conversation_integration_test

import (
	"context"
	"encoding/json"
	"testing"

	convpb "fim/app/conversation/rpc/pb"
)

func jsonBody(t *testing.T, v any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(v)
	mustNoErr(t, err, "marshal")
	return raw
}

func TestIntegrationRichMediaFileAccessAndCallRecord(t *testing.T) {
	fx := newServiceFixture(t, nil)
	ctx := context.Background()
	convID := createSingle(t, fx.svc, 1, 2)

	_, err := fx.svc.SendMessage(ctx, &convpb.SendMessageReq{
		ConversationID: convID, SenderID: 1, ClientMsgID: "img-1", MsgType: 2,
		Content: jsonBody(t, map[string]any{"fileId": 77, "name": "a.png", "size": 10, "mime": "image/png", "width": 100, "height": 80}),
	})
	mustNoErr(t, err, "send image")
	_, err = fx.svc.SendMessage(ctx, &convpb.SendMessageReq{
		ConversationID: convID, SenderID: 2, ClientMsgID: "vid-1", MsgType: 5,
		Content: jsonBody(t, map[string]any{"fileId": 78, "name": "v.mp4", "size": 20, "mime": "video/mp4", "duration": 5, "posterFileId": 79}),
	})
	mustNoErr(t, err, "send video")
	_, err = fx.svc.SendMessage(ctx, &convpb.SendMessageReq{
		ConversationID: convID, SenderID: 1, ClientMsgID: "voice-1", MsgType: 4,
		Content: jsonBody(t, map[string]any{"fileId": 80, "name": "v.webm", "size": 5, "mime": "audio/webm", "duration": 3}),
	})
	mustNoErr(t, err, "send voice")

	// msgType 8 is rejected on the public send path but allowed via AppendCallRecord.
	_, err = fx.svc.SendMessage(ctx, &convpb.SendMessageReq{
		ConversationID: convID, SenderID: 1, ClientMsgID: "call-direct", MsgType: 8,
		Content: jsonBody(t, map[string]any{"callId": "c-direct", "media": "audio", "duration": 1, "status": 1}),
	})
	mustCode(t, err, 10001)

	for _, uid := range []int64{1, 2} {
		for _, fileID := range []int64{77, 78, 79, 80} {
			resp, aerr := fx.svc.CanAccessFile(ctx, &convpb.CanAccessFileReq{UserID: uid, FileID: fileID})
			mustTrue(t, aerr == nil && resp.Allowed, "user %d file %d access: %+v %v", uid, fileID, resp, aerr)
		}
	}
	resp, err := fx.svc.CanAccessFile(ctx, &convpb.CanAccessFileReq{UserID: 3, FileID: 77})
	mustTrue(t, err == nil && !resp.Allowed, "outsider must be denied: %+v %v", resp, err)
	for _, fileID := range []int64{77, 78, 79, 80} {
		ref, rerr := fx.svc.IsFileReferenced(ctx, &convpb.IsFileReferencedReq{FileID: fileID})
		mustTrue(t, rerr == nil && ref.Referenced, "file %d referenced: %+v %v", fileID, ref, rerr)
	}
	ref, err := fx.svc.IsFileReferenced(ctx, &convpb.IsFileReferencedReq{FileID: 999})
	mustTrue(t, err == nil && !ref.Referenced, "unknown not referenced: %+v %v", ref, err)

	req := &convpb.AppendCallRecordReq{CallerID: 1, CalleeID: 2, CallID: "call-int-1", Media: "video", Duration: 42, Status: 1}
	rec1, err := fx.svc.AppendCallRecord(ctx, req)
	mustNoErr(t, err, "append call record")
	rec2, err := fx.svc.AppendCallRecord(ctx, req)
	mustNoErr(t, err, "append duplicate call record")
	mustTrue(t, rec1.MessageID != 0 && rec1.MessageID == rec2.MessageID && rec1.Seq == rec2.Seq, "duplicate close: %+v vs %+v", rec1, rec2)
	msg, err := fx.store.FindByClientMsgID(ctx, uint64(rec1.ConversationID), 1, "call:call-int-1")
	mustNoErr(t, err, "find call record")
	mustTrue(t, msg.MsgType == 8 && msg.ConversationID == uint64(rec1.ConversationID), "stored call record: %+v", msg)
	var content map[string]any
	mustNoErr(t, json.Unmarshal(msg.Content, &content), "decode call content")
	mustTrue(t, content["callId"] == "call-int-1" && content["duration"].(float64) == 42, "content: %s", msg.Content)
}

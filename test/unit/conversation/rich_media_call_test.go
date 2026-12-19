package conversation_test

import (
	"context"
	"encoding/json"
	"testing"

	"fim/app/conversation/rpc/logic"
	"fim/app/conversation/rpc/model"
	convpb "fim/app/conversation/rpc/pb"
	"fim/pkg/errno"
)

func ckTrue(t *testing.T, ok bool, what string, args ...any) {
	t.Helper()
	if !ok {
		t.Fatalf(what, args...)
	}
}

func ckCode(t *testing.T, err error, want errno.Code, what string) {
	t.Helper()
	if code := errno.CodeOf(err); code != want {
		t.Fatalf("%s: code=%d want=%d err=%v", what, code, want, err)
	}
}

func richJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}

func TestSendRichMediaMessagesAndValidation(t *testing.T) {
	svc, st, _, clock := newService(t, nil)
	seedSingle(st, 20, 1, 2, 0, clock.Now())

	valid := []struct {
		name    string
		msgType int32
		content map[string]any
	}{
		{"image", 2, map[string]any{"fileId": 11, "name": "a.png", "size": 10, "mime": "image/png", "width": 100, "height": 80}},
		{"file", 3, map[string]any{"fileId": 12, "name": "a.pdf", "size": 20, "mime": "application/pdf"}},
		{"voice", 4, map[string]any{"fileId": 13, "name": "v.webm", "size": 30, "mime": "audio/webm", "duration": 5}},
		{"video", 5, map[string]any{"fileId": 14, "name": "v.mp4", "size": 40, "mime": "video/mp4", "duration": 9, "width": 640, "height": 480, "posterFileId": 15}},
	}
	for i, tc := range valid {
		resp, err := svc.SendMessage(ctx, &convpb.SendMessageReq{
			ConversationID: 20, SenderID: 1, ClientMsgID: "rich-" + tc.name,
			MsgType: tc.msgType, Content: richJSON(t, tc.content),
		})
		noErr(t, err, tc.name)
		ckTrue(t, resp.Message != nil, "%s message nil", tc.name)
		ckTrue(t, resp.Seq == int64(i+1) && resp.Message.MsgType == tc.msgType, "%s resp: %+v", tc.name, resp)
	}
	checkBadRichMessages(t, svc)
}

func checkBadRichMessages(t *testing.T, svc *logic.Service) {
	bad := []struct {
		name    string
		msgType int32
		content json.RawMessage
	}{
		{"msgType6", 6, richJSON(t, map[string]any{"text": "x"})},
		{"msgType7", 7, richJSON(t, map[string]any{"text": "x"})},
		{"msgType8", 8, richJSON(t, map[string]any{"callId": "c1", "media": "audio", "duration": 1, "status": 1})},
		{"msgType9", 9, richJSON(t, map[string]any{})},
		{"badJSON", 2, json.RawMessage("{")},
		{"unknownField", 2, richJSON(t, map[string]any{"fileId": 11, "name": "a.png", "size": 1, "mime": "image/png", "evil": true})},
		{"missingFileID", 2, richJSON(t, map[string]any{"name": "a.png", "size": 1, "mime": "image/png"})},
		{"imageDuration", 2, richJSON(t, map[string]any{"fileId": 11, "name": "a.png", "size": 1, "mime": "image/png", "duration": 3})},
		{"fileExtras", 3, richJSON(t, map[string]any{"fileId": 11, "name": "a.png", "size": 1, "mime": "image/png", "width": 10})},
		{"voiceNoDuration", 4, richJSON(t, map[string]any{"fileId": 11, "name": "a.webm", "size": 1, "mime": "audio/webm"})},
		{"voiceWidth", 4, richJSON(t, map[string]any{"fileId": 11, "name": "a.webm", "size": 1, "mime": "audio/webm", "duration": 2, "width": 1})},
		{"negativeSize", 2, richJSON(t, map[string]any{"fileId": 11, "name": "a.png", "size": -1, "mime": "image/png"})},
		{"longName", 2, richJSON(t, map[string]any{"fileId": 11, "name": string(make([]byte, 260)), "size": 1, "mime": "image/png"})},
		{"emptyName", 2, richJSON(t, map[string]any{"fileId": 11, "name": " ", "size": 1, "mime": "image/png"})},
		{"emptyMime", 2, richJSON(t, map[string]any{"fileId": 11, "name": "a.png", "size": 1, "mime": ""})},
	}
	for _, tc := range bad {
		_, err := svc.SendMessage(ctx, &convpb.SendMessageReq{
			ConversationID: 20, SenderID: 1, ClientMsgID: "bad-" + tc.name,
			MsgType: tc.msgType, Content: tc.content,
		})
		ckCode(t, err, errno.InvalidParam, tc.name)
	}
}

func TestAppendCallRecordIdempotent(t *testing.T) {
	svc, st, cache, _ := newService(t, nil)
	req := &convpb.AppendCallRecordReq{CallerID: 1, CalleeID: 2, CallID: "call-abc", Media: "video", Duration: 12, Status: 1}
	resp, err := svc.AppendCallRecord(ctx, req)
	noErr(t, err, "append call record")
	ckTrue(t, resp.MessageID != 0 && resp.Seq == 1 && resp.ConversationID != 0, "resp: %+v", resp)
	msg, err := st.FindByClientMsgID(ctx, uint64(resp.ConversationID), 1, "call:call-abc")
	noErr(t, err, "find call record")
	ckTrue(t, msg != nil && msg.MsgType == model.MsgTypeCallRecord, "stored: %+v", msg)
	var content map[string]any
	err = json.Unmarshal(msg.Content, &content)
	ckTrue(t, err == nil && content["callId"] == "call-abc" && content["duration"].(float64) == 12 && content["status"].(float64) == 1, "content: %s", msg.Content)
	again, err := svc.AppendCallRecord(ctx, req)
	noErr(t, err, "duplicate append")
	ckTrue(t, again.MessageID == resp.MessageID && again.Seq == resp.Seq, "duplicate result: %+v", again)
	total := 0
	for _, m := range st.msgs {
		total += boolInt(m.ConversationID == msg.ConversationID)
	}
	ckTrue(t, total == 1, "want 1 message, got %d", total)
	ckTrue(t, len(cache.deleted) > 0, "expected cache invalidation")
}

func boolInt(ok bool) int {
	if ok {
		return 1
	}
	return 0
}

func TestAppendCallRecordValidation(t *testing.T) {
	svc, _, _, _ := newService(t, nil)
	badReqs := []*convpb.AppendCallRecordReq{
		nil,
		{CallerID: 0, CalleeID: 2, CallID: "c", Media: "audio", Duration: 1, Status: 1},
		{CallerID: 1, CalleeID: 1, CallID: "c", Media: "audio", Duration: 1, Status: 1},
		{CallerID: 1, CalleeID: 2, CallID: "", Media: "audio", Duration: 1, Status: 1},
		{CallerID: 1, CalleeID: 2, CallID: "bad id!", Media: "audio", Duration: 1, Status: 1},
		{CallerID: 1, CalleeID: 2, CallID: string(make([]byte, 60)), Media: "audio", Duration: 1, Status: 1},
		{CallerID: 1, CalleeID: 2, CallID: "c", Media: "text", Duration: 1, Status: 1},
		{CallerID: 1, CalleeID: 2, CallID: "c", Media: "audio", Duration: -1, Status: 1},
		{CallerID: 1, CalleeID: 2, CallID: "c", Media: "audio", Duration: 1, Status: 0},
		{CallerID: 1, CalleeID: 2, CallID: "c", Media: "audio", Duration: 1, Status: 5},
	}
	for _, bad := range badReqs {
		_, err := svc.AppendCallRecord(ctx, bad)
		ckCode(t, err, errno.InvalidParam, "bad call record")
	}
}

func (h *hookStore) CanAccessFile(ctx context.Context, userID, fileID int64) (bool, error) {
	if err := h.fail("CanAccessFile"); err != nil {
		return false, err
	}
	return h.memStore.CanAccessFile(ctx, userID, fileID)
}

func (h *hookStore) IsFileReferenced(ctx context.Context, fileID int64) (bool, error) {
	if err := h.fail("IsFileReferenced"); err != nil {
		return false, err
	}
	return h.memStore.IsFileReferenced(ctx, fileID)
}

func newServiceWithHook(t *testing.T, st *memStore, hook func(string) error) (*logic.Service, *memStore, *fakeCache, *testClock) {
	t.Helper()
	return newService(t, func(o *logic.Options) {
		o.Store = &hookStore{memStore: st, hook: hook}
	})
}

func TestAppendCallRecordStoreErrors(t *testing.T) {
	base := newMemStore()
	svc, _, _, _ := newServiceWithHook(t, base, func(op string) error {
		if op == "CreateSingleConversation" {
			return errno.New(errno.InternalError, "boom")
		}
		return nil
	})
	_, err := svc.AppendCallRecord(ctx, &convpb.AppendCallRecordReq{CallerID: 1, CalleeID: 2, CallID: "c1", Media: "audio", Duration: 1, Status: 1})
	wantCode(t, err, errno.InternalError)

	base2 := newMemStore()
	svc2, _, _, _ := newServiceWithHook(t, base2, func(op string) error {
		if op == "InsertMessage" {
			return errno.New(errno.InternalError, "insert")
		}
		return nil
	})
	_, err = svc2.AppendCallRecord(ctx, &convpb.AppendCallRecordReq{CallerID: 1, CalleeID: 2, CallID: "c2", Media: "audio", Duration: 1, Status: 1})
	wantCode(t, err, errno.InternalError)
}

func seedRichFiles(t *testing.T, svc *logic.Service, st *memStore, clock *testClock) {
	t.Helper()
	seedSingle(st, 40, 1, 2, 0, clock.Now())
	_, err := svc.SendMessage(ctx, &convpb.SendMessageReq{
		ConversationID: 40, SenderID: 1, ClientMsgID: "img-1", MsgType: 2,
		Content: richJSON(t, map[string]any{"fileId": 77, "name": "a.png", "size": 1, "mime": "image/png"}),
	})
	noErr(t, err, "send image")
	_, err = svc.SendMessage(ctx, &convpb.SendMessageReq{
		ConversationID: 40, SenderID: 2, ClientMsgID: "vid-1", MsgType: 5,
		Content: richJSON(t, map[string]any{"fileId": 78, "name": "a.mp4", "size": 1, "mime": "video/mp4", "posterFileId": 79}),
	})
	noErr(t, err, "send video")
}

func TestCanAccessFileAndIsFileReferenced(t *testing.T) {
	svc, st, _, clock := newService(t, nil)
	seedRichFiles(t, svc, st, clock)
	for _, uid := range []int64{1, 2} {
		for _, fileID := range []int64{77, 79} {
			resp, err := svc.CanAccessFile(ctx, &convpb.CanAccessFileReq{UserID: uid, FileID: fileID})
			ckTrue(t, err == nil && resp.Allowed, "user %d file %d: %+v %v", uid, fileID, resp, err)
		}
	}
	checkAccessDenied(t, svc, st)
	checkReferences(t, svc)
	_, err := svc.CanAccessFile(ctx, nil)
	ckCode(t, err, errno.InvalidParam, "nil access req")
	_, err = svc.IsFileReferenced(ctx, &convpb.IsFileReferencedReq{FileID: 0})
	ckCode(t, err, errno.InvalidParam, "bad ref req")
}

func checkAccessDenied(t *testing.T, svc *logic.Service, st *memStore) {
	resp, err := svc.CanAccessFile(ctx, &convpb.CanAccessFileReq{UserID: 3, FileID: 77})
	ckTrue(t, err == nil && !resp.Allowed, "outsider denied")
	resp, err = svc.CanAccessFile(ctx, &convpb.CanAccessFileReq{UserID: 1, FileID: 999})
	ckTrue(t, err == nil && !resp.Allowed, "unknown file denied")
	st.members[memberKey2(40, 2)].Status = model.MemberLeft
	resp, _ = svc.CanAccessFile(ctx, &convpb.CanAccessFileReq{UserID: 2, FileID: 77})
	ckTrue(t, !resp.Allowed, "left member denied")
	st.members[memberKey2(40, 2)].Status = model.MemberActive
	st.convs[40].Status = model.ConversationDissolved
	resp, _ = svc.CanAccessFile(ctx, &convpb.CanAccessFileReq{UserID: 1, FileID: 77})
	ckTrue(t, !resp.Allowed, "dissolved denied")
	st.convs[40].Status = model.ConversationNormal
}

func checkReferences(t *testing.T, svc *logic.Service) {
	for _, id := range []int64{77, 78, 79} {
		resp, err := svc.IsFileReferenced(ctx, &convpb.IsFileReferencedReq{FileID: id})
		ckTrue(t, err == nil && resp.Referenced, "file %d referenced", id)
	}
	resp, err := svc.IsFileReferenced(ctx, &convpb.IsFileReferencedReq{FileID: 999})
	ckTrue(t, err == nil && !resp.Referenced, "unknown not referenced")
}

func TestFileRefStoreErrors(t *testing.T) {
	svc, _, _, _ := newServiceWithHook(t, newMemStore(), func(op string) error {
		if op == "CanAccessFile" || op == "IsFileReferenced" {
			return errno.New(errno.InternalError, "db")
		}
		return nil
	})
	_, err := svc.CanAccessFile(ctx, &convpb.CanAccessFileReq{UserID: 1, FileID: 2})
	ckCode(t, err, errno.InternalError, "can access err")
	_, err = svc.IsFileReferenced(ctx, &convpb.IsFileReferencedReq{FileID: 2})
	ckCode(t, err, errno.InternalError, "is referenced err")
}

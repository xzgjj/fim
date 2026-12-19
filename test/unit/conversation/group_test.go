package conversation_test

import (
	"context"
	"errors"
	"sort"
	"testing"
	"time"

	"fim/app/conversation/rpc/logic"
	"fim/app/conversation/rpc/model"
	"fim/app/conversation/rpc/pb"
	"fim/pkg/errno"
)

func mustNoErr(t *testing.T, err error, msg string) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: %v", msg, err)
	}
}

func mustCode(t *testing.T, err error, want errno.Code, msg string) {
	t.Helper()
	if errno.CodeOf(err) != want {
		t.Fatalf("%s: code=%d want=%d err=%v", msg, errno.CodeOf(err), want, err)
	}
}

func mustTrue(t *testing.T, ok bool, format string, args ...any) {
	t.Helper()
	if !ok {
		t.Fatalf(format, args...)
	}
}

func TestGroupConversationLifecycle(t *testing.T) {
	svc, st, _, _ := newService(t, nil)
	ctx := t.Context()
	_, err := svc.CreateGroupConversation(ctx, &pb.CreateGroupConversationReq{})
	mustCode(t, err, errno.InvalidParam, "invalid request")
	_, err = svc.CreateGroupConversation(ctx, &pb.CreateGroupConversationReq{GroupID: 1, MemberIDs: []int64{0}})
	mustCode(t, err, errno.InvalidParam, "no valid member")
	created, err := svc.CreateGroupConversation(ctx, &pb.CreateGroupConversationReq{GroupID: 77, MemberIDs: []int64{1, 2, 2, 3}})
	mustNoErr(t, err, "create")
	mustTrue(t, created.ConversationID != 0, "created=%+v", created)
	stored := st.convs[uint64(created.ConversationID)]
	mustTrue(t, stored != nil && !stored.LastMessageAt.IsZero(), "new group conversation must set last_message_at (regression: zero datetime rejected by MySQL)")
	again, err := svc.CreateGroupConversation(ctx, &pb.CreateGroupConversationReq{GroupID: 77, MemberIDs: []int64{1, 2}})
	mustNoErr(t, err, "idempotent create")
	mustTrue(t, again.ConversationID == created.ConversationID, "again=%+v created=%+v", again, created)
	page1, err := svc.ListMemberIDs(ctx, &pb.ListMemberIDsReq{ConversationID: created.ConversationID, Limit: 2})
	mustNoErr(t, err, "page1")
	mustTrue(t, len(page1.UserIDs) == 2, "page1=%+v", page1)
	mustTrue(t, page1.NextCursor != 0, "page1=%+v", page1)
	page2, err := svc.ListMemberIDs(ctx, &pb.ListMemberIDsReq{ConversationID: created.ConversationID, Cursor: page1.NextCursor, Limit: 2})
	mustNoErr(t, err, "page2")
	mustTrue(t, len(page2.UserIDs) == 1, "page2=%+v", page2)
	mustTrue(t, page2.NextCursor == 0, "page2=%+v", page2)
	_, err = svc.ListMemberIDs(ctx, &pb.ListMemberIDsReq{})
	mustCode(t, err, errno.InvalidParam, "invalid list")
	_, err = svc.DisbandGroupConversation(ctx, &pb.DisbandGroupConversationReq{})
	mustCode(t, err, errno.InvalidParam, "invalid disband")
	_, err = svc.DisbandGroupConversation(ctx, &pb.DisbandGroupConversationReq{GroupID: 77})
	mustNoErr(t, err, "disband")
	_, err = svc.DisbandGroupConversation(ctx, &pb.DisbandGroupConversationReq{GroupID: 77})
	mustNoErr(t, err, "idempotent disband")
}

func TestConsumeGroupEventsConvergeState(t *testing.T) {
	svc, st, _, _ := newService(t, nil)
	ctx := t.Context()
	created, err := svc.CreateGroupConversation(ctx, &pb.CreateGroupConversationReq{GroupID: 77, MemberIDs: []int64{1, 2}})
	mustNoErr(t, err, "create")
	convID := created.ConversationID
	event := func(eventType, payload string) []byte {
		return []byte(`{"eventType":"` + eventType + `","payload":` + payload + `}`)
	}
	mustCode(t, svc.ConsumeGroupEvent(ctx, []byte("bad")), errno.InvalidParam, "bad json")
	mustCode(t, svc.ConsumeGroupEvent(ctx, event("group.notice.published", "{")), errno.InvalidParam, "bad payload")
	mustNoErr(t, svc.ConsumeGroupEvent(ctx, event("group.member.joined", `{"groupId":77,"conversationId":`+itoa(convID)+`,"userIds":[3,4,-1,0]}`)), "joined")
	msgs := collectMsgs(st)
	mustTrue(t, len(msgs) == 1, "joined msgs=%+v", msgs)
	mustTrue(t, msgs[0].MsgType == 7, "joined msgs=%+v", msgs)
	mustTrue(t, msgs[0].SenderID == 0, "joined msgs=%+v", msgs)
	mustTrue(t, msgs[0].ClientMsgID == "sys-"+itoa(convID)+"-1", "clientMsgId=%s", msgs[0].ClientMsgID)
	for _, uid := range []uint64{3, 4} {
		m, getErr := st.GetMember(ctx, uint64(convID), uid)
		mustNoErr(t, getErr, "member")
		mustTrue(t, m.Status == model.MemberActive, "member %d status=%d", uid, m.Status)
	}
	mustTrue(t, len(st.events) > 0, "joined event not enqueued")
	mustTrue(t, st.events[len(st.events)-1].EventType == "message.created", "joined event=%+v", st.events)
	mustNoErr(t, svc.ConsumeGroupEvent(ctx, event("group.member.left", `{"conversationId":`+itoa(convID)+`,"userId":3}`)), "left")
	m, _ := st.GetMember(ctx, uint64(convID), 3)
	mustTrue(t, m.Status == model.MemberLeft, "left member status=%d", m.Status)
	mustNoErr(t, svc.ConsumeGroupEvent(ctx, event("group.member.kicked", `{"conversationId":`+itoa(convID)+`,"targetId":4}`)), "kicked")
	m, _ = st.GetMember(ctx, uint64(convID), 4)
	mustTrue(t, m.Status == model.MemberLeft, "kicked member status=%d", m.Status)
	mustNoErr(t, svc.ConsumeGroupEvent(ctx, event("group.member.left", `{"conversationId":`+itoa(convID)+`,"targetId":99}`)), "missing leave")
	mustNoErr(t, svc.ConsumeGroupEvent(ctx, event("group.notice.published", `{"conversationId":`+itoa(convID)+`,"content":"周五开会"}`)), "notice")
	msgs = collectMsgs(st)
	mustTrue(t, len(msgs) == 5, "notice msgs=%+v", msgs)
	mustTrue(t, msgs[4].Seq == 5, "notice msgs=%+v", msgs)
	mustTrue(t, contains(string(msgs[4].Content), "周五开会"), "notice msgs=%+v", msgs)
	for _, raw := range [][]byte{
		event("group.role.changed", `{"conversationId":`+itoa(convID)+`}`),
		event("group.member.joined", `{"conversationId":0}`),
		event("group.member.left", `{"conversationId":99999,"targetId":1}`),
	} {
		mustNoErr(t, svc.ConsumeGroupEvent(ctx, raw), "tolerant event")
	}
	mustNoErr(t, svc.ConsumeGroupEvent(ctx, event("group.disbanded", `{"groupId":77}`)), "disbanded")
	conv, _ := st.GetConversation(ctx, uint64(convID))
	mustTrue(t, conv.Status == model.ConversationDissolved, "conv status=%d", conv.Status)
	mustNoErr(t, svc.ConsumeGroupEvent(ctx, event("group.disbanded", `{"groupId":0}`)), "disbanded invalid group")
	mustCode(t, svc.ConsumeGroupEvent(ctx, event("group.disbanded", `{`)), errno.InvalidParam, "bad disband payload")
}

func TestConsumeGroupEventFailurePropagation(t *testing.T) {
	ctx := t.Context()
	svc2, st2, _, _ := newService(t, nil)
	c2, err := svc2.CreateGroupConversation(ctx, &pb.CreateGroupConversationReq{GroupID: 88, MemberIDs: []int64{1}})
	mustNoErr(t, err, "create c2")
	hook := &failStore{memStore: st2, failDisband: true}
	svcFail, _, _, _ := newService(t, func(o *logic.Options) { o.Store = hook })
	disband := []byte(`{"eventType":"group.disbanded","payload":{"groupId":88}}`)
	mustCode(t, svcFail.ConsumeGroupEvent(ctx, disband), errno.InternalError, "disband store error")
	hook.failDisband = false
	hook.failTx = true
	notice := []byte(`{"eventType":"group.notice.published","payload":{"conversationId":` + itoa(c2.ConversationID) + `,"content":"x"}}`)
	mustCode(t, svcFail.ConsumeGroupEvent(ctx, notice), errno.InternalError, "tx store error")
}

type failStore struct {
	*memStore
	failTx      bool
	failDisband bool
}

func (s *failStore) Transaction(ctx context.Context, fn func(tx model.Store) error) error {
	if s.failTx {
		return errors.New("tx down")
	}
	return s.memStore.Transaction(ctx, fn)
}

func (s *failStore) DisbandGroupConversation(ctx context.Context, groupID uint64, now time.Time) error {
	if s.failDisband {
		return errors.New("disband down")
	}
	return s.memStore.DisbandGroupConversation(ctx, groupID, now)
}

func collectMsgs(st *memStore) []model.Message {
	st.mu.Lock()
	defer st.mu.Unlock()
	out := make([]model.Message, 0, len(st.msgs))
	for _, m := range st.msgs {
		out = append(out, *m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	return out
}

func itoa(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

package conversation_test

import (
	"context"
	"encoding/json"
	"strconv"
	"sync"
	"testing"
	"time"

	"fim/app/conversation/rpc/logic"
	"fim/app/conversation/rpc/model"
	convpb "fim/app/conversation/rpc/pb"
	"fim/pkg/errno"
)

var ctx = context.Background()

func seedSingle(st *memStore, id, uid, peerID, lastSeq int64, at time.Time) {
	cid := uint64(id)
	st.convs[cid] = &model.Conversation{
		ID: cid, Type: model.TypeSingle, UniqueKey: "s:" + itoaTest(minInt64(uid, peerID)) + ":" + itoaTest(maxInt64(uid, peerID)),
		LastSeq: lastSeq, LastMessageAt: at, Status: model.ConversationNormal, CreatedAt: at, UpdatedAt: at,
	}
	now := at
	st.members[memberKey2(cid, uint64(uid))] = &model.ConversationMember{
		ID: cid*10 + 1, ConversationID: cid, UserID: uint64(uid), Status: model.MemberActive, JoinedAt: now, UpdatedAt: now,
	}
	st.members[memberKey2(cid, uint64(peerID))] = &model.ConversationMember{
		ID: cid*10 + 2, ConversationID: cid, UserID: uint64(peerID), Status: model.MemberActive, JoinedAt: now, UpdatedAt: now,
	}
}

func seedGroup(st *memStore, id int64, members ...int64) {
	cid := uint64(id)
	now := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	st.convs[cid] = &model.Conversation{ID: cid, Type: model.TypeGroup, GroupID: 77, LastMessageAt: now, Status: model.ConversationNormal}
	for i, uid := range members {
		st.members[memberKey2(cid, uint64(uid))] = &model.ConversationMember{
			ID: cid*100 + uint64(i+1), ConversationID: cid, UserID: uint64(uid), Status: model.MemberActive, JoinedAt: now, UpdatedAt: now,
		}
	}
}

func itoaTest(v int64) string { return strconv.FormatInt(v, 10) }

func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func textContent(s string) json.RawMessage {
	b, _ := json.Marshal(map[string]string{"text": s})
	return b
}

func wantCode(t *testing.T, err error, code errno.Code) {
	t.Helper()
	if errno.CodeOf(err) != code {
		t.Fatalf("code=%d want=%d err=%v", errno.CodeOf(err), code, err)
	}
}

func noErr(t *testing.T, err error, what string) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}
}

func require(t *testing.T, ok bool, format string, args ...any) {
	t.Helper()
	if !ok {
		t.Fatalf(format, args...)
	}
}

func recallErr(svc *logic.Service, uid, mid int64) error {
	_, err := svc.RecallMessage(ctx, &convpb.RecallMessageReq{UserID: uid, MessageID: mid})
	return err
}

func TestSendMessageSuccessAndIdempotent(t *testing.T) {
	svc, st, cache, clock := newService(t, nil)
	seedSingle(st, 10, 1, 2, 0, clock.Now())
	req := &convpb.SendMessageReq{ConversationID: 10, SenderID: 1, ClientMsgID: "c1", MsgType: 1, Content: textContent("hello")}
	resp, err := svc.SendMessage(ctx, req)
	noErr(t, err, "send")
	require(t, resp.Seq == 1 && resp.MessageID != 0 && resp.ConversationID == 10 && resp.CreatedAt != 0, "unexpected ack %+v", resp)
	require(t, st.convs[10].LastSeq == 1 && st.convs[10].LastMessageID == uint64(resp.MessageID), "tail not updated: %+v", st.convs[10])
	require(t, len(st.events) == 1 && st.events[0].Topic == logic.TopicIMMessage && st.events[0].EventType == "message.created", "outbox event missing: %+v", st.events)
	payload, ok := st.events[0].Payload.(logic.MessageEventPayload)
	require(t, ok && payload.Message.Seq == 1 && len(payload.MemberIDs) == 2 && payload.Conversation.LastSeq == 1 && payload.Conversation.GroupID == 0, "bad payload: %#v", st.events[0].Payload)
	require(t, len(cache.deleted) == 1 && cache.deleted[0] == 10, "cache not invalidated: %v", cache.deleted)
	dup, err := svc.SendMessage(ctx, req)
	noErr(t, err, "duplicate send")
	require(t, dup.MessageID == resp.MessageID && dup.Seq == resp.Seq, "idempotent ack mismatch: %+v vs %+v", dup, resp)
	require(t, len(st.msgs) == 1 && len(st.events) == 1 && len(cache.deleted) == 1, "duplicate side effects msgs=%d events=%d deleted=%d", len(st.msgs), len(st.events), len(cache.deleted))
}

func TestSendMessageValidationErrors(t *testing.T) {
	svc, st, _, clock := newService(t, nil)
	seedSingle(st, 10, 1, 2, 0, clock.Now())
	long := "12345678901" // TextMaxLen=10
	cases := []struct {
		name string
		req  *convpb.SendMessageReq
		code errno.Code
	}{
		{"nil", nil, errno.InvalidParam},
		{"no conv", &convpb.SendMessageReq{ConversationID: 99, SenderID: 1, ClientMsgID: "a", MsgType: 1, Content: textContent("x")}, errno.ConversationNotFound},
		{"non member", &convpb.SendMessageReq{ConversationID: 10, SenderID: 3, ClientMsgID: "a", MsgType: 1, Content: textContent("x")}, errno.NotConversationMember},
		{"no client id", &convpb.SendMessageReq{ConversationID: 10, SenderID: 1, MsgType: 1, Content: textContent("x")}, errno.InvalidParam},
		{"wrong type", &convpb.SendMessageReq{ConversationID: 10, SenderID: 1, ClientMsgID: "a", MsgType: 2, Content: textContent("x")}, errno.InvalidParam},
		{"bad json", &convpb.SendMessageReq{ConversationID: 10, SenderID: 1, ClientMsgID: "a", MsgType: 1, Content: json.RawMessage(`{`)}, errno.InvalidParam},
		{"blank", &convpb.SendMessageReq{ConversationID: 10, SenderID: 1, ClientMsgID: "a", MsgType: 1, Content: textContent("   ")}, errno.InvalidParam},
		{"too long", &convpb.SendMessageReq{ConversationID: 10, SenderID: 1, ClientMsgID: "a", MsgType: 1, Content: textContent(long)}, errno.InvalidParam},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := svc.SendMessage(ctx, c.req)
			wantCode(t, err, c.code)
		})
	}
	if len(st.msgs) != 0 || len(st.events) != 0 {
		t.Fatalf("failed sends left rows msgs=%d events=%d", len(st.msgs), len(st.events))
	}
}

func TestSendMessageBlockedAndGroupPermissions(t *testing.T) {
	groups := &fakeGroups{err: errno.New(errno.MemberMuted, "")}
	blocks := &fakeBlocks{blocked: map[[2]int64]bool{{2, 1}: true}}
	svc, st, _, clock := newService(t, func(o *logic.Options) {
		o.Groups, o.Blocks = groups, blocks
	})
	seedSingle(st, 10, 1, 2, 0, clock.Now())
	seedGroup(st, 20, 1, 2)
	_, err := svc.SendMessage(ctx, &convpb.SendMessageReq{ConversationID: 10, SenderID: 1, ClientMsgID: "b1", MsgType: 1, Content: textContent("hi")})
	wantCode(t, err, errno.BlockedRelation)
	wantCode(t, svcGroupSend(svc, 20, 1, "g1"), errno.MemberMuted)
	groups.err = errno.New(errno.GroupMuteAll, "")
	wantCode(t, svcGroupSend(svc, 20, 1, "g2"), errno.GroupMuteAll)
	groups.err = errno.New(errno.GroupDisbanded, "群已解散或已封禁")
	disbandedErr := svcGroupSend(svc, 20, 1, "g-disbanded")
	wantCode(t, disbandedErr, errno.GroupDisbanded)
	require(t, errno.CodeOf(disbandedErr) == 50003, "GroupDisbanded numeric code=%d", errno.CodeOf(disbandedErr))
	groups.err = nil
	if err := svcGroupSend(svc, 20, 1, "g3"); err != nil {
		t.Fatalf("group send should succeed: %v", err)
	}
	var groupPayload logic.MessageEventPayload
	for _, ev := range st.events {
		if p, ok := ev.Payload.(logic.MessageEventPayload); ok && p.ConversationID == 20 {
			groupPayload = p
		}
	}
	require(t, groupPayload.Conversation.ID == 20 && groupPayload.Conversation.GroupID == 77, "group event must carry groupId: %+v", groupPayload.Conversation)
	if groups.calls != 4 {
		t.Fatalf("group permission calls=%d want 4", groups.calls)
	}
	// Group messages must not reactivate left members.
	noGroupSvc, st2, _, clock2 := newService(t, nil)
	seedGroup(st2, 30, 1, 2)
	_, _ = noGroupSvc.SendMessage(ctx, &convpb.SendMessageReq{ConversationID: 30, SenderID: 1, ClientMsgID: "x", MsgType: 1, Content: textContent("hi")})
	if code := errno.CodeOf(svcGroupSend(noGroupSvc, 30, 1, "x2")); code != errno.NotGroupMember {
		t.Fatalf("nil group client code=%d want 50002", code)
	}
	_ = clock2
}

func svcGroupSend(svc *logic.Service, convID, uid int64, clientID string) error {
	_, err := svc.SendMessage(ctx, &convpb.SendMessageReq{
		ConversationID: convID, SenderID: uid, ClientMsgID: clientID, MsgType: 1, Content: textContent("hi"),
	})
	return err
}

func TestSendMessageReplyTo(t *testing.T) {
	svc, st, _, clock := newService(t, nil)
	seedSingle(st, 10, 1, 2, 0, clock.Now())
	seedSingle(st, 11, 1, 2, 0, clock.Now())
	first, err := svc.SendMessage(ctx, &convpb.SendMessageReq{ConversationID: 10, SenderID: 1, ClientMsgID: "a", MsgType: 1, Content: textContent("hi")})
	if err != nil {
		t.Fatalf("first send: %v", err)
	}
	reply, err := svc.SendMessage(ctx, &convpb.SendMessageReq{
		ConversationID: 10, SenderID: 2, ClientMsgID: "b", MsgType: 1,
		Content: textContent("reply"), ReplyToID: first.MessageID,
	})
	if err != nil || reply.Seq != 2 {
		t.Fatalf("reply send: resp=%+v err=%v", reply, err)
	}
	_, err = svc.SendMessage(ctx, &convpb.SendMessageReq{
		ConversationID: 11, SenderID: 1, ClientMsgID: "c", MsgType: 1,
		Content: textContent("cross"), ReplyToID: first.MessageID,
	})
	wantCode(t, err, errno.MessageNotFound)
	_, err = svc.SendMessage(ctx, &convpb.SendMessageReq{
		ConversationID: 10, SenderID: 1, ClientMsgID: "d", MsgType: 1,
		Content: textContent("missing"), ReplyToID: 999999,
	})
	wantCode(t, err, errno.MessageNotFound)
}

func TestSendMessageConcurrentSeq(t *testing.T) {
	var counter int64
	var mu sync.Mutex
	svc, st, _, clock := newService(t, func(o *logic.Options) {
		o.IDs = func() int64 {
			mu.Lock()
			defer mu.Unlock()
			counter++
			return 5000 + counter
		}
	})
	seedSingle(st, 10, 1, 2, 0, clock.Now())
	const n = 8
	var wg sync.WaitGroup
	errs := make(chan error, n)
	seqs := make(chan int64, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			resp, err := svc.SendMessage(ctx, &convpb.SendMessageReq{
				ConversationID: 10, SenderID: 1, ClientMsgID: "c" + itoaTestInt(i),
				MsgType: 1, Content: textContent("hi"),
			})
			if err != nil {
				errs <- err
				return
			}
			seqs <- resp.Seq
		}(i)
	}
	wg.Wait()
	close(errs)
	close(seqs)
	for err := range errs {
		t.Fatalf("concurrent send: %v", err)
	}
	seen := map[int64]bool{}
	for s := range seqs {
		if seen[s] {
			t.Fatalf("duplicate seq %d", s)
		}
		seen[s] = true
	}
	if len(seen) != n || st.convs[10].LastSeq != n {
		t.Fatalf("seq count=%d lastSeq=%d", len(seen), st.convs[10].LastSeq)
	}
}

func itoaTestInt(v int) string { return strconv.Itoa(v) }

func TestRecallMessage(t *testing.T) {
	svc, st, cache, clock := newService(t, nil)
	seedSingle(st, 10, 1, 2, 0, clock.Now())
	sent, err := svc.SendMessage(ctx, &convpb.SendMessageReq{ConversationID: 10, SenderID: 1, ClientMsgID: "a", MsgType: 1, Content: textContent("hi")})
	noErr(t, err, "send")
	wantCode(t, recallErr(svc, 2, sent.MessageID), errno.RecallExpired)
	wantCode(t, recallErr(svc, 1, 999), errno.MessageNotFound)
	clock.t = clock.t.Add(3 * time.Minute)
	wantCode(t, recallErr(svc, 1, sent.MessageID), errno.RecallExpired)
	clock.t = clock.t.Add(-2 * time.Minute) // now 1 minute after send
	resp, err := svc.RecallMessage(ctx, &convpb.RecallMessageReq{UserID: 1, MessageID: sent.MessageID})
	noErr(t, err, "recall")
	require(t, resp.MessageID == sent.MessageID && resp.ConversationID == 10 && resp.OperatorID == 1 && resp.RecalledAt != 0, "unexpected recall resp %+v", resp)
	orig, _ := st.GetMessage(ctx, uint64(sent.MessageID))
	require(t, orig.Status == model.MessageRecalled && orig.RecalledAt != nil, "original not marked recalled: %+v", orig)
	require(t, string(orig.Content) == model.RecalledContentJSON, "recalled content=%q want placeholder", string(orig.Content))
	tip, err := svc.GetMessage(ctx, &convpb.GetMessageReq{UserID: 2, MessageID: int64(st.convs[10].LastMessageID)})
	noErr(t, err, "tip missing")
	require(t, tip.Message.MsgType == 6 && tip.Message.Seq == 2, "bad tip: %+v", tip.Message)
	require(t, len(st.events) == 2 && st.events[1].EventType == "message.recalled" && st.events[1].Topic == logic.TopicIMEvent, "recall event missing: %+v", st.events)
	require(t, len(cache.deleted) == 2, "cache invalidations=%d want 2", len(cache.deleted))
	tipsBefore := len(st.msgs)
	again, err := svc.RecallMessage(ctx, &convpb.RecallMessageReq{UserID: 1, MessageID: sent.MessageID})
	require(t, err == nil && again.RecalledAt == resp.RecalledAt, "idempotent recall resp=%+v err=%v", again, err)
	require(t, len(st.msgs) == tipsBefore, "idempotent recall inserted extra message")
	st.convs[10].Status = model.ConversationDissolved
	afterDissolve, err := svc.RecallMessage(ctx, &convpb.RecallMessageReq{UserID: 1, MessageID: sent.MessageID})
	require(t, err == nil && afterDissolve.RecalledAt == resp.RecalledAt, "dissolved idempotent recall resp=%+v err=%v", afterDissolve, err)
	wantCode(t, recallErr(svc, 2, sent.MessageID), errno.RecallExpired)
}

func TestRecallWindow24HoursAndExpiredMessage(t *testing.T) {
	svc, st, _, clock := newService(t, func(o *logic.Options) {
		o.Limits.RecallWindow = 24 * time.Hour
	})
	seedSingle(st, 10, 1, 2, 0, clock.Now())
	first, err := svc.SendMessage(ctx, &convpb.SendMessageReq{ConversationID: 10, SenderID: 1, ClientMsgID: "r24-1", MsgType: 1, Content: textContent("first")})
	noErr(t, err, "send first")
	clock.t = clock.t.Add(24 * time.Hour)
	if _, err := svc.RecallMessage(ctx, &convpb.RecallMessageReq{UserID: 1, MessageID: first.MessageID}); err != nil {
		t.Fatalf("recall exactly at 24h should succeed: %v", err)
	}

	second, err := svc.SendMessage(ctx, &convpb.SendMessageReq{ConversationID: 10, SenderID: 1, ClientMsgID: "r24-2", MsgType: 1, Content: textContent("second")})
	noErr(t, err, "send second")
	clock.t = clock.t.Add(24*time.Hour + time.Millisecond)
	expired := recallErr(svc, 1, second.MessageID)
	wantCode(t, expired, errno.RecallExpired)
	if got := errno.FromError(expired).Msg; got != "超过24小时不可撤回" {
		t.Fatalf("expired recall message=%q want 超过24小时不可撤回", got)
	}
	orig, _ := st.GetMessage(ctx, uint64(second.MessageID))
	if orig.Status != model.MessageNormal {
		t.Fatalf("expired recall must keep message normal, status=%d", orig.Status)
	}
}

func TestMarkReadClampAndMonotonic(t *testing.T) {
	svc, st, _, clock := newService(t, nil)
	seedSingle(st, 10, 1, 2, 5, clock.Now())
	st.members[memberKey2(10, 1)].ReadSeq = 1
	seedSingle(st, 11, 1, 2, 0, clock.Now())

	resp, err := svc.MarkRead(ctx, &convpb.MarkReadReq{UserID: 1, ConversationID: 10, ReadSeq: 99})
	if err != nil || resp.ReadSeq != 5 {
		t.Fatalf("clamp read: resp=%+v err=%v", resp, err)
	}
	if st.members[memberKey2(10, 1)].ReadSeq != 5 || len(st.events) != 1 || st.events[0].EventType != "conv.read" {
		t.Fatalf("read not persisted/event: %+v", st.events)
	}
	resp, err = svc.MarkRead(ctx, &convpb.MarkReadReq{UserID: 1, ConversationID: 10, ReadSeq: 2})
	if err != nil || resp.ReadSeq != 5 || len(st.events) != 1 {
		t.Fatalf("monotonic violation: resp=%+v events=%d", resp, len(st.events))
	}
	_, err = svc.MarkRead(ctx, &convpb.MarkReadReq{UserID: 3, ConversationID: 10, ReadSeq: 1})
	wantCode(t, err, errno.NotConversationMember)
	_, err = svc.MarkRead(ctx, &convpb.MarkReadReq{UserID: 1, ConversationID: 99, ReadSeq: 1})
	wantCode(t, err, errno.ConversationNotFound)
}

func TestPinDeleteAndReactivate(t *testing.T) {
	svc, st, _, clock := newService(t, nil)
	seedSingle(st, 10, 1, 2, 0, clock.Now())
	pin, err := svc.PinConversation(ctx, &convpb.PinConversationReq{UserID: 1, ConversationID: 10, Pinned: true})
	require(t, err == nil && pin.Pinned && pin.PinnedAt != 0, "pin: %+v err=%v", pin, err)
	m := st.members[memberKey2(10, 1)]
	require(t, m.Pinned == 1 && m.PinnedAt != nil, "pin not stored: %+v", m)
	unpin, err := svc.PinConversation(ctx, &convpb.PinConversationReq{UserID: 1, ConversationID: 10, Pinned: false})
	require(t, err == nil && !unpin.Pinned && unpin.PinnedAt == 0 && st.members[memberKey2(10, 1)].PinnedAt == nil, "unpin: %+v err=%v", unpin, err)
	_, err = svc.PinConversation(ctx, &convpb.PinConversationReq{UserID: 3, ConversationID: 10, Pinned: true})
	wantCode(t, err, errno.NotConversationMember)

	_, err = svc.DeleteConversation(ctx, &convpb.DeleteConversationReq{UserID: 1, ConversationID: 10})
	noErr(t, err, "delete")
	require(t, st.members[memberKey2(10, 1)].Status == model.MemberLeft && st.members[memberKey2(10, 2)].Status == model.MemberActive, "delete affected wrong members")
	list1, err := svc.ListConversations(ctx, &convpb.ListConversationsReq{UserID: 1})
	require(t, err == nil && len(list1.Items) == 0, "hidden conversation still listed: %+v err=%v", list1, err)
	_, err = svc.SendMessage(ctx, &convpb.SendMessageReq{ConversationID: 10, SenderID: 2, ClientMsgID: "x", MsgType: 1, Content: textContent("ping")})
	noErr(t, err, "peer send")
	require(t, st.members[memberKey2(10, 1)].Status == model.MemberActive, "single chat member not reactivated on new message")
	list1, _ = svc.ListConversations(ctx, &convpb.ListConversationsReq{UserID: 1})
	require(t, len(list1.Items) == 1, "reactivated conversation not listed")
	_, err = svc.DeleteConversation(ctx, &convpb.DeleteConversationReq{UserID: 3, ConversationID: 10})
	wantCode(t, err, errno.NotConversationMember)

	seedGroup(st, 20, 1, 2)
	_, err = svc.DeleteConversation(ctx, &convpb.DeleteConversationReq{UserID: 1, ConversationID: 20})
	wantCode(t, err, errno.NotGroupConversation)
	leaver := &fakeLeaver{}
	svc2, st2, _, clock2 := newService(t, func(o *logic.Options) { o.Leaver = leaver })
	seedGroup(st2, 20, 1, 2)
	_, err = svc2.DeleteConversation(ctx, &convpb.DeleteConversationReq{UserID: 1, ConversationID: 20})
	require(t, err == nil && leaver.calls == 1, "group delete delegation: calls=%d err=%v", leaver.calls, err)
	_ = clock2
}

func sendFourMessages(t *testing.T, svc *logic.Service) {
	t.Helper()
	for i := 1; i <= 4; i++ {
		_, err := svc.SendMessage(ctx, &convpb.SendMessageReq{
			ConversationID: 10, SenderID: 1, ClientMsgID: "m" + itoaTestInt(i), MsgType: 1, Content: textContent("m"),
		})
		noErr(t, err, "send "+itoaTestInt(i))
	}
}

func assertMessagePages(t *testing.T, svc *logic.Service) {
	t.Helper()
	page, err := svc.ListMessages(ctx, &convpb.ListMessagesReq{UserID: 1, ConversationID: 10, Limit: 2})
	require(t, err == nil && len(page.Items) == 2 && page.HasMore, "page1: %+v err=%v", page, err)
	require(t, page.Items[0].Seq == 4 && page.Items[1].Seq == 3 && page.NextCursor == 3, "page1 seq: %+v", page)
	page2, err := svc.ListMessages(ctx, &convpb.ListMessagesReq{UserID: 1, ConversationID: 10, BeforeSeq: page.NextCursor, Limit: 2})
	require(t, err == nil && len(page2.Items) == 2 && !page2.HasMore, "page2: %+v err=%v", page2, err)
	require(t, page2.Items[0].Seq == 2 && page2.NextCursor == 1, "page2 seq: %+v", page2)
	_, err = svc.ListMessages(ctx, &convpb.ListMessagesReq{UserID: 3, ConversationID: 10})
	wantCode(t, err, errno.NotConversationMember)
}

func assertMessageSync(t *testing.T, svc *logic.Service, st *memStore, cache *fakeCache) {
	t.Helper()
	req := &convpb.SyncMessagesReq{UserID: 1, Items: []convpb.SyncItem{{ConversationID: 10, AfterSeq: 0, Limit: 99}}}
	sync, err := svc.SyncMessages(ctx, req)
	require(t, err == nil && len(sync.Results) == 1, "sync: %+v err=%v", sync, err)
	res := sync.Results[0]
	require(t, len(res.Messages) == 2 && res.HasMore && res.LastSeq == 4, "sync clamp: %+v", res)
	require(t, res.Messages[0].Seq == 1 && st.members[memberKey2(10, 1)].ReadSeq == 0, "sync read_seq: %+v", res)
	sync2, _ := svc.SyncMessages(ctx, &convpb.SyncMessagesReq{UserID: 1, Items: []convpb.SyncItem{{ConversationID: 10, AfterSeq: 2, Limit: 2}}})
	r := sync2.Results[0]
	require(t, !r.HasMore && len(r.Messages) == 2 && r.Messages[0].Seq == 3, "sync page2: %+v", r)
	cache.setLastSeq(10, 12)
	sync3, _ := svc.SyncMessages(ctx, &convpb.SyncMessagesReq{UserID: 1, Items: []convpb.SyncItem{{ConversationID: 10, AfterSeq: 4}}})
	require(t, sync3.Results[0].LastSeq == 12, "sync should use cached lastSeq, got %d", sync3.Results[0].LastSeq)
	_, err = svc.SyncMessages(ctx, &convpb.SyncMessagesReq{UserID: 1, Items: []convpb.SyncItem{{ConversationID: 10}, {ConversationID: 11}, {ConversationID: 12}}})
	wantCode(t, err, errno.InvalidParam)
	// Per-conversation sync failures are tolerated and omitted (review P2-5).
	partial, err := svc.SyncMessages(ctx, &convpb.SyncMessagesReq{UserID: 3, Items: []convpb.SyncItem{
		{ConversationID: 10}, {ConversationID: 13},
	}})
	require(t, err == nil && len(partial.Results) == 1 && partial.Results[0].ConversationID == 13,
		"sync should skip forbidden conversation: %+v err=%v", partial, err)
}

func assertGetMessage(t *testing.T, svc *logic.Service, id int64) {
	t.Helper()
	msg, err := svc.GetMessage(ctx, &convpb.GetMessageReq{UserID: 2, MessageID: id})
	require(t, err == nil && msg.Message.ID == id, "get message: %+v err=%v", msg, err)
	_, err = svc.GetMessage(ctx, &convpb.GetMessageReq{UserID: 3, MessageID: id})
	wantCode(t, err, errno.NotConversationMember)
	_, err = svc.GetMessage(ctx, &convpb.GetMessageReq{UserID: 1, MessageID: 999})
	wantCode(t, err, errno.MessageNotFound)
}

func TestListMessagesAndSync(t *testing.T) {
	svc, st, cache, clock := newService(t, nil)
	seedSingle(st, 10, 1, 2, 0, clock.Now())
	seedSingle(st, 11, 1, 2, 0, clock.Now())
	seedSingle(st, 12, 1, 2, 0, clock.Now())
	seedSingle(st, 13, 3, 4, 0, clock.Now())
	sendFourMessages(t, svc)
	assertMessagePages(t, svc)
	page, _ := svc.ListMessages(ctx, &convpb.ListMessagesReq{UserID: 1, ConversationID: 10, Limit: 1})
	assertMessageSync(t, svc, st, cache)
	assertGetMessage(t, svc, page.Items[0].ID)
}

func TestListConversationsCreateSingleAndPeer(t *testing.T) {
	users := &fakeUsers{users: map[int64]string{2: "Alice", 3: "Bob", 4: "Cara"}}
	var idCounter int64
	var mu sync.Mutex
	svc, st, _, clock := newService(t, func(o *logic.Options) {
		o.Users = users
		o.IDs = func() int64 { mu.Lock(); defer mu.Unlock(); idCounter++; return 8000 + idCounter }
	})
	base := clock.Now()
	seedSingle(st, 10, 1, 2, 3, base.Add(-3*time.Hour))
	seedSingle(st, 11, 1, 3, 0, base.Add(-1*time.Hour))
	seedSingle(st, 12, 1, 4, 0, base.Add(-2*time.Hour))
	st.members[memberKey2(10, 1)].ReadSeq = 1
	_, err := svc.PinConversation(ctx, &convpb.PinConversationReq{UserID: 1, ConversationID: 11, Pinned: true})
	noErr(t, err, "pin")
	page1, err := svc.ListConversations(ctx, &convpb.ListConversationsReq{UserID: 1})
	require(t, err == nil && len(page1.Items) == 3 && !page1.HasMore, "list: %+v err=%v", page1, err)
	order := []int64{page1.Items[0].ID, page1.Items[1].ID, page1.Items[2].ID}
	require(t, order[0] == 11 && order[1] == 12 && order[2] == 10, "bad order %v", order)
	var conv10, conv11 = page1.Items[2], page1.Items[0]
	require(t, conv10.UnreadCount == 2 && conv10.Peer != nil && conv10.Peer.Nickname == "Alice", "bad conv10 %+v", conv10)
	require(t, conv11.Pinned && conv11.PinnedAt != 0, "bad pinned conv11 %+v", conv11)
	// Pagination with page max 3: add a 4th visible conv and page via cursor.
	seedSingle(st, 13, 1, 2, 0, base.Add(-4*time.Hour))
	pageA, _ := svc.ListConversations(ctx, &convpb.ListConversationsReq{UserID: 1, Limit: 1})
	require(t, pageA.HasMore && pageA.NextCursor == "1" && len(pageA.Items) == 1, "pageA: %+v", pageA)
	pageB, _ := svc.ListConversations(ctx, &convpb.ListConversationsReq{UserID: 1, Limit: 10, Cursor: pageA.NextCursor})
	require(t, len(pageB.Items) == 3, "pageB len=%d", len(pageB.Items))
	_, err = svc.ListConversations(ctx, &convpb.ListConversationsReq{UserID: 1, Cursor: "-1"})
	wantCode(t, err, errno.InvalidParam)

	_, err = svc.CreateSingleConversation(ctx, &convpb.CreateSingleConversationReq{UserID: 1, PeerUserID: 1})
	wantCode(t, err, errno.InvalidParam)
	created, err := svc.CreateSingleConversation(ctx, &convpb.CreateSingleConversationReq{UserID: 1, PeerUserID: 9})
	require(t, err == nil && created.ConversationID != 0, "create single: %+v err=%v", created, err)
	again, err := svc.CreateSingleConversation(ctx, &convpb.CreateSingleConversationReq{UserID: 9, PeerUserID: 1})
	require(t, err == nil && again.ConversationID == created.ConversationID, "single chat not idempotent: %+v vs %+v err=%v", again, created, err)
	blockedBlocks := &fakeBlocks{blocked: map[[2]int64]bool{{1, 5}: true}}
	svcBlocked, _, _, _ := newService(t, func(o *logic.Options) { o.Blocks = blockedBlocks })
	_, err = svcBlocked.CreateSingleConversation(ctx, &convpb.CreateSingleConversationReq{UserID: 5, PeerUserID: 1})
	wantCode(t, err, errno.BlockedRelation)
}

func TestClientMsgIDScopedToConversationAndTrimmed(t *testing.T) {
	svc, st, _, clock := newService(t, nil)
	seedSingle(st, 10, 1, 2, 0, clock.Now())
	seedSingle(st, 11, 1, 2, 0, clock.Now())
	r1, err := svc.SendMessage(ctx, &convpb.SendMessageReq{ConversationID: 10, SenderID: 1, ClientMsgID: "same", MsgType: 1, Content: textContent("a")})
	noErr(t, err, "send conv 10")
	r2, err := svc.SendMessage(ctx, &convpb.SendMessageReq{ConversationID: 11, SenderID: 1, ClientMsgID: "same", MsgType: 1, Content: textContent("b")})
	noErr(t, err, "same clientMsgId in another conversation must not collide")
	ckTrue(t, r2.MessageID != r1.MessageID, "cross-conversation reused message id: %d", r1.MessageID)
	replay, err := svc.SendMessage(ctx, &convpb.SendMessageReq{ConversationID: 10, SenderID: 1, ClientMsgID: "same", MsgType: 1, Content: textContent("a")})
	noErr(t, err, "replay in same conversation")
	ckTrue(t, replay.MessageID == r1.MessageID, "replay id=%d want %d", replay.MessageID, r1.MessageID)
	_, err = svc.SendMessage(ctx, &convpb.SendMessageReq{ConversationID: 10, SenderID: 1, ClientMsgID: "   ", MsgType: 1, Content: textContent("x")})
	wantCode(t, err, errno.InvalidParam)
	trimmed, err := svc.SendMessage(ctx, &convpb.SendMessageReq{ConversationID: 10, SenderID: 1, ClientMsgID: " t1 ", MsgType: 1, Content: textContent("x")})
	noErr(t, err, "send trimmed id")
	msg, err := st.FindByClientMsgID(ctx, 10, 1, "t1")
	noErr(t, err, "find trimmed id")
	ckTrue(t, msg.ID == uint64(trimmed.MessageID), "trimmed stored id=%d want %d", msg.ID, trimmed.MessageID)
}

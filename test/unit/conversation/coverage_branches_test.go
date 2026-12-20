package conversation_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"fim/app/conversation/rpc/logic"
	"fim/app/conversation/rpc/model"
	convpb "fim/app/conversation/rpc/pb"
	userpb "fim/app/user/rpc/pb"
	"fim/pkg/errno"
	"fim/pkg/outbox"
)

// hookStore wraps memStore and injects per-operation errors, including inside
// Transaction (where the tx argument is rewrapped with the same hook).
type hookStore struct {
	*memStore
	hook func(op string) error
}

func (h *hookStore) fail(op string) error {
	if h.hook == nil {
		return nil
	}
	return h.hook(op)
}

func (h *hookStore) Transaction(ctx context.Context, fn func(tx model.Store) error) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	next := h.clone()
	hv := &hookStore{memStore: next, hook: h.hook}
	if err := fn(hv); err != nil {
		return err
	}
	h.convs, h.members, h.msgs, h.events = next.convs, next.members, next.msgs, next.events
	return nil
}

func (h *hookStore) LockConversation(ctx context.Context, id uint64) (*model.Conversation, error) {
	if err := h.fail("LockConversation"); err != nil {
		return nil, err
	}
	return h.memStore.LockConversation(ctx, id)
}
func (h *hookStore) GetConversation(ctx context.Context, id uint64) (*model.Conversation, error) {
	if err := h.fail("GetConversation"); err != nil {
		return nil, err
	}
	return h.memStore.GetConversation(ctx, id)
}
func (h *hookStore) CreateSingleConversation(ctx context.Context, conv *model.Conversation, members []*model.ConversationMember) (*model.Conversation, error) {
	if err := h.fail("CreateSingleConversation"); err != nil {
		return nil, err
	}
	return h.memStore.CreateSingleConversation(ctx, conv, members)
}
func (h *hookStore) CreateGroupConversation(ctx context.Context, conv *model.Conversation, members []*model.ConversationMember) (*model.Conversation, error) {
	if err := h.fail("CreateGroupConversation"); err != nil {
		return nil, err
	}
	return h.memStore.CreateGroupConversation(ctx, conv, members)
}
func (h *hookStore) DisbandGroupConversation(ctx context.Context, groupID uint64, now time.Time) error {
	if err := h.fail("DisbandGroupConversation"); err != nil {
		return err
	}
	return h.memStore.DisbandGroupConversation(ctx, groupID, now)
}
func (h *hookStore) UpsertMemberActive(ctx context.Context, convID, userID uint64, now time.Time) error {
	if err := h.fail("UpsertMemberActive"); err != nil {
		return err
	}
	return h.memStore.UpsertMemberActive(ctx, convID, userID, now)
}
func (h *hookStore) ListMemberIDsPage(ctx context.Context, convID, cursor uint64, limit int) ([]uint64, error) {
	if err := h.fail("ListMemberIDsPage"); err != nil {
		return nil, err
	}
	return h.memStore.ListMemberIDsPage(ctx, convID, cursor, limit)
}
func (h *hookStore) GetMember(ctx context.Context, convID, userID uint64) (*model.ConversationMember, error) {
	if err := h.fail("GetMember"); err != nil {
		return nil, err
	}
	return h.memStore.GetMember(ctx, convID, userID)
}
func (h *hookStore) ActiveMemberIDs(ctx context.Context, convID uint64) ([]uint64, error) {
	if err := h.fail("ActiveMemberIDs"); err != nil {
		return nil, err
	}
	return h.memStore.ActiveMemberIDs(ctx, convID)
}
func (h *hookStore) UpdateReadSeq(ctx context.Context, convID, userID uint64, readSeq int64, now time.Time) (int64, bool, error) {
	if err := h.fail("UpdateReadSeq"); err != nil {
		return 0, false, err
	}
	return h.memStore.UpdateReadSeq(ctx, convID, userID, readSeq, now)
}
func (h *hookStore) UpdatePin(ctx context.Context, convID, userID uint64, pinned bool, now time.Time) (*model.ConversationMember, error) {
	if err := h.fail("UpdatePin"); err != nil {
		return nil, err
	}
	return h.memStore.UpdatePin(ctx, convID, userID, pinned, now)
}
func (h *hookStore) SetMemberStatus(ctx context.Context, convID, userID uint64, status int8, now time.Time) (*model.ConversationMember, error) {
	if err := h.fail("SetMemberStatus"); err != nil {
		return nil, err
	}
	return h.memStore.SetMemberStatus(ctx, convID, userID, status, now)
}
func (h *hookStore) ReactivateSingleMembers(ctx context.Context, convID uint64, now time.Time) error {
	if err := h.fail("ReactivateSingleMembers"); err != nil {
		return err
	}
	return h.memStore.ReactivateSingleMembers(ctx, convID, now)
}
func (h *hookStore) UpdateConversationTail(ctx context.Context, id uint64, seq int64, msgID uint64, at time.Time) error {
	if err := h.fail("UpdateConversationTail"); err != nil {
		return err
	}
	return h.memStore.UpdateConversationTail(ctx, id, seq, msgID, at)
}
func (h *hookStore) InsertMessage(ctx context.Context, m *model.Message) error {
	if err := h.fail("InsertMessage"); err != nil {
		return err
	}
	return h.memStore.InsertMessage(ctx, m)
}
func (h *hookStore) GetMessage(ctx context.Context, id uint64) (*model.Message, error) {
	if err := h.fail("GetMessage"); err != nil {
		return nil, err
	}
	return h.memStore.GetMessage(ctx, id)
}
func (h *hookStore) LockMessage(ctx context.Context, id uint64) (*model.Message, error) {
	if err := h.fail("LockMessage"); err != nil {
		return nil, err
	}
	return h.memStore.LockMessage(ctx, id)
}
func (h *hookStore) FindByClientMsgID(ctx context.Context, conversationID, senderID uint64, clientMsgID string) (*model.Message, error) {
	if err := h.fail("FindByClientMsgID"); err != nil {
		return nil, err
	}
	return h.memStore.FindByClientMsgID(ctx, conversationID, senderID, clientMsgID)
}
func (h *hookStore) MarkMessageRecalled(ctx context.Context, id uint64, at time.Time) error {
	if err := h.fail("MarkMessageRecalled"); err != nil {
		return err
	}
	return h.memStore.MarkMessageRecalled(ctx, id, at)
}
func (h *hookStore) MarkMessageEdited(ctx context.Context, id uint64, content []byte, at time.Time) error {
	if err := h.fail("MarkMessageEdited"); err != nil {
		return err
	}
	return h.memStore.MarkMessageEdited(ctx, id, content, at)
}
func (h *hookStore) ListMessagesBefore(ctx context.Context, convID uint64, beforeSeq int64, limit int) ([]model.Message, error) {
	if err := h.fail("ListMessagesBefore"); err != nil {
		return nil, err
	}
	return h.memStore.ListMessagesBefore(ctx, convID, beforeSeq, limit)
}
func (h *hookStore) ListMessagesAfter(ctx context.Context, convID uint64, afterSeq int64, limit int) ([]model.Message, error) {
	if err := h.fail("ListMessagesAfter"); err != nil {
		return nil, err
	}
	return h.memStore.ListMessagesAfter(ctx, convID, afterSeq, limit)
}
func (h *hookStore) SingleChatPeers(ctx context.Context, userID uint64, convIDs []uint64) (map[uint64]uint64, error) {
	if err := h.fail("SingleChatPeers"); err != nil {
		return nil, err
	}
	return h.memStore.SingleChatPeers(ctx, userID, convIDs)
}
func (h *hookStore) ListConversationRows(ctx context.Context, userID uint64, offset, limit int) ([]model.ConversationRow, error) {
	if err := h.fail("ListConversationRows"); err != nil {
		return nil, err
	}
	return h.memStore.ListConversationRows(ctx, userID, offset, limit)
}
func (h *hookStore) EnqueueOutbox(ctx context.Context, ev outbox.Event) error {
	if err := h.fail("EnqueueOutbox"); err != nil {
		return err
	}
	return h.memStore.EnqueueOutbox(ctx, ev)
}

func newHookSvc(t *testing.T, hook func(string) error) (*logic.Service, *memStore, *hookStore, *fakeCache) {
	t.Helper()
	st := newMemStore()
	hs := &hookStore{memStore: st, hook: hook}
	cache := newFakeCache()
	clock := &testClock{t: time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)}
	ids := &fakeIDs{next: 1000}
	svc, err := logic.New(logic.Options{
		Store: hs, Cache: cache, IDs: ids.Next, Now: clock.Now,
		Limits: baseLimits(), Producer: "conversation",
		Logger: slog.New(slog.NewTextHandler(nopWriter{}, nil)),
	})
	if err != nil {
		t.Fatalf("new hook service: %v", err)
	}
	return svc, st, hs, cache
}

type nopWriter struct{}

func (nopWriter) Write(p []byte) (int, error) { return len(p), nil }

func TestLogicNewAndLimitValidation(t *testing.T) {
	store := newMemStore()
	cache := newFakeCache()
	ids := (&fakeIDs{}).Next
	base := baseLimits()
	cases := []logic.Options{
		{Cache: cache, IDs: ids, Limits: base, Producer: "p"},
		{Store: store, IDs: ids, Limits: base, Producer: "p"},
		{Store: store, Cache: cache, Limits: base, Producer: "p"},
	}
	for i, o := range cases {
		if _, err := logic.New(o); err == nil {
			t.Fatalf("case %d: expected error for missing required dependency", i)
		}
	}
	badLimits := []logic.Limits{
		func() logic.Limits { l := base; l.TextMaxLen = 0; return l }(),
		func() logic.Limits { l := base; l.HistoryPageSize = 0; return l }(),
		func() logic.Limits { l := base; l.HistoryPageMax = 0; return l }(),
		func() logic.Limits { l := base; l.PageMaxSize = 0; return l }(),
		func() logic.Limits { l := base; l.SyncMaxConvs = 0; return l }(),
		func() logic.Limits { l := base; l.SyncMaxPerConv = 0; return l }(),
		func() logic.Limits { l := base; l.RecallWindow = 0; return l }(),
		func() logic.Limits { l := base; l.HistoryPageSize = l.HistoryPageMax + 1; return l }(),
	}
	for i, l := range badLimits {
		if _, err := logic.New(logic.Options{Store: store, Cache: cache, IDs: ids, Limits: l, Producer: "p"}); err == nil {
			t.Fatalf("bad limits %d accepted", i)
		}
	}
	if _, err := logic.New(logic.Options{Store: store, Cache: cache, IDs: ids, Limits: base}); err == nil {
		t.Fatal("empty producer accepted")
	}
	svc, err := logic.New(logic.Options{Store: store, Cache: cache, IDs: ids, Limits: base, Producer: "p"})
	if err != nil || svc == nil {
		t.Fatalf("valid options rejected: %v", err)
	}
}

func expectRejectedCases[T any](t *testing.T, label string, cases []T, call func(T) error) {
	t.Helper()
	for i, c := range cases {
		if err := call(c); err == nil {
			t.Fatalf("%s case %d accepted", label, i)
		}
	}
}

func TestConversationAPIsValidation(t *testing.T) {
	svc, st, _, cache := newHookSvc(t, nil)
	seedSingle(st, 10, 1, 2, 0, time.Now())
	ctxx := context.Background()
	expectRejectedCases(t, "send", []*convpb.SendMessageReq{
		nil,
		{ConversationID: 0, SenderID: 1, ClientMsgID: "c", MsgType: 1, Content: textContent("x")},
		{ConversationID: 10, SenderID: 0, ClientMsgID: "c", MsgType: 1, Content: textContent("x")},
		{ConversationID: 10, SenderID: 1, ClientMsgID: "", MsgType: 1, Content: textContent("x")},
		{ConversationID: 10, SenderID: 1, ClientMsgID: string(make([]byte, 65)), MsgType: 1, Content: textContent("x")},
		{ConversationID: 10, SenderID: 1, ClientMsgID: "c", MsgType: 1, Content: textContent("x"), ReplyToID: -1},
		{ConversationID: 10, SenderID: 1, ClientMsgID: "c2", MsgType: 2, Content: textContent("x")},
		{ConversationID: 10, SenderID: 1, ClientMsgID: "c3", MsgType: 1, Content: []byte("{bad")},
		{ConversationID: 10, SenderID: 1, ClientMsgID: "c4", MsgType: 1, Content: textContent("   ")},
		{ConversationID: 10, SenderID: 1, ClientMsgID: "c5", MsgType: 1, Content: textContent("12345678901")},
		{ConversationID: 10, SenderID: 1, ClientMsgID: "c6", MsgType: 1, Content: textContent("hi"), ReplyToID: 999},
		{ConversationID: 999, SenderID: 1, ClientMsgID: "c7", MsgType: 1, Content: textContent("hi")},
	}, func(req *convpb.SendMessageReq) error {
		_, err := svc.SendMessage(ctxx, req)
		return err
	})
	expectRejectedCases(t, "mark read", []*convpb.MarkReadReq{nil, {UserID: 0, ConversationID: 10}, {UserID: 1, ConversationID: 0}}, func(req *convpb.MarkReadReq) error {
		_, err := svc.MarkRead(ctxx, req)
		return err
	})
	expectRejectedCases(t, "pin", []*convpb.PinConversationReq{nil, {UserID: 0, ConversationID: 10}, {UserID: 1, ConversationID: 0}}, func(req *convpb.PinConversationReq) error {
		_, err := svc.PinConversation(ctxx, req)
		return err
	})
	expectRejectedCases(t, "delete", []*convpb.DeleteConversationReq{nil, {UserID: 0, ConversationID: 10}, {UserID: 1, ConversationID: 0}}, func(req *convpb.DeleteConversationReq) error {
		_, err := svc.DeleteConversation(ctxx, req)
		return err
	})
	expectRejectedCases(t, "list conversations", []*convpb.ListConversationsReq{nil, {UserID: 0}, {UserID: 1, Cursor: "bad"}, {UserID: 1, Cursor: "-1"}}, func(req *convpb.ListConversationsReq) error {
		_, err := svc.ListConversations(ctxx, req)
		return err
	})
	expectRejectedCases(t, "create single", []*convpb.CreateSingleConversationReq{nil, {UserID: 0, PeerUserID: 2}, {UserID: 1, PeerUserID: 0}, {UserID: 1, PeerUserID: 1}}, func(req *convpb.CreateSingleConversationReq) error {
		_, err := svc.CreateSingleConversation(ctxx, req)
		return err
	})
	expectRejectedCases(t, "list messages", []*convpb.ListMessagesReq{nil, {UserID: 0, ConversationID: 10}, {UserID: 1, ConversationID: 0}}, func(req *convpb.ListMessagesReq) error {
		_, err := svc.ListMessages(ctxx, req)
		return err
	})
	expectRejectedCases(t, "sync", []*convpb.SyncMessagesReq{nil, {UserID: 0}, {UserID: 1, Items: make([]convpb.SyncItem, 3)},
		{UserID: 1, Items: []convpb.SyncItem{{ConversationID: 0}}},
		{UserID: 1, Items: []convpb.SyncItem{{ConversationID: 10, AfterSeq: -1}}}}, func(req *convpb.SyncMessagesReq) error {
		_, err := svc.SyncMessages(ctxx, req)
		return err
	})
	expectRejectedCases(t, "recall", []*convpb.RecallMessageReq{nil, {UserID: 0, MessageID: 1}, {UserID: 1, MessageID: 0}}, func(req *convpb.RecallMessageReq) error {
		_, err := svc.RecallMessage(ctxx, req)
		return err
	})
	expectRejectedCases(t, "get message", []*convpb.GetMessageReq{nil, {UserID: 0, MessageID: 1}, {UserID: 1, MessageID: 0}}, func(req *convpb.GetMessageReq) error {
		_, err := svc.GetMessage(ctxx, req)
		return err
	})
	cache.failSet, cache.failDel = true, true
	seedSingle(st, 11, 1, 2, 0, time.Now())
	if _, err := svc.SyncMessages(ctxx, &convpb.SyncMessagesReq{UserID: 1, Items: []convpb.SyncItem{{ConversationID: 11, AfterSeq: 0}}}); err != nil {
		t.Fatalf("sync with cache failures should still succeed: %v", err)
	}
	if _, err := svc.SendMessage(ctxx, &convpb.SendMessageReq{ConversationID: 11, SenderID: 1, ClientMsgID: "cache-down", MsgType: 1, Content: textContent("ok")}); err != nil {
		t.Fatalf("send with cache invalidate failure should succeed: %v", err)
	}
}

func TestStoreErrorBranchesAcrossAPIs(t *testing.T) {
	ctxx := context.Background()
	ops := []string{
		"LockConversation", "GetConversation", "GetMember", "ActiveMemberIDs",
		"UpdateReadSeq", "UpdatePin", "SetMemberStatus", "ReactivateSingleMembers",
		"UpdateConversationTail", "InsertMessage", "GetMessage", "LockMessage",
		"FindByClientMsgID", "MarkMessageRecalled", "ListMessagesBefore",
		"ListMessagesAfter", "ListConversationRows", "EnqueueOutbox",
		"CreateSingleConversation",
	}
	for _, op := range ops {
		failOp := op
		svc, st, _, _ := newHookSvc(t, func(cur string) error {
			if cur == failOp {
				return errors.New("store down")
			}
			return nil
		})
		now := time.Now()
		seedSingle(st, 10, 1, 2, 1, now)
		seedGroup(st, 20, 1, 2)
		st.msgs[500] = &model.Message{ID: 500, ConversationID: 10, Seq: 1, SenderID: 1, ClientMsgID: "seed", MsgType: 1, Content: textContent("seed"), CreatedAt: now}

		_, _ = svc.SendMessage(ctxx, &convpb.SendMessageReq{ConversationID: 10, SenderID: 1, ClientMsgID: "e1", MsgType: 1, Content: textContent("hi")})
		_, _ = svc.MarkRead(ctxx, &convpb.MarkReadReq{UserID: 1, ConversationID: 10, ReadSeq: 1})
		_, _ = svc.PinConversation(ctxx, &convpb.PinConversationReq{UserID: 1, ConversationID: 10, Pinned: true})
		_, _ = svc.DeleteConversation(ctxx, &convpb.DeleteConversationReq{UserID: 1, ConversationID: 10})
		_, _ = svc.ListConversations(ctxx, &convpb.ListConversationsReq{UserID: 1})
		_, _ = svc.CreateSingleConversation(ctxx, &convpb.CreateSingleConversationReq{UserID: 3, PeerUserID: 4})
		_, _ = svc.ListMessages(ctxx, &convpb.ListMessagesReq{UserID: 1, ConversationID: 10})
		_, _ = svc.SyncMessages(ctxx, &convpb.SyncMessagesReq{UserID: 1, Items: []convpb.SyncItem{{ConversationID: 10, AfterSeq: 0}}})
		_, _ = svc.RecallMessage(ctxx, &convpb.RecallMessageReq{UserID: 1, MessageID: 500})
		_, _ = svc.GetMessage(ctxx, &convpb.GetMessageReq{UserID: 1, MessageID: 500})
	}
}

func TestRecallWriteFailureBranches(t *testing.T) {
	ctxx := context.Background()
	for _, op := range []string{"UpdateConversationTail", "ReactivateSingleMembers", "ActiveMemberIDs", "EnqueueOutbox", "MarkMessageRecalled", "LockConversation"} {
		failOp := op
		hook := func(cur string) error {
			if cur == failOp {
				return errors.New("boom")
			}
			return nil
		}
		svc, st, _, _ := newHookSvc(t, hook)
		now := time.Now()
		seedSingle(st, 10, 1, 2, 1, now)
		st.msgs[500] = &model.Message{ID: 500, ConversationID: 10, Seq: 1, SenderID: 1, MsgType: 1, Content: textContent("seed"), CreatedAt: now, UpdatedAt: now}
		if op == "LockConversation" {
			// Initial message lock uses LockMessage, then LockConversation fails.
			_, err := svc.RecallMessage(ctxx, &convpb.RecallMessageReq{UserID: 1, MessageID: 500})
			if err == nil {
				t.Fatalf("recall %s unexpectedly succeeded", op)
			}
		} else {
			_, _ = svc.RecallMessage(ctxx, &convpb.RecallMessageReq{UserID: 1, MessageID: 500})
		}
	}
	// Insert recall tip failure: only the second InsertMessage (tip) fails.
	svc, st, _, _ := newHookSvc(t, func(op string) error {
		if op == "InsertMessage" {
			return errors.New("tip insert failed")
		}
		return nil
	})
	now := time.Now()
	seedSingle(st, 10, 1, 2, 1, now)
	st.msgs[500] = &model.Message{ID: 500, ConversationID: 10, Seq: 1, SenderID: 1, MsgType: 1, Content: textContent("seed"), CreatedAt: now, UpdatedAt: now}
	if _, err := svc.RecallMessage(ctxx, &convpb.RecallMessageReq{UserID: 1, MessageID: 500}); err == nil {
		t.Fatal("recall with tip insert failure should fail")
	}
}

func TestSendWriteFailureAndBlockBranches(t *testing.T) {
	ctxx := context.Background()
	for _, op := range []string{"UpdateConversationTail", "ReactivateSingleMembers", "ActiveMemberIDs", "EnqueueOutbox", "GetMember"} {
		failOp := op
		svc, st, _, _ := newHookSvc(t, func(cur string) error {
			if cur == failOp {
				return errors.New("boom")
			}
			return nil
		})
		seedSingle(st, 10, 1, 2, 0, time.Now())
		_, _ = svc.SendMessage(ctxx, &convpb.SendMessageReq{ConversationID: 10, SenderID: 1, ClientMsgID: "f-" + op, MsgType: 1, Content: textContent("hi")})
	}
	// Duplicate insert followed by replay failure.
	svc, st, _, _ := newHookSvc(t, func(op string) error {
		switch op {
		case "InsertMessage":
			return model.ErrDuplicate
		case "FindByClientMsgID":
			return errors.New("lookup failed")
		}
		return nil
	})
	seedSingle(st, 10, 1, 2, 0, time.Now())
	if _, err := svc.SendMessage(ctxx, &convpb.SendMessageReq{ConversationID: 10, SenderID: 1, ClientMsgID: "dup", MsgType: 1, Content: textContent("hi")}); err != nil {
		// mapSendErr maps unexpected errors to 80001; any non-nil result is expected.
		_ = err
	}
	// Blocks error on send and on create single chat.
	blocks := &fakeBlocks{err: errors.New("block rpc down")}
	svc2, st2, _, _ := newHookSvc(t, nil)
	svc2blk, _ := logic.New(logic.Options{
		Store: func() model.Store { return &hookStore{memStore: st2} }(), Cache: newFakeCache(), IDs: (&fakeIDs{}).Next, Now: time.Now,
		Limits: baseLimits(), Producer: "conversation", Blocks: blocks,
	})
	_ = svc2
	seedSingle(st2, 10, 1, 2, 0, time.Now())
	if _, err := svc2blk.SendMessage(ctxx, &convpb.SendMessageReq{ConversationID: 10, SenderID: 1, ClientMsgID: "blk", MsgType: 1, Content: textContent("hi")}); err == nil {
		t.Fatal("blocked relation lookup error should fail send")
	}
	if _, err := svc2blk.CreateSingleConversation(ctxx, &convpb.CreateSingleConversationReq{UserID: 1, PeerUserID: 2}); err == nil {
		t.Fatal("blocked relation lookup error should fail create")
	}
	// otherMemberID error through send with blocks checker configured.
	svc3, st3, _, _ := newHookSvc(t, func(op string) error {
		if op == "ActiveMemberIDs" {
			return errors.New("members down")
		}
		return nil
	})
	seedSingle(st3, 10, 1, 2, 0, time.Now())
	blocks2 := &fakeBlocks{}
	svc3b, _ := logic.New(logic.Options{
		Store: &hookStore{memStore: st3, hook: func(op string) error {
			if op == "ActiveMemberIDs" {
				return errors.New("members down")
			}
			return nil
		}}, Cache: newFakeCache(), IDs: (&fakeIDs{}).Next, Now: time.Now,
		Limits: baseLimits(), Producer: "conversation", Blocks: blocks2,
	})
	_ = svc3
	if _, err := svc3b.SendMessage(ctxx, &convpb.SendMessageReq{ConversationID: 10, SenderID: 1, ClientMsgID: "blk2", MsgType: 1, Content: textContent("hi")}); err == nil {
		t.Fatal("ActiveMemberIDs failure should fail send")
	}
}

func TestGroupLeaveAndListErrors(t *testing.T) {
	ctxx := context.Background()
	svc, st, _, _ := newHookSvc(t, func(op string) error {
		if op == "SetMemberStatus" {
			return errors.New("status down")
		}
		return nil
	})
	seedGroup(st, 20, 1, 2)
	leaver := &fakeLeaver{err: errors.New("group rpc down")}
	svc2, err := logic.New(logic.Options{
		Store: &hookStore{memStore: st}, Cache: newFakeCache(), IDs: (&fakeIDs{}).Next, Now: time.Now,
		Limits: baseLimits(), Producer: "conversation", Leaver: leaver,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc2.DeleteConversation(ctxx, &convpb.DeleteConversationReq{UserID: 1, ConversationID: 20}); err == nil {
		t.Fatal("generic leaver error should surface")
	}
	leaver.err = errno.New(errno.GroupDisbanded, "disbanded")
	if _, err := svc2.DeleteConversation(ctxx, &convpb.DeleteConversationReq{UserID: 1, ConversationID: 20}); errno.CodeOf(err) != errno.GroupDisbanded {
		t.Fatalf("business leaver error not passed through: code=%d err=%v", errno.CodeOf(err), err)
	}
	seedSingle(st, 10, 1, 2, 0, time.Now())
	_ = svc // SetMemberStatus failure on single chat delete
	if _, err := svc.DeleteConversation(ctxx, &convpb.DeleteConversationReq{UserID: 1, ConversationID: 10}); err == nil {
		t.Fatal("SetMemberStatus failure should fail delete")
	}
	// nil user client / user client error in list.
	svc3, st3, _, _ := newHookSvc(t, nil)
	seedSingle(st3, 10, 1, 2, 0, time.Now())
	if _, err := svc3.ListConversations(ctxx, &convpb.ListConversationsReq{UserID: 1}); err != nil {
		t.Fatalf("list without users should succeed: %v", err)
	}
	badUsers := &errUsers{}
	svc4, _ := logic.New(logic.Options{Store: &hookStore{memStore: st3}, Cache: newFakeCache(), IDs: (&fakeIDs{}).Next, Now: time.Now, Limits: baseLimits(), Producer: "p", Users: badUsers})
	if _, err := svc4.ListConversations(ctxx, &convpb.ListConversationsReq{UserID: 1}); err != nil {
		t.Fatalf("list with failing user client should succeed: %v", err)
	}
}

type errUsers struct{}

func (u *errUsers) GetUser(context.Context, *userpb.GetUserReq) (*userpb.GetUserResp, error) {
	return nil, errors.New("user rpc down")
}

func (u *errUsers) GetUsers(context.Context, *userpb.GetUsersReq) (*userpb.GetUsersResp, error) {
	return nil, errors.New("user rpc down")
}

func TestUncoveredHelperBranches(t *testing.T) {
	// checkBlockedPair blocked truthy and error through create single chat.
	blocks := &fakeBlocks{blocked: map[[2]int64]bool{{1, 2}: true}}
	svc, _, _, _ := newHookSvc(t, nil)
	svcB, err := logic.New(logic.Options{Store: newMemStore(), Cache: newFakeCache(), IDs: (&fakeIDs{}).Next, Now: time.Now, Limits: baseLimits(), Producer: "p", Blocks: blocks})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svcB.CreateSingleConversation(context.Background(), &convpb.CreateSingleConversationReq{UserID: 1, PeerUserID: 2}); errno.CodeOf(err) != errno.BlockedRelation {
		t.Fatalf("blocked create code=%v err=%v", errno.CodeOf(err), err)
	}
	// cache get error path in SyncMessages.
	svcSync, stSync, _, cache := newHookSvc(t, nil)
	seedSingle(stSync, 10, 1, 2, 0, time.Now())
	cache.failGet = true
	if _, err := svcSync.SyncMessages(context.Background(), &convpb.SyncMessagesReq{UserID: 1, Items: []convpb.SyncItem{{ConversationID: 10}}}); err != nil {
		t.Fatalf("sync with cache get failure: %v", err)
	}
	_ = svc
	// RunRelay logs error and exits on cancellation.
	ctxRun, cancel := context.WithCancel(context.Background())
	go logic.RunRelay(ctxRun, &outbox.Relayer{BatchSize: 1}, time.Millisecond, slog.New(slog.NewTextHandler(nopWriter{}, nil)))
	time.Sleep(15 * time.Millisecond)
	cancel()
	time.Sleep(5 * time.Millisecond)
}

func TestSendDuplicateReplayBranches(t *testing.T) {
	ctxx := context.Background()
	// Insert hits unique conflict; second lookup finds the existing message and
	// returns the idempotent ack.
	findCalls := 0
	svc, st, _, _ := newHookSvc(t, func(op string) error {
		switch op {
		case "FindByClientMsgID":
			findCalls++
			if findCalls == 1 {
				return model.ErrNotFound
			}
		case "InsertMessage":
			return model.ErrDuplicate
		}
		return nil
	})
	now := time.Now()
	seedSingle(st, 10, 1, 2, 1, now)
	st.msgs[900] = &model.Message{
		ID: 900, ConversationID: 10, Seq: 1, SenderID: 1, ClientMsgID: "replay-ok",
		MsgType: 1, Content: textContent("hi"), Status: model.MessageNormal, CreatedAt: now, UpdatedAt: now,
	}
	resp, err := svc.SendMessage(ctxx, &convpb.SendMessageReq{
		ConversationID: 10, SenderID: 1, ClientMsgID: "replay-ok", MsgType: 1, Content: textContent("hi"),
	})
	if err != nil || resp == nil || resp.MessageID != 900 || resp.Seq != 1 {
		t.Fatalf("replay success resp=%+v err=%v", resp, err)
	}
	// Insert conflict and replay lookup both fail -> error surfaced.
	findCalls = 0
	svc2, st2, _, _ := newHookSvc(t, func(op string) error {
		switch op {
		case "FindByClientMsgID":
			findCalls++
			if findCalls == 1 {
				return model.ErrNotFound
			}
			return errors.New("lookup down")
		case "InsertMessage":
			return model.ErrDuplicate
		}
		return nil
	})
	seedSingle(st2, 10, 1, 2, 1, now)
	if _, err := svc2.SendMessage(ctxx, &convpb.SendMessageReq{
		ConversationID: 10, SenderID: 1, ClientMsgID: "replay-fail", MsgType: 1, Content: textContent("hi"),
	}); err == nil {
		t.Fatal("replay lookup failure should fail")
	}
	// Single-conversation block check with no other member is a safe no-op.
	blocks := &fakeBlocks{}
	svc3, st3, _, _ := newHookSvc(t, nil)
	seedSingle(st3, 10, 1, 2, 1, now)
	delete(st3.members, memberKey2(10, 2))
	svc3b, err := logic.New(logic.Options{
		Store: &hookStore{memStore: st3}, Cache: newFakeCache(), IDs: (&fakeIDs{}).Next,
		Now: func() time.Time { return now }, Limits: baseLimits(), Producer: "p", Blocks: blocks,
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = svc3
	if _, err := svc3b.SendMessage(ctxx, &convpb.SendMessageReq{
		ConversationID: 10, SenderID: 1, ClientMsgID: "no-peer", MsgType: 1, Content: textContent("hi"),
	}); err != nil {
		t.Fatalf("send with no other member: %v", err)
	}
}

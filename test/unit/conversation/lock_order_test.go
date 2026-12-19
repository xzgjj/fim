package conversation_test

import (
	"context"
	"testing"
	"time"

	"fim/app/conversation/rpc/model"
	convpb "fim/app/conversation/rpc/pb"
)

func containsOp(ops []string, want string) bool {
	for _, op := range ops {
		if op == want {
			return true
		}
	}
	return false
}

func indexOp(ops []string, want string) int {
	for i, op := range ops {
		if op == want {
			return i
		}
	}
	return -1
}

func TestReadAndPinAvoidConversationRowLock(t *testing.T) {
	ctx := context.Background()
	var ops []string
	svc, st, _, _ := newHookSvc(t, func(op string) error {
		ops = append(ops, op)
		return nil
	})
	seedSingle(st, 10, 1, 2, 3, time.Now())

	if _, err := svc.MarkRead(ctx, &convpb.MarkReadReq{UserID: 1, ConversationID: 10, ReadSeq: 2}); err != nil {
		t.Fatalf("MarkRead: %v", err)
	}
	if containsOp(ops, "LockConversation") {
		t.Fatalf("MarkRead must not lock conversation row: %v", ops)
	}
	if !containsOp(ops, "GetConversation") {
		t.Fatalf("MarkRead should read conversation without locking: %v", ops)
	}

	ops = nil
	if _, err := svc.PinConversation(ctx, &convpb.PinConversationReq{UserID: 1, ConversationID: 10, Pinned: true}); err != nil {
		t.Fatalf("PinConversation: %v", err)
	}
	if containsOp(ops, "LockConversation") {
		t.Fatalf("PinConversation must not lock conversation row: %v", ops)
	}
	if containsOp(ops, "ActiveMemberIDs") {
		t.Fatalf("PinConversation only affects caller, no member fan-out needed: %v", ops)
	}
}

func TestRecallLocksConversationBeforeMessage(t *testing.T) {
	ctx := context.Background()
	var ops []string
	svc, st, _, _ := newHookSvc(t, func(op string) error {
		ops = append(ops, op)
		return nil
	})
	now := time.Now()
	seedSingle(st, 10, 1, 2, 1, now)
	st.msgs[500] = &model.Message{
		ID: 500, ConversationID: 10, Seq: 1, SenderID: 1, MsgType: 1,
		Content: textContent("seed"), CreatedAt: now, UpdatedAt: now,
	}

	if _, err := svc.RecallMessage(ctx, &convpb.RecallMessageReq{UserID: 2, MessageID: 500}); err == nil {
		t.Fatal("non-owner recall should fail")
	}
	if containsOp(ops, "LockConversation") || containsOp(ops, "LockMessage") {
		t.Fatalf("non-owner recall must reject before taking write locks: %v", ops)
	}
	ops = nil
	if _, err := svc.RecallMessage(ctx, &convpb.RecallMessageReq{UserID: 1, MessageID: 500}); err != nil {
		t.Fatalf("RecallMessage: %v", err)
	}
	readIdx := indexOp(ops, "GetMessage")
	convIdx := indexOp(ops, "LockConversation")
	msgIdx := indexOp(ops, "LockMessage")
	if readIdx < 0 || convIdx < 0 || msgIdx < 0 {
		t.Fatalf("recall missing expected operations: %v", ops)
	}
	if !(readIdx < convIdx && convIdx < msgIdx) {
		t.Fatalf("recall lock order must be GetMessage -> LockConversation -> LockMessage: %v", ops)
	}
}

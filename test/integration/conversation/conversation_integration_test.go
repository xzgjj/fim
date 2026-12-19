//go:build integration

package conversation_integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"fim/app/conversation/rpc/logic"
	"fim/app/conversation/rpc/model"
	convpb "fim/app/conversation/rpc/pb"
	"fim/pkg/errno"
	"fim/pkg/imdto"
	"fim/pkg/outbox"
)

func TestIntegrationSendIdempotentConcurrentSeqAndOutbox(t *testing.T) {
	fx := newServiceFixture(t, nil)
	ctx := context.Background()
	convID := createSingle(t, fx.svc, 1, 2)
	again := createSingle(t, fx.svc, 2, 1)
	mustTrue(t, again == convID, "single conversation not idempotent: %d vs %d", again, convID)

	const workers = 8
	type sendResult struct {
		clientID string
		resp     *convpb.SendMessageResp
	}
	content := textBody(t, "hello")
	var wg sync.WaitGroup
	results := make(chan sendResult, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			resp, err := fx.svc.SendMessage(ctx, &convpb.SendMessageReq{
				ConversationID: convID, SenderID: 1,
				ClientMsgID: fmt.Sprintf("c-%d", i), MsgType: 1,
				Content: content,
			})
			if err != nil {
				errs <- err
				return
			}
			results <- sendResult{clientID: fmt.Sprintf("c-%d", i), resp: resp}
		}(i)
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent send: %v", err)
	}
	seen := map[int64]bool{}
	var first *convpb.SendMessageResp
	for result := range results {
		mustTrue(t, !seen[result.resp.Seq], "duplicate seq %d", result.resp.Seq)
		seen[result.resp.Seq] = true
		if result.clientID == "c-0" {
			first = result.resp
		}
	}
	mustTrue(t, first != nil, "missing c-0 response")
	mustTrue(t, len(seen) == workers, "seq count=%d want %d", len(seen), workers)
	for seq := int64(1); seq <= workers; seq++ {
		mustTrue(t, seen[seq], "missing seq %d in %v", seq, seen)
	}

	// Resend one clientMsgId: same message id and seq, no new DB rows/events.
	replay, err := fx.svc.SendMessage(ctx, &convpb.SendMessageReq{
		ConversationID: convID, SenderID: 1,
		ClientMsgID: "c-0", MsgType: 1, Content: textBody(t, "hello"),
	})
	mustNoErr(t, err, "replay send")
	mustTrue(t, replay.Seq == first.Seq && replay.MessageID == first.MessageID, "replay=%+v first=%+v", replay, first)
	mustTrue(t, countRows(t, fx, &model.Message{}) == workers, "message count after replay")
	mustTrue(t, countOutbox(t, fx, logic.TopicIMMessage, convID) == workers, "outbox count after replay")

	// Same clientMsgId from a different sender is a separate idempotency key.
	otherSender := sendText(t, fx.svc, convID, 2, "c-0", "other sender")
	mustTrue(t, otherSender.Seq == workers+1, "other sender seq=%d", otherSender.Seq)

	// Validation failure rolls back without leaving messages or outbox rows.
	beforeMsgs := countRows(t, fx, &model.Message{})
	beforeEvents := countOutbox(t, fx, logic.TopicIMMessage, convID)
	_, err = fx.svc.SendMessage(ctx, &convpb.SendMessageReq{
		ConversationID: convID, SenderID: 1, ClientMsgID: "too-long",
		MsgType: 1, Content: textBody(t, "123456789012345678901"),
	})
	mustCode(t, err, errno.InvalidParam)
	_, err = fx.svc.SendMessage(ctx, &convpb.SendMessageReq{
		ConversationID: convID, SenderID: 99, ClientMsgID: "non-member",
		MsgType: 1, Content: textBody(t, "x"),
	})
	mustCode(t, err, errno.NotConversationMember)
	_, err = fx.svc.SendMessage(ctx, &convpb.SendMessageReq{
		ConversationID: 987654321, SenderID: 1, ClientMsgID: "missing-conv",
		MsgType: 1, Content: textBody(t, "x"),
	})
	mustCode(t, err, errno.ConversationNotFound)
	mustTrue(t, countRows(t, fx, &model.Message{}) == beforeMsgs, "failed sends changed message count")
	mustTrue(t, countOutbox(t, fx, logic.TopicIMMessage, convID) == beforeEvents, "failed sends changed outbox count")

	// Verify the persisted outbox envelope carries the message payload.
	var row outbox.Row
	mustNoErr(t, fx.db.Where("topic = ? AND msg_key = ?", logic.TopicIMMessage, fmt.Sprint(convID)).
		Order("id DESC").First(&row).Error, "load outbox row")
	var env map[string]any
	mustNoErr(t, json.Unmarshal(row.Payload, &env), "decode outbox envelope")
	mustTrue(t, env["eventType"] == "message.created", "eventType=%v", env["eventType"])
	payload, ok := env["payload"].(map[string]any)
	mustTrue(t, ok && payload["conversationId"].(float64) == float64(convID), "payload=%v", env["payload"])

	// A second conversation allocates its own independent seq stream.
	conv2 := createSingle(t, fx.svc, 1, 3)
	s1 := sendText(t, fx.svc, conv2, 1, "conv2-1", "a")
	s2 := sendText(t, fx.svc, conv2, 1, "conv2-2", "b")
	mustTrue(t, s1.Seq == 1 && s2.Seq == 2, "conv2 seqs=%d,%d", s1.Seq, s2.Seq)
}

func seedMessages(t *testing.T, fx *serviceFixture, convID int64, count int) []*convpb.SendMessageResp {
	t.Helper()
	out := make([]*convpb.SendMessageResp, 0, count)
	for i := 1; i <= count; i++ {
		out = append(out, sendText(t, fx.svc, convID, 1,
			fmt.Sprintf("m%d", i), fmt.Sprintf("msg-%d", i)))
	}
	return out
}

func mustSeqs(t *testing.T, msgs []imdto.MessageDTO, want ...int64) {
	t.Helper()
	if len(msgs) != len(want) {
		t.Fatalf("message count=%d want=%d", len(msgs), len(want))
	}
	for i, seq := range want {
		if msgs[i].Seq != seq {
			t.Fatalf("message[%d] seq=%d want %d (all=%v)", i, msgs[i].Seq, seq, msgs)
		}
	}
}

func TestIntegrationHistoryAndSync(t *testing.T) {
	fx := newServiceFixture(t, nil)
	ctx := context.Background()
	conv1 := createSingle(t, fx.svc, 1, 2)
	conv2 := createSingle(t, fx.svc, 1, 3)
	seedMessages(t, fx, conv1, 4)

	page, err := fx.svc.ListMessages(ctx, &convpb.ListMessagesReq{UserID: 1, ConversationID: conv1, Limit: 2})
	mustNoErr(t, err, "ListMessages page 1")
	mustTrue(t, len(page.Items) == 2, "page1 items=%d", len(page.Items))
	mustTrue(t, page.HasMore, "page1 hasMore=false")
	mustTrue(t, page.NextCursor == 3, "page1 cursor=%d", page.NextCursor)
	mustSeqs(t, page.Items, 4, 3)
	page2, err := fx.svc.ListMessages(ctx, &convpb.ListMessagesReq{
		UserID: 1, ConversationID: conv1, BeforeSeq: page.NextCursor, Limit: 2,
	})
	mustNoErr(t, err, "ListMessages page 2")
	mustTrue(t, len(page2.Items) == 2, "page2 items=%d", len(page2.Items))
	mustTrue(t, !page2.HasMore, "page2 hasMore=true")
	mustTrue(t, page2.NextCursor == 1, "page2 cursor=%d", page2.NextCursor)
	mustSeqs(t, page2.Items, 2, 1)
	clamped, err := fx.svc.ListMessages(ctx, &convpb.ListMessagesReq{UserID: 1, ConversationID: conv1, Limit: 99})
	mustNoErr(t, err, "ListMessages clamped")
	mustTrue(t, len(clamped.Items) == 3, "clamped items=%d", len(clamped.Items))
	mustTrue(t, clamped.HasMore, "clamped hasMore=false")
	_, err = fx.svc.ListMessages(ctx, &convpb.ListMessagesReq{UserID: 99, ConversationID: conv1})
	mustCode(t, err, errno.NotConversationMember)
	_, err = fx.svc.ListMessages(ctx, &convpb.ListMessagesReq{UserID: 1, ConversationID: 987654321})
	mustCode(t, err, errno.ConversationNotFound)

	syncResp, err := fx.svc.SyncMessages(ctx, &convpb.SyncMessagesReq{
		UserID: 1, Items: []convpb.SyncItem{{ConversationID: conv1, AfterSeq: 0, Limit: 99}},
	})
	mustNoErr(t, err, "SyncMessages first batch")
	mustTrue(t, len(syncResp.Results) == 1, "sync results=%d", len(syncResp.Results))
	first := syncResp.Results[0]
	mustTrue(t, len(first.Messages) == 2, "sync first items=%d", len(first.Messages))
	mustTrue(t, first.HasMore, "sync first hasMore=false")
	mustTrue(t, first.LastSeq == 4, "sync first lastSeq=%d", first.LastSeq)
	mustSeqs(t, first.Messages, 1, 2)
	next, err := fx.svc.SyncMessages(ctx, &convpb.SyncMessagesReq{
		UserID: 1, Items: []convpb.SyncItem{{ConversationID: conv1, AfterSeq: 2, Limit: 2}},
	})
	mustNoErr(t, err, "SyncMessages second batch")
	second := next.Results[0]
	mustTrue(t, len(second.Messages) == 2, "sync second items=%d", len(second.Messages))
	mustTrue(t, !second.HasMore, "sync second hasMore=true")
	mustSeqs(t, second.Messages, 3, 4)
	member, err := fx.store.GetMember(ctx, uint64(conv1), 1)
	mustNoErr(t, err, "GetMember after sync")
	mustTrue(t, member.ReadSeq == 0, "sync must not advance read_seq, got %d", member.ReadSeq)
	_, err = fx.svc.SyncMessages(ctx, &convpb.SyncMessagesReq{
		UserID: 1, Items: []convpb.SyncItem{{ConversationID: conv1}, {ConversationID: conv2}, {ConversationID: conv1}},
	})
	mustCode(t, err, errno.InvalidParam)
}

func TestIntegrationMessageEdit(t *testing.T) {
	fx := newServiceFixture(t, nil)
	ctx := context.Background()
	conv1 := createSingle(t, fx.svc, 1, 2)
	sent := seedMessages(t, fx, conv1, 2)

	convBefore, err := fx.store.GetConversation(ctx, uint64(conv1))
	mustNoErr(t, err, "GetConversation before edit")
	edited, err := fx.svc.EditMessage(ctx, &convpb.EditMessageReq{
		UserID: 1, MessageID: sent[0].MessageID, Content: textBody(t, "edited"),
	})
	mustNoErr(t, err, "EditMessage")
	mustTrue(t, edited.Message != nil && edited.EditedAt != 0 && string(edited.Message.Content) == `{"text":"edited"}`,
		"edit resp=%+v", edited)

	stored, err := fx.store.GetMessage(ctx, uint64(sent[0].MessageID))
	mustNoErr(t, err, "GetMessage edited")
	// MySQL JSON columns return canonical text with spaces, so compare semantically.
	var storedBody struct {
		Text string `json:"text"`
	}
	mustNoErr(t, json.Unmarshal(stored.Content, &storedBody), "decode stored edited content")
	mustTrue(t, stored.EditedAt != nil && storedBody.Text == "edited", "stored=%+v", stored)
	fetched, err := fx.svc.GetMessage(ctx, &convpb.GetMessageReq{UserID: 2, MessageID: sent[0].MessageID})
	mustNoErr(t, err, "GetMessage DTO")
	mustTrue(t, fetched.Message.EditedAt == edited.EditedAt, "DTO editedAt=%d want %d", fetched.Message.EditedAt, edited.EditedAt)

	convAfter, err := fx.store.GetConversation(ctx, uint64(conv1))
	mustNoErr(t, err, "GetConversation after edit")
	mustTrue(t, convAfter.LastSeq == convBefore.LastSeq && convAfter.LastMessageID == convBefore.LastMessageID,
		"edit changed tail: before=%+v after=%+v", convBefore, convAfter)
	mustTrue(t, countOutbox(t, fx, logic.TopicIMEvent, conv1) == 1, "edit outbox count")

	_, err = fx.svc.EditMessage(ctx, &convpb.EditMessageReq{
		UserID: 2, MessageID: sent[0].MessageID, Content: textBody(t, "hijack"),
	})
	mustCode(t, err, errno.EditNotAllowed)

	fx.clock.advance(3 * time.Minute)
	_, err = fx.svc.EditMessage(ctx, &convpb.EditMessageReq{
		UserID: 1, MessageID: sent[1].MessageID, Content: textBody(t, "late"),
	})
	mustCode(t, err, errno.EditExpired)
}

func TestIntegrationReplyRecallAndRead(t *testing.T) {
	fx := newServiceFixture(t, nil)
	ctx := context.Background()
	conv1 := createSingle(t, fx.svc, 1, 2)
	conv2 := createSingle(t, fx.svc, 1, 3)
	sent := seedMessages(t, fx, conv1, 4)

	reply := sendTextReply(t, fx.svc, conv1, 2, "reply-1", "reply", sent[0].MessageID)
	mustTrue(t, reply.Seq == 5, "reply seq=%d", reply.Seq)
	_, err := fx.svc.SendMessage(ctx, &convpb.SendMessageReq{
		ConversationID: conv2, SenderID: 1, ClientMsgID: "cross-reply", MsgType: 1,
		Content: textBody(t, "cross"), ReplyToID: sent[0].MessageID,
	})
	mustCode(t, err, errno.MessageNotFound)
	_, err = fx.svc.SendMessage(ctx, &convpb.SendMessageReq{
		ConversationID: conv1, SenderID: 1, ClientMsgID: "missing-reply", MsgType: 1,
		Content: textBody(t, "missing"), ReplyToID: 987654321,
	})
	mustCode(t, err, errno.MessageNotFound)

	_, err = fx.svc.RecallMessage(ctx, &convpb.RecallMessageReq{UserID: 2, MessageID: sent[0].MessageID})
	mustCode(t, err, errno.RecallExpired)
	recalled, err := fx.svc.RecallMessage(ctx, &convpb.RecallMessageReq{UserID: 1, MessageID: sent[0].MessageID})
	mustNoErr(t, err, "RecallMessage")
	mustTrue(t, recalled.ConversationID == conv1, "recall conversation=%d", recalled.ConversationID)
	mustTrue(t, recalled.MessageID == sent[0].MessageID, "recall message=%d", recalled.MessageID)
	mustTrue(t, recalled.RecalledAt != 0, "recall timestamp missing")
	orig, err := fx.store.GetMessage(ctx, uint64(sent[0].MessageID))
	mustNoErr(t, err, "GetMessage original")
	mustTrue(t, orig.Status == model.MessageRecalled, "original status=%d", orig.Status)
	mustTrue(t, orig.RecalledAt != nil, "original recalled_at missing")
	mustTrue(t, string(orig.Content) == model.RecalledContentJSON, "recalled content=%q want placeholder", string(orig.Content))
	conv, err := fx.store.GetConversation(ctx, uint64(conv1))
	mustNoErr(t, err, "GetConversation tail")
	mustTrue(t, conv.LastSeq == 6, "tail seq=%d want 6", conv.LastSeq)
	tip, err := fx.svc.GetMessage(ctx, &convpb.GetMessageReq{UserID: 2, MessageID: int64(conv.LastMessageID)})
	mustNoErr(t, err, "GetMessage recall tip")
	mustTrue(t, tip.Message.MsgType == int32(model.MsgTypeRecall), "tip msgType=%d", tip.Message.MsgType)
	mustTrue(t, tip.Message.Seq == 6, "tip seq=%d", tip.Message.Seq)
	mustTrue(t, countOutbox(t, fx, logic.TopicIMEvent, conv1) == 1, "recall outbox count")

	msgsBefore := countRows(t, fx, &model.Message{})
	again, err := fx.svc.RecallMessage(ctx, &convpb.RecallMessageReq{UserID: 1, MessageID: sent[0].MessageID})
	mustNoErr(t, err, "idempotent RecallMessage")
	mustTrue(t, again.RecalledAt == recalled.RecalledAt, "recalledAt changed: %d vs %d", again.RecalledAt, recalled.RecalledAt)
	mustTrue(t, countRows(t, fx, &model.Message{}) == msgsBefore, "idempotent recall inserted rows")
	mustTrue(t, countOutbox(t, fx, logic.TopicIMEvent, conv1) == 1, "idempotent recall added event")

	fx.clock.advance(3 * time.Minute)
	_, err = fx.svc.RecallMessage(ctx, &convpb.RecallMessageReq{UserID: 1, MessageID: sent[1].MessageID})
	mustCode(t, err, errno.RecallExpired)

	read, err := fx.svc.MarkRead(ctx, &convpb.MarkReadReq{UserID: 1, ConversationID: conv1, ReadSeq: 99})
	mustNoErr(t, err, "MarkRead clamp")
	mustTrue(t, read.ReadSeq == 6, "readSeq=%d want 6", read.ReadSeq)
	member, err := fx.store.GetMember(ctx, uint64(conv1), 1)
	mustNoErr(t, err, "member read seq")
	mustTrue(t, member.ReadSeq == 6, "stored readSeq=%d", member.ReadSeq)
	readAgain, err := fx.svc.MarkRead(ctx, &convpb.MarkReadReq{UserID: 1, ConversationID: conv1, ReadSeq: 2})
	mustNoErr(t, err, "MarkRead lower")
	mustTrue(t, readAgain.ReadSeq == 6, "readSeq rolled back to %d", readAgain.ReadSeq)
	mustTrue(t, countOutbox(t, fx, logic.TopicIMEvent, conv1) == 2, "read event should be written once")
	_, err = fx.svc.MarkRead(ctx, &convpb.MarkReadReq{UserID: 99, ConversationID: conv1, ReadSeq: 1})
	mustCode(t, err, errno.NotConversationMember)
	_, err = fx.svc.MarkRead(ctx, &convpb.MarkReadReq{UserID: 1, ConversationID: 987654321, ReadSeq: 1})
	mustCode(t, err, errno.ConversationNotFound)
}

func TestIntegrationGetMessage(t *testing.T) {
	fx := newServiceFixture(t, nil)
	ctx := context.Background()
	conv1 := createSingle(t, fx.svc, 1, 2)
	sent := seedMessages(t, fx, conv1, 1)
	gotMsg, err := fx.svc.GetMessage(ctx, &convpb.GetMessageReq{UserID: 2, MessageID: sent[0].MessageID})
	mustNoErr(t, err, "GetMessage member")
	mustTrue(t, gotMsg.Message.ID == sent[0].MessageID, "gotMsg id=%d", gotMsg.Message.ID)
	mustTrue(t, gotMsg.Message.Seq == 1, "gotMsg seq=%d", gotMsg.Message.Seq)
	_, err = fx.svc.GetMessage(ctx, &convpb.GetMessageReq{UserID: 99, MessageID: sent[0].MessageID})
	mustCode(t, err, errno.NotConversationMember)
	_, err = fx.svc.GetMessage(ctx, &convpb.GetMessageReq{UserID: 1, MessageID: 987654321})
	mustCode(t, err, errno.MessageNotFound)
}

func TestIntegrationConversationListPinDeleteAndUnread(t *testing.T) {
	fx := newServiceFixture(t, nil)
	ctx := context.Background()
	conv1 := createSingle(t, fx.svc, 1, 2)
	fx.clock.advance(time.Hour)
	conv2 := createSingle(t, fx.svc, 1, 3)
	fx.clock.advance(time.Hour)
	conv3 := createSingle(t, fx.svc, 1, 4)
	sendText(t, fx.svc, conv1, 2, "c1", "one")
	fx.clock.advance(time.Hour)
	sendText(t, fx.svc, conv2, 3, "c2", "two")
	fx.clock.advance(time.Hour)
	sendText(t, fx.svc, conv3, 4, "c3", "three")

	list, err := fx.svc.ListConversations(ctx, &convpb.ListConversationsReq{UserID: 1})
	mustNoErr(t, err, "ListConversations initial")
	mustTrue(t, len(list.Items) == 2 && list.HasMore && list.NextCursor == "2", "list page=%+v", list)
	mustTrue(t, list.Items[0].ID == conv3 && list.Items[1].ID == conv2, "initial order=%v", convIDs(list.Items))
	page2, err := fx.svc.ListConversations(ctx, &convpb.ListConversationsReq{UserID: 1, Cursor: list.NextCursor})
	mustNoErr(t, err, "ListConversations page 2")
	mustTrue(t, len(page2.Items) == 1 && page2.Items[0].ID == conv1, "page2=%v", convIDs(page2.Items))
	mustTrue(t, page2.Items[0].UnreadCount == 1, "unread=%d want 1", page2.Items[0].UnreadCount)

	pin, err := fx.svc.PinConversation(ctx, &convpb.PinConversationReq{UserID: 1, ConversationID: conv1, Pinned: true})
	mustNoErr(t, err, "PinConversation true")
	mustTrue(t, pin.Pinned && pin.PinnedAt != 0, "pin=%+v", pin)
	list, err = fx.svc.ListConversations(ctx, &convpb.ListConversationsReq{UserID: 1, Limit: 2})
	mustNoErr(t, err, "ListConversations pinned")
	mustTrue(t, len(list.Items) == 2 && list.Items[0].ID == conv1 && list.Items[1].ID == conv3, "pinned order=%v", convIDs(list.Items))
	_, err = fx.svc.PinConversation(ctx, &convpb.PinConversationReq{UserID: 99, ConversationID: conv1, Pinned: true})
	mustCode(t, err, errno.NotConversationMember)
	unpin, err := fx.svc.PinConversation(ctx, &convpb.PinConversationReq{UserID: 1, ConversationID: conv1, Pinned: false})
	mustNoErr(t, err, "PinConversation false")
	mustTrue(t, !unpin.Pinned && unpin.PinnedAt == 0, "unpin=%+v", unpin)
	list, err = fx.svc.ListConversations(ctx, &convpb.ListConversationsReq{UserID: 1})
	mustNoErr(t, err, "ListConversations unpinned")
	mustTrue(t, len(list.Items) == 2 && list.Items[0].ID == conv3 && list.Items[1].ID == conv2, "unpinned order=%v", convIDs(list.Items))

	_, err = fx.svc.DeleteConversation(ctx, &convpb.DeleteConversationReq{UserID: 1, ConversationID: conv2})
	mustNoErr(t, err, "DeleteConversation")
	hidden, err := fx.store.GetMember(ctx, uint64(conv2), 1)
	mustNoErr(t, err, "member1 after delete")
	mustTrue(t, hidden.Status == model.MemberLeft, "member1 status=%d", hidden.Status)
	peer, err := fx.store.GetMember(ctx, uint64(conv2), 3)
	mustNoErr(t, err, "member3 after delete")
	mustTrue(t, peer.Status == model.MemberActive, "peer status=%d", peer.Status)
	peerList, err := fx.svc.ListConversations(ctx, &convpb.ListConversationsReq{UserID: 3})
	mustNoErr(t, err, "peer list after delete")
	mustTrue(t, len(peerList.Items) == 1 && peerList.Items[0].ID == conv2, "peer list=%v", convIDs(peerList.Items))
	_, err = fx.svc.DeleteConversation(ctx, &convpb.DeleteConversationReq{UserID: 99, ConversationID: conv2})
	mustCode(t, err, errno.NotConversationMember)

	fx.clock.advance(time.Hour)
	sendText(t, fx.svc, conv2, 3, "c2-new", "ping")
	restored, err := fx.store.GetMember(ctx, uint64(conv2), 1)
	mustNoErr(t, err, "member1 after peer send")
	mustTrue(t, restored.Status == model.MemberActive, "member1 not reactivated: %d", restored.Status)
	list, err = fx.svc.ListConversations(ctx, &convpb.ListConversationsReq{UserID: 1})
	mustNoErr(t, err, "ListConversations restored")
	mustTrue(t, len(list.Items) == 2 && list.Items[0].ID == conv2, "restored list=%v", convIDs(list.Items))
	mustTrue(t, list.Items[0].UnreadCount == 2, "restored unread=%d", list.Items[0].UnreadCount)

	read, err := fx.svc.MarkRead(ctx, &convpb.MarkReadReq{UserID: 1, ConversationID: conv2, ReadSeq: 2})
	mustNoErr(t, err, "MarkRead conv2")
	mustTrue(t, read.ReadSeq == 2, "conv2 readSeq=%d", read.ReadSeq)
	list, err = fx.svc.ListConversations(ctx, &convpb.ListConversationsReq{UserID: 1})
	mustNoErr(t, err, "ListConversations after read")
	mustTrue(t, list.Items[0].UnreadCount == 0, "unread after read=%d", list.Items[0].UnreadCount)
}

func sendTextReply(t *testing.T, svc *logic.Service, convID, senderID int64, clientID, text string, replyTo int64) *convpb.SendMessageResp {
	t.Helper()
	resp, err := svc.SendMessage(context.Background(), &convpb.SendMessageReq{
		ConversationID: convID, SenderID: senderID, ClientMsgID: clientID,
		MsgType: 1, Content: textBody(t, text), ReplyToID: replyTo,
	})
	mustNoErr(t, err, "send reply")
	return resp
}

func countRows(t *testing.T, fx *serviceFixture, table any) int64 {
	t.Helper()
	var count int64
	if err := fx.db.Model(table).Count(&count).Error; err != nil {
		t.Fatalf("count %T: %v", table, err)
	}
	return count
}

func countOutbox(t *testing.T, fx *serviceFixture, topic string, key int64) int64 {
	t.Helper()
	var count int64
	if err := fx.db.Model(&outbox.Row{}).
		Where("topic = ? AND msg_key = ?", topic, fmt.Sprint(key)).
		Count(&count).Error; err != nil {
		t.Fatalf("count outbox: %v", err)
	}
	return count
}

func convIDs(items []imdto.ConversationDTO) []int64 {
	out := make([]int64, 0, len(items))
	for _, item := range items {
		out = append(out, item.ID)
	}
	return out
}

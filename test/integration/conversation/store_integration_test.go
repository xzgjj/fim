//go:build integration

package conversation_integration_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"fim/app/conversation/rpc/model"
	"fim/pkg/outbox"
)

func newConversationRow(id uint64, uniqueKey string, at time.Time) *model.Conversation {
	return &model.Conversation{
		ID: id, Type: model.TypeSingle, UniqueKey: uniqueKey,
		LastMessageAt: at, Status: model.ConversationNormal,
		CreatedAt: at, UpdatedAt: at,
	}
}

func newMemberRow(id, convID, userID uint64, at time.Time) *model.ConversationMember {
	return &model.ConversationMember{
		ID: id, ConversationID: convID, UserID: userID,
		Status: model.MemberActive, JoinedAt: at, UpdatedAt: at,
	}
}

func createStoreSingle(t *testing.T, store *model.GormStore, conv *model.Conversation, users [2]uint64, at time.Time) *model.Conversation {
	t.Helper()
	got, err := store.CreateSingleConversation(context.Background(), conv, []*model.ConversationMember{
		newMemberRow(conv.ID*10+1, 0, users[0], at),
		newMemberRow(conv.ID*10+2, 0, users[1], at),
	})
	mustNoErr(t, err, "CreateSingleConversation")
	for _, uid := range users {
		m, mErr := store.GetMember(context.Background(), got.ID, uid)
		mustNoErr(t, mErr, "GetMember")
		mustTrue(t, m.LastMessageAt.Equal(got.LastMessageAt), "member tail=%v want %v", m.LastMessageAt, got.LastMessageAt)
	}
	return got
}

func TestGormStoreSingleConversationAndQueries(t *testing.T) {
	store := model.NewGormStore(openIntegrationDB(t))
	ctx := context.Background()
	now := time.Now().Truncate(time.Millisecond)

	got := createStoreSingle(t, store, newConversationRow(201, "s:101:102", now), [2]uint64{101, 102}, now)
	mustTrue(t, got.ID == 201, "created conv id=%d want 201", got.ID)

	// A second create for the same unique_key returns the canonical row and
	// does not add duplicate member rows.
	dup := newConversationRow(999, "s:101:102", now.Add(time.Second))
	got = createStoreSingle(t, store, dup, [2]uint64{101, 102}, now.Add(time.Second))
	mustTrue(t, got.ID == 201, "idempotent conv id=%d want 201", got.ID)
	ids, err := store.ActiveMemberIDs(ctx, 201)
	mustNoErr(t, err, "ActiveMemberIDs")
	mustTrue(t, len(ids) == 2 && ids[0] == 101 && ids[1] == 102, "active members=%v", ids)

	_, err = store.GetConversation(ctx, 404)
	mustErrIs(t, err, model.ErrNotFound)
	_, err = store.GetMember(ctx, 201, 999)
	mustErrIs(t, err, model.ErrNotFound)
	_, err = store.LockConversation(ctx, 404)
	mustErrIs(t, err, model.ErrNotFound)
	member, err := store.LockMember(ctx, 201, 102)
	mustNoErr(t, err, "LockMember")
	mustTrue(t, member.UserID == 102, "locked member=%+v", member)
}

func TestGormStoreTransactionRollbackAndCanceledContext(t *testing.T) {
	store := model.NewGormStore(openIntegrationDB(t))
	ctx := context.Background()
	now := time.Now().Truncate(time.Millisecond)
	boom := errors.New("boom")
	err := store.Transaction(ctx, func(tx model.Store) error {
		if err := tx.InsertMessage(ctx, &model.Message{
			ID: 410, ConversationID: 210, Seq: 1, SenderID: 110,
			MsgType: model.MsgTypeText, Content: []byte(`{"text":"x"}`),
			ClientMsgID: "c-tx", CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			return err
		}
		return boom
	})
	mustErrIs(t, err, boom)
	_, err = store.GetMessage(ctx, 410)
	mustErrIs(t, err, model.ErrNotFound)

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = store.GetConversation(canceled, 201)
	mustTrue(t, err != nil, "canceled GetConversation should fail")
	err = store.Transaction(canceled, func(tx model.Store) error { return nil })
	mustTrue(t, err != nil, "canceled Transaction should fail")
	_, err = store.ListConversationRows(canceled, 101, 0, 10)
	mustTrue(t, err != nil, "canceled ListConversationRows should fail")
	err = store.EnqueueOutbox(canceled, outbox.Event{Topic: "fim.conversation.test", EventType: "x"})
	mustTrue(t, err != nil, "canceled EnqueueOutbox should fail")
}

func TestGormStoreListChatFilesSearchIndexes(t *testing.T) {
	store := model.NewGormStore(openIntegrationDB(t))
	ctx := context.Background()
	now := time.Now().Truncate(time.Millisecond)
	createStoreSingle(t, store, newConversationRow(230, "s:130:131", now), [2]uint64{130, 131}, now)
	messages := []*model.Message{
		{ID: 4301, ConversationID: 230, Seq: 1, SenderID: 130, MsgType: model.MsgTypeFile, ClientMsgID: "f-1",
			Content: []byte(`{"fileId":1,"name":"季度报告2026.pdf","size":1,"mime":"application/pdf"}`), CreatedAt: now, UpdatedAt: now},
		{ID: 4302, ConversationID: 230, Seq: 2, SenderID: 130, MsgType: model.MsgTypeFile, ClientMsgID: "f-2",
			Content: []byte(`{"fileId":2,"name":"2026季度总结.xlsx","size":1,"mime":"application/vnd.ms-excel"}`), CreatedAt: now, UpdatedAt: now},
		{ID: 4303, ConversationID: 230, Seq: 3, SenderID: 130, MsgType: model.MsgTypeImage, ClientMsgID: "f-3",
			Content: []byte(`{"fileId":3,"name":"Vacation Photo.PNG","size":1,"mime":"image/png"}`), CreatedAt: now, UpdatedAt: now},
		{ID: 4304, ConversationID: 230, Seq: 4, SenderID: 130, MsgType: model.MsgTypeText, ClientMsgID: "f-4",
			Content: []byte(`{"text":"季度报告"}`), CreatedAt: now, UpdatedAt: now},
	}
	for _, msg := range messages {
		mustNoErr(t, store.InsertMessage(ctx, msg), "InsertMessage")
	}
	cases := []struct {
		name    string
		keyword string
		wantID  uint64
	}{
		{"fulltext chinese substring", "报告", 4301},
		{"fulltext mixed chinese digits", "2026", 4302},
		{"fulltext case-insensitive english", "VACATION", 4303},
		{"single rune prefix", "季", 4301},
		{"quote wildcard does not match all", "%", 0},
	}
	for _, tc := range cases {
		got, err := store.ListChatFiles(ctx, 130, 0, tc.keyword, 0, 10)
		mustNoErr(t, err, tc.name)
		if tc.keyword == "2026" {
			if len(got) != 2 || got[0].ID != 4302 || got[1].ID != 4301 {
				t.Fatalf("%s: got ids %+v want [4302 4301]", tc.name, messageIDs(got))
			}
			continue
		}
		if tc.wantID == 0 {
			if len(got) != 0 {
				t.Fatalf("%s: got ids %+v want none", tc.name, messageIDs(got))
			}
			continue
		}
		if len(got) != 1 || got[0].ID != tc.wantID {
			t.Fatalf("%s: got ids %+v want [%d]", tc.name, messageIDs(got), tc.wantID)
		}
	}
	// Non-members never see the conversation's files.
	got, err := store.ListChatFiles(ctx, 999, 0, "报告", 0, 10)
	mustNoErr(t, err, "non member chat files")
	if len(got) != 0 {
		t.Fatalf("non member got ids %+v", messageIDs(got))
	}
}

func messageIDs(msgs []model.Message) []uint64 {
	ids := make([]uint64, len(msgs))
	for i := range msgs {
		ids[i] = msgs[i].ID
	}
	return ids
}

func seedStoreMessages(t *testing.T, store *model.GormStore, now time.Time) {
	t.Helper()
	ctx := context.Background()
	createStoreSingle(t, store, newConversationRow(220, "s:120:121", now), [2]uint64{120, 121}, now)
	for i := 1; i <= 3; i++ {
		msg := &model.Message{
			ID: uint64(420 + i), ConversationID: 220, Seq: int64(i), SenderID: 120,
			MsgType: model.MsgTypeText, Content: []byte(`{"text":"m"}`),
			ClientMsgID: "c" + string(rune('0'+i)),
			CreatedAt:   now.Add(time.Duration(i) * time.Second),
			UpdatedAt:   now.Add(time.Duration(i) * time.Second),
		}
		mustNoErr(t, store.InsertMessage(ctx, msg), "InsertMessage")
	}
}

func assertStoreMessageQueries(t *testing.T, store *model.GormStore, now time.Time) {
	t.Helper()
	ctx := context.Background()
	dupClient := &model.Message{
		ID: 499, ConversationID: 220, Seq: 4, SenderID: 120,
		MsgType: model.MsgTypeText, Content: []byte(`{"text":"dup"}`),
		ClientMsgID: "c1", CreatedAt: now, UpdatedAt: now,
	}
	mustErrIs(t, store.InsertMessage(ctx, dupClient), model.ErrDuplicate)
	dupSeq := &model.Message{
		ID: 498, ConversationID: 220, Seq: 2, SenderID: 120,
		MsgType: model.MsgTypeText, Content: []byte(`{"text":"dup-seq"}`),
		ClientMsgID: "c4", CreatedAt: now, UpdatedAt: now,
	}
	mustErrIs(t, store.InsertMessage(ctx, dupSeq), model.ErrDuplicate)

	found, err := store.FindByClientMsgID(ctx, 220, 120, "c2")
	mustNoErr(t, err, "FindByClientMsgID")
	mustTrue(t, found.ID == 422 && found.Seq == 2, "found message=%+v", found)
	_, err = store.FindByClientMsgID(ctx, 220, 120, "missing")
	mustErrIs(t, err, model.ErrNotFound)

	before, err := store.ListMessagesBefore(ctx, 220, 0, 2)
	mustNoErr(t, err, "ListMessagesBefore latest")
	mustTrue(t, len(before) == 2 && before[0].Seq == 3 && before[1].Seq == 2, "latest=%v", seqsOf(before))
	before, err = store.ListMessagesBefore(ctx, 220, 2, 5)
	mustNoErr(t, err, "ListMessagesBefore cursor")
	mustTrue(t, len(before) == 1 && before[0].Seq == 1, "before seq2=%v", seqsOf(before))
	after, err := store.ListMessagesAfter(ctx, 220, 1, 5)
	mustNoErr(t, err, "ListMessagesAfter")
	mustTrue(t, len(after) == 2 && after[0].Seq == 2 && after[1].Seq == 3, "after=%v", seqsOf(after))

	mustNoErr(t, store.UpdateConversationTail(ctx, 220, 3, 423, now.Add(3*time.Second)), "UpdateConversationTail")
	tail, err := store.GetConversation(ctx, 220)
	mustNoErr(t, err, "GetConversation tail")
	mustTrue(t, tail.LastSeq == 3 && tail.LastMessageID == 423, "tail=%+v", tail)

	mustNoErr(t, store.MarkMessageRecalled(ctx, 421, now.Add(4*time.Second)), "MarkMessageRecalled")
	recalled, err := store.GetMessage(ctx, 421)
	mustNoErr(t, err, "GetMessage recalled")
	mustTrue(t, recalled.Status == model.MessageRecalled && recalled.RecalledAt != nil, "recalled=%+v", recalled)
}

func assertStoreReadPinAndOrder(t *testing.T, store *model.GormStore, db *gorm.DB, now time.Time) {
	t.Helper()
	ctx := context.Background()
	seq, changed, err := store.UpdateReadSeq(ctx, 220, 120, 2, now)
	mustNoErr(t, err, "UpdateReadSeq advance")
	mustTrue(t, seq == 2 && changed, "read advance seq=%d changed=%v", seq, changed)
	seq, changed, err = store.UpdateReadSeq(ctx, 220, 120, 1, now)
	mustNoErr(t, err, "UpdateReadSeq lower")
	mustTrue(t, seq == 2 && !changed, "read lower seq=%d changed=%v", seq, changed)
	seq, changed, err = store.UpdateReadSeq(ctx, 220, 120, 2, now)
	mustNoErr(t, err, "UpdateReadSeq repeat")
	mustTrue(t, seq == 2 && !changed, "read repeat seq=%d changed=%v", seq, changed)

	pinned, err := store.UpdatePin(ctx, 220, 120, true, now)
	mustNoErr(t, err, "UpdatePin true")
	mustTrue(t, pinned.Pinned == 1 && pinned.PinnedAt != nil, "pinned=%+v", pinned)

	later := now.Add(time.Hour)
	createStoreSingle(t, store, newConversationRow(221, "s:120:122", later), [2]uint64{120, 122}, later)
	rows, err := store.ListConversationRows(ctx, 120, 0, 1)
	mustNoErr(t, err, "ListConversationRows page 1")
	mustTrue(t, len(rows) == 1 && rows[0].ID == 220 && rows[0].Pinned == 1, "page1=%+v", rows)
	rows, err = store.ListConversationRows(ctx, 120, 1, 1)
	mustNoErr(t, err, "ListConversationRows page 2")
	mustTrue(t, len(rows) == 1 && rows[0].ID == 221 && rows[0].Pinned == 0, "page2=%+v", rows)

	_, err = store.UpdatePin(ctx, 220, 120, false, now)
	mustNoErr(t, err, "UpdatePin false")
	rows, err = store.ListConversationRows(ctx, 120, 0, 10)
	mustNoErr(t, err, "ListConversationRows unpinned")
	mustTrue(t, len(rows) == 2 && rows[0].ID == 221 && rows[1].ID == 220, "unpinned order=%v", rowIDs(rows))

	_, err = store.SetMemberStatus(ctx, 221, 120, model.MemberLeft, now)
	mustNoErr(t, err, "SetMemberStatus")
	_, err = store.UpdatePin(ctx, 221, 120, true, now)
	mustErrIs(t, err, model.ErrNotFound)
	_, _, err = store.UpdateReadSeq(ctx, 221, 120, 1, now)
	mustErrIs(t, err, model.ErrNotFound)
	rows, err = store.ListConversationRows(ctx, 120, 0, 10)
	mustNoErr(t, err, "ListConversationRows after hide")
	mustTrue(t, len(rows) == 1 && rows[0].ID == 220, "hidden rows=%v", rowIDs(rows))
	mustNoErr(t, store.ReactivateSingleMembers(ctx, 221, now), "ReactivateSingleMembers")
	member, err := store.GetMember(ctx, 221, 120)
	mustNoErr(t, err, "GetMember reactivated")
	mustTrue(t, member.Status == model.MemberActive, "member status=%d", member.Status)

	ev := outbox.Event{EventID: "conv-store-outbox-1", Topic: "fim.conversation.test", EventType: "conv.test", MsgKey: "220"}
	mustNoErr(t, store.EnqueueOutbox(ctx, ev), "EnqueueOutbox")
	var count int64
	mustNoErr(t, db.Model(&outbox.Row{}).Where("event_id = ?", ev.EventID).Count(&count).Error, "count outbox")
	mustTrue(t, count == 1, "outbox count=%d want 1", count)
}

func TestGormStoreMessagesReadPinAndOrdering(t *testing.T) {
	db := openIntegrationDB(t)
	store := model.NewGormStore(db)
	now := time.Now().Truncate(time.Millisecond)
	seedStoreMessages(t, store, now)
	assertStoreMessageQueries(t, store, now)
	assertStoreReadPinAndOrder(t, store, db, now)
}

func seqsOf(msgs []model.Message) []int64 {
	out := make([]int64, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, m.Seq)
	}
	return out
}

func rowIDs(rows []model.ConversationRow) []uint64 {
	out := make([]uint64, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.ID)
	}
	return out
}

package conversation_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"fim/app/conversation/rpc/logic"
	"fim/app/conversation/rpc/model"
	convpb "fim/app/conversation/rpc/pb"
	"fim/pkg/errno"
)

// archiveErrStore 在内存仓库上注入指定方法的失败，用于覆盖 store 错误分支。
type archiveErrStore struct {
	*memStore
	failOn string
}

func (s *archiveErrStore) err(op string) error {
	if s.failOn == op {
		return errors.New("store down")
	}
	return nil
}

func (s *archiveErrStore) ListChatFiles(ctx context.Context, userID, conversationID int64, keyword string, beforeID uint64, limit int) ([]model.Message, error) {
	if err := s.err("chatFiles"); err != nil {
		return nil, err
	}
	return s.memStore.ListChatFiles(ctx, userID, conversationID, keyword, beforeID, limit)
}

func (s *archiveErrStore) InsertFavorite(ctx context.Context, fav *model.Favorite) (*model.Favorite, error) {
	if err := s.err("insertFav"); err != nil {
		return nil, err
	}
	return s.memStore.InsertFavorite(ctx, fav)
}

func (s *archiveErrStore) ListFavorites(ctx context.Context, userID uint64, beforeID uint64, limit int) ([]model.Favorite, error) {
	if err := s.err("listFav"); err != nil {
		return nil, err
	}
	return s.memStore.ListFavorites(ctx, userID, beforeID, limit)
}

func (s *archiveErrStore) DeleteFavorite(ctx context.Context, userID, favoriteID uint64) (bool, error) {
	if err := s.err("deleteFav"); err != nil {
		return false, err
	}
	return s.memStore.DeleteFavorite(ctx, userID, favoriteID)
}

func seedChatFile(st *memStore, convID, msgID, senderID uint64, msgType int8, name string) {
	st.msgs[msgID] = &model.Message{
		ID:             msgID,
		ConversationID: convID,
		Seq:            int64(msgID),
		SenderID:       senderID,
		MsgType:        msgType,
		Content:        []byte(`{"fileId":` + itoaTest(int64(msgID)) + `,"name":"` + name + `","size":1024,"mime":"application/octet-stream"}`),
		Status:         model.MessageNormal,
		CreatedAt:      time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC),
	}
}

func TestListChatFilesSuccessAndPaging(t *testing.T) {
	svc, st, _, clock := newService(t, nil)
	seedSingle(st, 40, 1, 2, 0, clock.Now())
	seedChatFile(st, 40, 11, 1, model.MsgTypeFile, "spec.pdf")
	seedChatFile(st, 40, 12, 2, model.MsgTypeImage, "cat.png")
	seedChatFile(st, 40, 13, 1, model.MsgTypeFile, "plan.docx")

	resp, err := svc.ListChatFiles(ctx, &convpb.ListChatFilesReq{UserID: 1, Limit: 2})
	noErr(t, err, "list chat files")
	ckTrue(t, len(resp.Items) == 2, "want 2 items, got %d", len(resp.Items))
	ckTrue(t, resp.Items[0].MessageID == 13 && resp.Items[1].MessageID == 12, "unexpected order: %+v", resp.Items)
	ckTrue(t, resp.HasMore && resp.NextCursor == 12, "paging: %+v", resp)

	next, err := svc.ListChatFiles(ctx, &convpb.ListChatFilesReq{UserID: 1, Limit: 2, BeforeID: resp.NextCursor})
	noErr(t, err, "list next page")
	ckTrue(t, len(next.Items) == 1 && next.Items[0].MessageID == 11, "second page: %+v", next.Items)
	ckTrue(t, !next.HasMore, "second page should not have more")

	filtered, err := svc.ListChatFiles(ctx, &convpb.ListChatFilesReq{UserID: 1, Keyword: "plan"})
	noErr(t, err, "keyword filter")
	ckTrue(t, len(filtered.Items) == 1 && filtered.Items[0].MessageID == 13, "keyword result: %+v", filtered.Items)

	byConv, err := svc.ListChatFiles(ctx, &convpb.ListChatFilesReq{UserID: 2, ConversationID: 40, Limit: 3})
	noErr(t, err, "conversation filter")
	ckTrue(t, len(byConv.Items) == 3, "member sees all files, got %d", len(byConv.Items))
}

func TestListChatFilesRejectsInvalidInput(t *testing.T) {
	svc, st, _, clock := newService(t, nil)
	seedSingle(st, 40, 1, 2, 0, clock.Now())

	cases := []struct {
		name string
		req  *convpb.ListChatFilesReq
	}{
		{"nil", nil},
		{"no user", &convpb.ListChatFilesReq{}},
		{"negative conversation", &convpb.ListChatFilesReq{UserID: 1, ConversationID: -1}},
		{"negative cursor", &convpb.ListChatFilesReq{UserID: 1, BeforeID: -1}},
		{"long keyword", &convpb.ListChatFilesReq{UserID: 1, Keyword: string(make([]rune, 65))}},
	}
	for _, tc := range cases {
		if _, err := svc.ListChatFiles(ctx, tc.req); errno.CodeOf(err) != errno.InvalidParam {
			t.Fatalf("%s: want InvalidParam, got %v", tc.name, err)
		}
	}

	if _, err := svc.ListChatFiles(ctx, &convpb.ListChatFilesReq{UserID: 9, ConversationID: 40}); errno.CodeOf(err) != errno.NotConversationMember {
		t.Fatalf("non-member should be rejected, got %v", err)
	}
	if _, err := svc.ListChatFiles(ctx, &convpb.ListChatFilesReq{UserID: 1, ConversationID: 404}); errno.CodeOf(err) != errno.ConversationNotFound {
		t.Fatalf("missing conversation should be ConversationNotFound, got %v", err)
	}
}

func TestListChatFilesStoreFailure(t *testing.T) {
	st := newMemStore()
	bad := &archiveErrStore{memStore: st, failOn: "chatFiles"}
	svc, err := logic.New(logic.Options{
		Store: bad, Cache: newFakeCache(), IDs: (&fakeIDs{next: 1000}).Next,
		Now: (&testClock{t: time.Now()}).Now, Limits: baseLimits(), Producer: "conversation",
	})
	noErr(t, err, "new service")
	if _, err := svc.ListChatFiles(ctx, &convpb.ListChatFilesReq{UserID: 1}); errno.CodeOf(err) != errno.InternalError {
		t.Fatalf("want InternalError, got %v", err)
	}
}

func TestAddFavoriteIsIdempotent(t *testing.T) {
	svc, st, _, clock := newService(t, nil)
	seedSingle(st, 40, 1, 2, 0, clock.Now())
	seedChatFile(st, 40, 11, 1, model.MsgTypeFile, "spec.pdf")

	first, err := svc.AddFavorite(ctx, &convpb.AddFavoriteReq{UserID: 2, MessageID: 11})
	noErr(t, err, "add favorite")
	ckTrue(t, first.Favorite.FavoriteID > 0 && first.Favorite.MsgType == int32(model.MsgTypeFile), "favorite: %+v", first.Favorite)
	ckTrue(t, len(first.Favorite.Content) > 0, "favorite keeps content snapshot")

	second, err := svc.AddFavorite(ctx, &convpb.AddFavoriteReq{UserID: 2, MessageID: 11})
	noErr(t, err, "add favorite again")
	ckTrue(t, second.Favorite.FavoriteID == first.Favorite.FavoriteID, "duplicate should return same favorite")

	list, err := svc.ListFavorites(ctx, &convpb.ListFavoritesReq{UserID: 2})
	noErr(t, err, "list favorites")
	ckTrue(t, len(list.Items) == 1, "want 1 favorite, got %d", len(list.Items))

	other, err := svc.ListFavorites(ctx, &convpb.ListFavoritesReq{UserID: 1})
	noErr(t, err, "list other user favorites")
	ckTrue(t, len(other.Items) == 0, "favorites are user scoped")
}

func TestAddFavoriteRejectsBadMessage(t *testing.T) {
	svc, st, _, clock := newService(t, nil)
	seedSingle(st, 40, 1, 2, 0, clock.Now())
	seedChatFile(st, 40, 11, 1, model.MsgTypeFile, "spec.pdf")

	if _, err := svc.AddFavorite(ctx, nil); errno.CodeOf(err) != errno.InvalidParam {
		t.Fatalf("nil req: %v", err)
	}
	if _, err := svc.AddFavorite(ctx, &convpb.AddFavoriteReq{UserID: 1}); errno.CodeOf(err) != errno.InvalidParam {
		t.Fatalf("missing message id: %v", err)
	}
	if _, err := svc.AddFavorite(ctx, &convpb.AddFavoriteReq{UserID: 1, MessageID: 999}); errno.CodeOf(err) != errno.MessageNotFound {
		t.Fatalf("missing message: %v", err)
	}
	// 会话 40 只有 1、2 两个成员。
	if _, err := svc.AddFavorite(ctx, &convpb.AddFavoriteReq{UserID: 3, MessageID: 11}); errno.CodeOf(err) != errno.NotConversationMember {
		t.Fatalf("non-member: %v", err)
	}
}

func TestFavoriteStoreFailures(t *testing.T) {
	for _, op := range []string{"insertFav", "listFav"} {
		st := newMemStore()
		seedSingle(st, 40, 1, 2, 0, time.Now())
		seedChatFile(st, 40, 11, 1, model.MsgTypeFile, "spec.pdf")
		svc, err := logic.New(logic.Options{
			Store: &archiveErrStore{memStore: st, failOn: op}, Cache: newFakeCache(),
			IDs: (&fakeIDs{next: 1000}).Next, Now: time.Now, Limits: baseLimits(), Producer: "conversation",
		})
		noErr(t, err, "new service")
		if op == "insertFav" {
			if _, err := svc.AddFavorite(ctx, &convpb.AddFavoriteReq{UserID: 1, MessageID: 11}); errno.CodeOf(err) != errno.InternalError {
				t.Fatalf("%s: want InternalError, got %v", op, err)
			}
			continue
		}
		if _, err := svc.ListFavorites(ctx, &convpb.ListFavoritesReq{UserID: 1}); errno.CodeOf(err) != errno.InternalError {
			t.Fatalf("%s: want InternalError, got %v", op, err)
		}
	}
}

func TestDeleteFavoriteOwnership(t *testing.T) {
	svc, st, _, clock := newService(t, nil)
	seedSingle(st, 40, 1, 2, 0, clock.Now())
	seedChatFile(st, 40, 11, 1, model.MsgTypeFile, "spec.pdf")

	added, err := svc.AddFavorite(ctx, &convpb.AddFavoriteReq{UserID: 2, MessageID: 11})
	noErr(t, err, "add favorite")
	favID := added.Favorite.FavoriteID

	if _, err := svc.DeleteFavorite(ctx, nil); errno.CodeOf(err) != errno.InvalidParam {
		t.Fatalf("nil req: %v", err)
	}
	if _, err := svc.DeleteFavorite(ctx, &convpb.DeleteFavoriteReq{UserID: 1, FavoriteID: favID}); errno.CodeOf(err) != errno.FavoriteNotFound {
		t.Fatalf("other user must not delete: %v", err)
	}
	if _, err := svc.DeleteFavorite(ctx, &convpb.DeleteFavoriteReq{UserID: 2, FavoriteID: favID}); err != nil {
		t.Fatalf("owner delete: %v", err)
	}
	if _, err := svc.DeleteFavorite(ctx, &convpb.DeleteFavoriteReq{UserID: 2, FavoriteID: favID}); errno.CodeOf(err) != errno.FavoriteNotFound {
		t.Fatalf("second delete should be FavoriteNotFound, got %v", err)
	}
}

func TestDeleteFavoriteStoreFailure(t *testing.T) {
	st := newMemStore()
	svc, err := logic.New(logic.Options{
		Store: &archiveErrStore{memStore: st, failOn: "deleteFav"}, Cache: newFakeCache(),
		IDs: (&fakeIDs{next: 1000}).Next, Now: time.Now, Limits: baseLimits(), Producer: "conversation",
	})
	noErr(t, err, "new service")
	if _, err := svc.DeleteFavorite(ctx, &convpb.DeleteFavoriteReq{UserID: 1, FavoriteID: 3}); errno.CodeOf(err) != errno.InternalError {
		t.Fatalf("want InternalError, got %v", err)
	}
}

func TestListFavoritesPaging(t *testing.T) {
	svc, st, _, clock := newService(t, nil)
	seedSingle(st, 40, 1, 2, 0, clock.Now())
	for _, id := range []uint64{11, 12, 13} {
		seedChatFile(st, 40, id, 1, model.MsgTypeFile, "f.txt")
		if _, err := svc.AddFavorite(ctx, &convpb.AddFavoriteReq{UserID: 2, MessageID: int64(id)}); err != nil {
			t.Fatalf("add favorite %d: %v", id, err)
		}
	}
	page1, err := svc.ListFavorites(ctx, &convpb.ListFavoritesReq{UserID: 2, Limit: 2})
	noErr(t, err, "page 1")
	ckTrue(t, len(page1.Items) == 2 && page1.HasMore, "page1: %+v", page1)
	page2, err := svc.ListFavorites(ctx, &convpb.ListFavoritesReq{UserID: 2, Limit: 2, Cursor: page1.NextCursor})
	noErr(t, err, "page 2")
	ckTrue(t, len(page2.Items) == 1 && !page2.HasMore, "page2: %+v", page2)

	if _, err := svc.ListFavorites(ctx, nil); errno.CodeOf(err) != errno.InvalidParam {
		t.Fatalf("nil req: %v", err)
	}
	if _, err := svc.ListFavorites(ctx, &convpb.ListFavoritesReq{UserID: 2, Cursor: -1}); errno.CodeOf(err) != errno.InvalidParam {
		t.Fatalf("negative cursor: %v", err)
	}
}

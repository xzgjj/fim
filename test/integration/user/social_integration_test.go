//go:build integration

package user_integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"fim/app/user/rpc/model"
	"fim/pkg/outbox"
	"fim/pkg/rpcboot"
	"fim/test/integration/testutil"
)

func openSocialTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := testutil.MySQLDSN(t)
	db, sqlDB, err := rpcboot.OpenMySQL(dsn)
	if err != nil {
		t.Fatalf("open mysql: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	testutil.AutoMigrateWithSearchStopwords(t, db, &model.User{}, &model.FriendRequest{}, &model.UserFriend{}, &model.UserBlock{}, &outbox.Row{})
	t.Cleanup(func() {
		s := db.Unscoped().Session(&gorm.Session{AllowGlobalUpdate: true})
		_ = s.Delete(&outbox.Row{}).Error
		_ = s.Delete(&model.UserFriend{}).Error
		_ = s.Delete(&model.UserBlock{}).Error
		_ = s.Delete(&model.FriendRequest{}).Error
		_ = s.Delete(&model.User{}).Error
	})
	return db
}

func seedSocialUsers(t *testing.T, db *gorm.DB, now time.Time, users ...model.User) {
	t.Helper()
	for i := range users {
		if users[i].CreatedAt.IsZero() {
			users[i].CreatedAt = now
			users[i].UpdatedAt = now
		}
		if err := db.Create(&users[i]).Error; err != nil {
			t.Fatalf("seed user %d: %v", users[i].ID, err)
		}
	}
}

func socialFail(t *testing.T, err error, msg string) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: %v", msg, err)
	}
}

func mustSearchIDs(t *testing.T, store *model.GormSocialStore, me uint64, keyword string, want ...uint64) {
	t.Helper()
	users, err := store.SearchUsers(context.Background(), me, keyword, 10)
	socialFail(t, err, "search "+keyword)
	if len(users) != len(want) {
		t.Fatalf("search %s got %+v want ids %v", keyword, users, want)
	}
	for i := range want {
		if users[i].ID != want[i] {
			t.Fatalf("search %s got %+v want ids %v", keyword, users, want)
		}
	}
}

func mustFriend(t *testing.T, store *model.GormSocialStore, a, b uint64, want bool) {
	t.Helper()
	ok, err := store.IsFriend(context.Background(), a, b)
	socialFail(t, err, "is friend")
	if ok != want {
		t.Fatalf("is friend %d->%d=%v want %v", a, b, ok, want)
	}
}

func mustBlock(t *testing.T, store *model.GormSocialStore, a, b uint64, now time.Time, want bool) {
	t.Helper()
	ok, err := store.CreateBlock(context.Background(), a, b, now)
	socialFail(t, err, "create block")
	if ok != want {
		t.Fatalf("create block %d->%d=%v want %v", a, b, ok, want)
	}
}

func mustBlockEither(t *testing.T, store *model.GormSocialStore, a, b uint64, want bool) {
	t.Helper()
	ok, err := store.HasBlockEither(context.Background(), a, b)
	socialFail(t, err, "has block either")
	if ok != want {
		t.Fatalf("block either %d<->%d=%v want %v", a, b, ok, want)
	}
}

func TestGormSocialRequestsUniqueAndExpire(t *testing.T) {
	db := openSocialTestDB(t)
	store := model.NewGormSocialStore(db)
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	seedSocialUsers(t, db, now,
		model.User{ID: 1, Account: "alice", Nickname: "Alice", Status: model.StatusNormal},
		model.User{ID: 2, Account: "bob", Nickname: "Bob", Status: model.StatusNormal},
	)
	key := "1:2"
	req := &model.FriendRequest{FromUserID: 1, ToUserID: 2, Message: "hi", Status: model.ReqPending, ActiveKey: &key, CreatedAt: now}
	socialFail(t, store.CreateFriendRequest(ctx, req), "create pending request")
	dup := &model.FriendRequest{FromUserID: 1, ToUserID: 2, Message: "again", Status: model.ReqPending, ActiveKey: &key, CreatedAt: now}
	if err := store.CreateFriendRequest(ctx, dup); !errors.Is(err, model.ErrDuplicate) {
		t.Fatalf("duplicate active_key err=%v want ErrDuplicate", err)
	}
	pending, err := store.PendingRequest(ctx, 1, 2)
	socialFail(t, err, "pending request")
	if pending == nil || pending.ID != req.ID {
		t.Fatalf("pending=%+v", pending)
	}
	locked, err := store.LockRequest(ctx, req.ID)
	socialFail(t, err, "lock request")
	if locked == nil || locked.ID != req.ID {
		t.Fatalf("locked=%+v", locked)
	}
	socialFail(t, store.UpdateRequestStatus(ctx, req.ID, model.ReqRejected, now.Add(time.Second)), "reject request")
	none, err := store.PendingRequest(ctx, 1, 2)
	socialFail(t, err, "pending after reject")
	if none != nil {
		t.Fatalf("pending after reject=%+v", none)
	}
	second := &model.FriendRequest{FromUserID: 1, ToUserID: 2, Status: model.ReqPending, ActiveKey: &key, CreatedAt: now}
	socialFail(t, store.CreateFriendRequest(ctx, second), "reapply after reject")
	expired, err := store.ExpireRequests(ctx, now.Add(time.Hour))
	socialFail(t, err, "expire requests")
	if expired != 1 {
		t.Fatalf("expired=%d want 1", expired)
	}
	var row model.FriendRequest
	socialFail(t, db.First(&row, second.ID).Error, "reload expired request")
	if row.Status != model.ReqExpired || row.ActiveKey != nil {
		t.Fatalf("expired row status=%d activeKey=%v", row.Status, row.ActiveKey)
	}
}

func TestGormSocialFriendsPairAndBlockFlag(t *testing.T) {
	db := openSocialTestDB(t)
	store := model.NewGormSocialStore(db)
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	seedSocialUsers(t, db, now,
		model.User{ID: 1, Account: "alice", Nickname: "Alice", Status: model.StatusNormal},
		model.User{ID: 2, Account: "bob", Nickname: "Bob", Status: model.StatusNormal},
		model.User{ID: 8, Account: "grace", Nickname: "Grace", Status: model.StatusNormal},
	)
	socialFail(t, store.InsertFriendPair(ctx, 1, 2, now), "insert friend pair")
	socialFail(t, store.InsertFriendPair(ctx, 1, 2, now), "idempotent friend pair")
	socialFail(t, store.InsertFriendPair(ctx, 1, 8, now), "insert second friend pair")
	mustFriend(t, store, 1, 2, true)
	mustFriend(t, store, 2, 1, true)
	mustFriend(t, store, 1, 8, true)
	mustFriend(t, store, 2, 8, false)
	var pairs []string
	socialFail(t, db.Raw("SELECT CONCAT(user_id, ':', friend_id) FROM user_friend WHERE (user_id = 1 AND friend_id = 2) OR (user_id = 2 AND friend_id = 1) ORDER BY user_id").Scan(&pairs).Error, "friend pairs")
	if len(pairs) != 2 || pairs[0] != "1:2" || pairs[1] != "2:1" {
		t.Fatalf("friend pairs=%v", pairs)
	}
	mustBlock(t, store, 1, 2, now, true)
	mustBlock(t, store, 1, 2, now, false)
	friends, err := store.ListFriends(ctx, 1, 0, 10)
	socialFail(t, err, "list friends")
	flags := map[uint64]bool{}
	for _, f := range friends {
		flags[f.UserID] = f.BlockedByMe
	}
	if len(flags) != 2 || !flags[2] || flags[8] {
		t.Fatalf("friend flags=%v friends=%+v", flags, friends)
	}
	deleted, err := store.DeleteBlock(ctx, 1, 2)
	socialFail(t, err, "delete block")
	if !deleted {
		t.Fatal("delete block reported no row")
	}
	mustBlockEither(t, store, 1, 2, false)
	socialFail(t, store.DeleteFriendPair(ctx, 1, 2), "delete friend pair")
	mustFriend(t, store, 1, 2, false)
	mustFriend(t, store, 2, 1, false)
}

func TestGormSocialConcurrentOppositeFriendPair(t *testing.T) {
	db := openSocialTestDB(t)
	store := model.NewGormSocialStore(db)
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	errCh := make(chan error, 40)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		for _, pair := range [][2]uint64{{1, 2}, {2, 1}} {
			wg.Add(1)
			go func(a, b uint64) {
				defer wg.Done()
				if err := store.InsertFriendPair(ctx, a, b, now); err != nil {
					errCh <- err
				}
			}(pair[0], pair[1])
		}
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent InsertFriendPair: %v", err)
	}
	mustFriend(t, store, 1, 2, true)
	mustFriend(t, store, 2, 1, true)
	var n int64
	socialFail(t, db.Model(&model.UserFriend{}).Where("(user_id = 1 AND friend_id = 2) OR (user_id = 2 AND friend_id = 1)").Count(&n).Error, "count friend rows")
	if n != 2 {
		t.Fatalf("friend rows=%d want 2", n)
	}
}

func TestGormSocialSearchFilters(t *testing.T) {
	db := openSocialTestDB(t)
	store := model.NewGormSocialStore(db)
	now := time.Now().Truncate(time.Second)
	seedSocialUsers(t, db, now,
		model.User{ID: 1, Account: "alice", Nickname: "Alice", Status: model.StatusNormal},
		model.User{ID: 2, Account: "bob", Nickname: "Bob", Status: model.StatusNormal},
		model.User{ID: 3, Account: "bobby", Nickname: "Bobby", Status: model.StatusNormal},
		model.User{ID: 4, Account: "boban", Nickname: "Banned", Status: model.StatusBanned},
		model.User{ID: 5, Account: "bobdel", Nickname: "Deleted", Status: model.StatusNormal, DeletedAt: gorm.DeletedAt{Time: now, Valid: true}},
		model.User{ID: 6, Account: "eve", Nickname: "Eve", Status: model.StatusNormal},
		model.User{ID: 7, Account: "frank", Nickname: "Frank", Status: model.StatusNormal},
		model.User{ID: 8, Account: "grace", Nickname: "Grace", Status: model.StatusNormal},
	)
	mustSearchIDs(t, store, 1, "bob", 2, 3)
	mustBlock(t, store, 1, 6, now, true)
	mustBlock(t, store, 7, 1, now, true)
	mustBlockEither(t, store, 1, 6, true)
	mustBlockEither(t, store, 6, 1, true)
	mustBlockEither(t, store, 7, 1, true)
	mustBlockEither(t, store, 1, 7, true)
	mustSearchIDs(t, store, 1, "bob", 2, 3)
	mustSearchIDs(t, store, 1, "eve")
	mustSearchIDs(t, store, 1, "frank")
}

func TestGormSocialSearchIndexModes(t *testing.T) {
	db := openSocialTestDB(t)
	store := model.NewGormSocialStore(db)
	now := time.Now().Truncate(time.Second)
	seedSocialUsers(t, db, now,
		model.User{ID: 1, Account: "alice", Nickname: "Alice", Status: model.StatusNormal},
		model.User{ID: 9, Account: "is", Nickname: "Stopword", Status: model.StatusNormal},
		model.User{ID: 10, Account: "lisi", Nickname: "李小龙", Status: model.StatusNormal},
		model.User{ID: 11, Account: "zhao", Nickname: "赵六", Status: model.StatusNormal},
	)
	// 2 个汉字走 ngram 全文索引 + LIKE 精确过滤，命中昵称中间子串。
	mustSearchIDs(t, store, 1, "小龙", 10)
	// 单汉字无法形成 ngram 词元，退化为前缀索引匹配。
	mustSearchIDs(t, store, 1, "李", 10)
	// 精确账号走唯一索引单独查询且排在最前，不受 ngram 停用词（is）影响；
	// 余量由 ngram 全文补充（lisi 含词元 is），与旧 LIKE 包含语义一致。
	mustSearchIDs(t, store, 1, "IS", 9, 10)
	// 通配符被转义，不会放大成全表匹配。
	mustSearchIDs(t, store, 1, "%")
	// Admin 列表同样按包含语义检索。
	list, total, err := store.ListUsers(context.Background(), "小龙", nil, 0, 10)
	socialFail(t, err, "admin list users")
	if total != 1 || len(list) != 1 || list[0].ID != 10 {
		t.Fatalf("admin list total=%d rows=%+v want user 10", total, list)
	}
}

func TestGormSocialTransactionalOutbox(t *testing.T) {
	db := openSocialTestDB(t)
	store := model.NewGormSocialStore(db)
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	seedSocialUsers(t, db, now,
		model.User{ID: 1, Account: "alice", Nickname: "Alice", Status: model.StatusNormal},
		model.User{ID: 2, Account: "bob", Nickname: "Bob", Status: model.StatusNormal},
	)
	key := "1:2"
	err := store.Transaction(ctx, func(tx model.SocialStore) error {
		req := &model.FriendRequest{FromUserID: 1, ToUserID: 2, Message: "hi", Status: model.ReqPending, ActiveKey: &key, CreatedAt: now}
		if e := tx.CreateFriendRequest(ctx, req); e != nil {
			return e
		}
		return tx.EnqueueOutbox(ctx, outbox.Event{
			EventID: "evt-social-commit", EventType: "friend.apply", Topic: "im.event.user",
			MsgKey: "2", Producer: "user", OccurredAt: now, Payload: map[string]any{"requestId": req.ID},
		})
	})
	socialFail(t, err, "commit transaction")
	var row outbox.Row
	socialFail(t, db.Where("event_id = ?", "evt-social-commit").First(&row).Error, "load committed outbox")
	var env outbox.Envelope
	socialFail(t, json.Unmarshal(row.Payload, &env), "decode outbox payload")
	if row.Status != outbox.StatusPending || env.EventType != "friend.apply" || env.EventID != "evt-social-commit" {
		t.Fatalf("outbox row=%+v env=%+v", row, env)
	}
	pending, err := store.PendingRequest(ctx, 1, 2)
	socialFail(t, err, "committed pending")
	if pending == nil {
		t.Fatal("committed friend request missing")
	}
	rbKey := "2:1"
	err = store.Transaction(ctx, func(tx model.SocialStore) error {
		req := &model.FriendRequest{FromUserID: 2, ToUserID: 1, Status: model.ReqPending, ActiveKey: &rbKey, CreatedAt: now}
		if e := tx.CreateFriendRequest(ctx, req); e != nil {
			return e
		}
		if e := tx.EnqueueOutbox(ctx, outbox.Event{
			EventID: "evt-social-rollback", EventType: "friend.apply", Topic: "im.event.user", Producer: "user", OccurredAt: now,
		}); e != nil {
			return e
		}
		return errors.New("force rollback")
	})
	if err == nil {
		t.Fatal("rollback transaction should return error")
	}
	rolled, err := store.PendingRequest(ctx, 2, 1)
	socialFail(t, err, "rolled pending")
	if rolled != nil {
		t.Fatalf("rolled request persisted: %+v", rolled)
	}
	var n int64
	socialFail(t, db.Model(&outbox.Row{}).Where("event_id = ?", "evt-social-rollback").Count(&n).Error, "count rolled outbox")
	if n != 0 {
		t.Fatalf("rolled outbox rows=%d", n)
	}
}

//go:build integration

package group_integration_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"fim/app/group/rpc/model"
	"fim/pkg/rpcboot"
	"fim/test/integration/testutil"
)

func igNoErr(t *testing.T, err error, msg string) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: %v", msg, err)
	}
}

func igTrue(t *testing.T, ok bool, format string, args ...any) {
	t.Helper()
	if !ok {
		t.Fatalf(format, args...)
	}
}

func openGroupTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := testutil.MySQLDSN(t)
	db, sqlDB, err := rpcboot.OpenMySQL(dsn)
	igNoErr(t, err, "open mysql")
	t.Cleanup(func() { _ = sqlDB.Close() })
	testutil.AutoMigrateWithSearchStopwords(t, db, &model.GroupInfo{}, &model.GroupMember{}, &model.GroupJoinRequest{}, &model.GroupNotice{})
	t.Cleanup(func() {
		for _, entity := range []any{&model.GroupNotice{}, &model.GroupJoinRequest{}, &model.GroupMember{}, &model.GroupInfo{}} {
			_ = db.Unscoped().Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(entity).Error
		}
	})
	return db
}

func TestGormStoreGroupLifecycle(t *testing.T) {
	store := model.NewGormStore(openGroupTestDB(t))
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	group := &model.GroupInfo{
		ID: 9101, GroupNo: "GRE2E", ConversationID: 8101, Name: "测试群", OwnerID: 9101,
		MemberCount: 1, MaxMember: 500, Status: model.GroupActive, CreatedAt: now, UpdatedAt: now,
	}
	igNoErr(t, store.InsertGroup(ctx, group), "insert group")
	dupErr := store.InsertGroup(ctx, &model.GroupInfo{ID: 9102, GroupNo: "GRE2E", OwnerID: 9101, CreatedAt: now, UpdatedAt: now})
	igTrue(t, errors.Is(dupErr, model.ErrDuplicate), "duplicate group err=%v", dupErr)
	got, err := store.GetGroup(ctx, 9101)
	igNoErr(t, err, "get group")
	igTrue(t, got.Name == "测试群", "got=%+v", got)
	igTrue(t, got.ConversationID == 8101, "got=%+v", got)
	_, err = store.GetGroup(ctx, 9999)
	igTrue(t, errors.Is(err, model.ErrNotFound), "missing group err=%v", err)
	igNoErr(t, store.UpdateGroup(ctx, 9101, map[string]any{"name": "新群名", "avatar_file_id": uint64(7)}, now.Add(time.Second)), "update group")
	updated, err := store.GetGroup(ctx, 9101)
	igNoErr(t, err, "get updated group")
	igTrue(t, updated.Name == "新群名", "updated=%+v", updated)
	igTrue(t, updated.AvatarFileID == 7, "updated=%+v", updated)
	found, err := store.SearchGroups(ctx, "新群", 10)
	igNoErr(t, err, "search groups")
	igTrue(t, len(found) == 1, "found=%+v", found)
	igTrue(t, found[0].ID == 9101, "found=%+v", found)
}

func TestGormStoreGroupSearchIndexModes(t *testing.T) {
	store := model.NewGormStore(openGroupTestDB(t))
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	groups := []*model.GroupInfo{
		{ID: 9201, GroupNo: "GRE2E", Name: "测试群", OwnerID: 9201, MemberCount: 1, MaxMember: 500, Status: model.GroupActive, CreatedAt: now, UpdatedAt: now},
		{ID: 9202, GroupNo: "GRPLAN", Name: "季度计划交流群", OwnerID: 9202, MemberCount: 1, MaxMember: 500, Status: model.GroupActive, CreatedAt: now, UpdatedAt: now},
	}
	for _, g := range groups {
		igNoErr(t, store.InsertGroup(ctx, g), "insert group")
	}
	found, err := store.SearchGroups(ctx, "计划", 10)
	igNoErr(t, err, "fulltext name substring")
	igTrue(t, len(found) == 1 && found[0].ID == 9202, "found=%+v", found)

	prefix, err := store.SearchGroups(ctx, "测", 10)
	igNoErr(t, err, "single rune prefix")
	igTrue(t, len(prefix) == 1 && prefix[0].ID == 9201, "prefix=%+v", prefix)

	exact, err := store.SearchGroups(ctx, "GRE2E", 10)
	igNoErr(t, err, "exact group_no")
	igTrue(t, len(exact) == 1 && exact[0].ID == 9201, "exact=%+v", exact)

	wildcard, err := store.SearchGroups(ctx, "%", 10)
	igNoErr(t, err, "escaped wildcard")
	igTrue(t, len(wildcard) == 0, "wildcard=%+v", wildcard)

	admin, total, err := store.ListAdminGroups(ctx, "GR", nil, 0, 10)
	igNoErr(t, err, "admin list groups")
	igTrue(t, total == 2 && len(admin) == 2, "admin total=%d rows=%+v", total, admin)
}

func TestGormStoreGroupMembersAndRequests(t *testing.T) {
	store := model.NewGormStore(openGroupTestDB(t))
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	igNoErr(t, store.InsertGroup(ctx, &model.GroupInfo{
		ID: 9101, GroupNo: "GRMEM", Name: "成员群", OwnerID: 9101,
		MemberCount: 1, MaxMember: 500, Status: model.GroupActive, CreatedAt: now, UpdatedAt: now,
	}), "insert group")
	owner := &model.GroupMember{ID: 9201, GroupID: 9101, UserID: 9101, Role: model.RoleOwner, Status: model.MemberActive, JoinedAt: now, UpdatedAt: now}
	member := &model.GroupMember{ID: 9202, GroupID: 9101, UserID: 9102, Role: model.RoleUser, Status: model.MemberActive, JoinedAt: now, UpdatedAt: now}
	igNoErr(t, store.InsertMember(ctx, owner), "insert owner")
	igNoErr(t, store.InsertMember(ctx, member), "insert member")
	loaded, err := store.GetMember(ctx, 9101, 9102)
	igNoErr(t, err, "get member")
	igTrue(t, loaded.Role == model.RoleUser, "loaded=%+v", loaded)
	igNoErr(t, store.UpdateMember(ctx, 9101, 9102, map[string]any{"role": model.RoleAdmin}), "update member")
	ids, err := store.ListMemberIDs(ctx, 9101)
	igNoErr(t, err, "list member ids")
	igTrue(t, len(ids) == 2, "ids=%v", ids)

	activeKey := "9101:9103"
	req := &model.GroupJoinRequest{ID: 9301, GroupID: 9101, UserID: 9103, Message: "申请", Status: model.JoinPending, ActiveKey: &activeKey, CreatedAt: now}
	igNoErr(t, store.CreateJoinRequest(ctx, req), "create join request")
	dupErr := store.CreateJoinRequest(ctx, &model.GroupJoinRequest{ID: 9302, GroupID: 9101, UserID: 9103, Status: model.JoinPending, ActiveKey: &activeKey, CreatedAt: now})
	igTrue(t, errors.Is(dupErr, model.ErrDuplicate), "duplicate pending join err=%v", dupErr)
	pending, err := store.PendingJoinRequest(ctx, 9101, 9103)
	igNoErr(t, err, "pending join")
	igTrue(t, pending != nil, "pending must exist")
	igTrue(t, pending.ID == 9301, "pending=%+v", pending)
	igNoErr(t, store.UpdateJoinRequest(ctx, 9301, model.JoinAccepted, 9101, now), "update join request")
	again, err := store.PendingJoinRequest(ctx, 9101, 9103)
	igNoErr(t, err, "pending after accept")
	igTrue(t, again == nil, "pending after accept=%+v", again)
	received, err := store.ListJoinRequestsReceived(ctx, 9101, nil, 0, 10)
	igNoErr(t, err, "received join requests")
	igTrue(t, len(received) == 1, "received=%+v", received)
	igTrue(t, received[0].GroupName == "成员群", "received=%+v", received)
	sent, err := store.ListJoinRequestsSent(ctx, 9103, nil, 0, 10)
	igNoErr(t, err, "sent join requests")
	igTrue(t, len(sent) == 1, "sent=%+v", sent)
}

func TestGormStoreGroupNotices(t *testing.T) {
	store := model.NewGormStore(openGroupTestDB(t))
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	notice := &model.GroupNotice{ID: 9401, GroupID: 9101, PublisherID: 9101, Content: "公告", CreatedAt: now}
	igNoErr(t, store.InsertNotice(ctx, notice), "insert notice")
	notices, err := store.ListNotices(ctx, 9101, 0, 10)
	igNoErr(t, err, "list notices")
	igTrue(t, len(notices) == 1, "notices=%+v", notices)
	igTrue(t, notices[0].Content == "公告", "notices=%+v", notices)
}

func TestGormStoreConcurrentInviteMemberIdempotent(t *testing.T) {
	store := model.NewGormStore(openGroupTestDB(t))
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	igNoErr(t, store.InsertGroup(ctx, &model.GroupInfo{
		ID: 9101, GroupNo: "GRCONC", Name: "并发群", OwnerID: 9101,
		MemberCount: 1, MaxMember: 500, Status: model.GroupActive, CreatedAt: now, UpdatedAt: now,
	}), "insert group")
	var nextID atomic.Uint64
	nextID.Store(9900)
	errCh := make(chan error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errCh <- store.Transaction(ctx, func(tx model.Store) error {
				if _, err := tx.LockMember(ctx, 9101, 9103); err == nil {
					return nil
				} else if !errors.Is(err, model.ErrNotFound) {
					return err
				}
				err := tx.InsertMember(ctx, &model.GroupMember{
					ID: nextID.Add(1), GroupID: 9101, UserID: 9103, Role: model.RoleUser,
					Status: model.MemberActive, JoinedAt: now, UpdatedAt: now,
				})
				if errors.Is(err, model.ErrDuplicate) {
					return nil
				}
				return err
			})
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			t.Fatalf("concurrent invite member: %v", err)
		}
	}
	got, err := store.GetMember(ctx, 9101, 9103)
	igNoErr(t, err, "get invited member")
	igTrue(t, got.Status == model.MemberActive, "member=%+v", got)
}

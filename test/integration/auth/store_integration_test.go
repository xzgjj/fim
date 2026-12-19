//go:build integration

package auth_integration_test

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"fim/app/auth/rpc/model"
	"fim/pkg/outbox"
	"fim/pkg/rpcboot"
)

// openTestDB connects to FIM_TEST_MYSQL_DSN and migrates auth tables plus the
// shared outbox table. The test is skipped when the DSN is not provided.
func openTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("FIM_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("FIM_TEST_MYSQL_DSN not set; skipping real MySQL auth integration test")
	}
	db, sqlDB, err := rpcboot.OpenMySQL(dsn)
	if err != nil {
		t.Fatalf("open mysql: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.Account{}, &model.Session{}, &outbox.Row{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	t.Cleanup(func() {
		_ = db.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&model.Session{}).Error
		_ = db.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&model.Account{}).Error
		_ = db.Where("topic IN ?", []string{"fim.auth", "fim.test"}).Delete(&outbox.Row{}).Error
	})
	return db
}

func TestGormStoreAccountLifecycle(t *testing.T) {
	store := model.NewGormStore(openTestDB(t))
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	acc := &model.Account{
		ID: 1001, UserID: 2001, Account: "alice",
		PasswordHash: "hash", Status: model.AccountStatusPending,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := store.CreateAccount(ctx, acc); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	if err := store.CreateAccount(ctx, acc); !errors.Is(err, model.ErrDuplicate) {
		t.Fatalf("duplicate CreateAccount err=%v want ErrDuplicate", err)
	}
	got, err := store.AccountByAccount(ctx, "alice")
	if err != nil || got.UserID != 2001 {
		t.Fatalf("AccountByAccount=%+v err=%v", got, err)
	}
	if _, err := store.AccountByUserID(ctx, 9999); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("missing AccountByUserID err=%v want ErrNotFound", err)
	}
	if err := store.ActivateAccount(ctx, acc.ID, now); err != nil {
		t.Fatalf("ActivateAccount: %v", err)
	}
	got, _ = store.AccountByUserID(ctx, 2001)
	if got.Status != model.AccountStatusActive {
		t.Fatalf("status=%d want active", got.Status)
	}
	if err := store.DeleteAccounts(ctx, []uint64{acc.ID}); err != nil {
		t.Fatalf("DeleteAccounts: %v", err)
	}
}

func TestGormStoreSessionAndOutboxAtomicity(t *testing.T) {
	db := openTestDB(t)
	store := model.NewGormStore(db)
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	acc := &model.Account{ID: 1002, UserID: 2002, Account: "bob", PasswordHash: "h",
		Status: model.AccountStatusActive, CreatedAt: now, UpdatedAt: now}
	if err := store.CreateAccount(ctx, acc); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	sess := &model.Session{ID: 3002, UserID: 2002, DeviceID: "dev-1", DeviceName: "PC",
		RefreshTokenHash: "old", ExpiresAt: now.Add(time.Hour), Status: model.SessionStatusActive,
		LastActiveAt: now, CreatedAt: now, UpdatedAt: now}
	ev := outbox.Event{EventType: "auth.login", Topic: "fim.auth", MsgKey: "2002", Payload: map[string]any{"uid": 2002}}
	if err := store.CreateSessionWithEvent(ctx, sess, ev); err != nil {
		t.Fatalf("CreateSessionWithEvent: %v", err)
	}
	var count int64
	if err := db.Model(&outbox.Row{}).Where("topic = ?", "fim.auth").Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("outbox rows=%d err=%v want 1", count, err)
	}
	ok, err := store.RotateSession(ctx, sess.ID, "wrong", "new", now.Add(2*time.Hour), now)
	if err != nil || ok {
		t.Fatalf("RotateSession wrong hash ok=%v err=%v", ok, err)
	}
	ok, err = store.RotateSession(ctx, sess.ID, "old", "new", now.Add(2*time.Hour), now)
	if err != nil || !ok {
		t.Fatalf("RotateSession ok=%v err=%v", ok, err)
	}
	got, err := store.SessionByID(ctx, sess.ID)
	if err != nil || got.RefreshTokenHash != "new" || got.Status != model.SessionStatusActive {
		t.Fatalf("SessionByID=%+v err=%v", got, err)
	}
	ids, err := store.ListActiveSessions(ctx, 2002, now)
	if err != nil || len(ids) != 1 {
		t.Fatalf("ListActiveSessions=%v err=%v", ids, err)
	}
}

func TestGormStoreLogoutAndStatusRevocation(t *testing.T) {
	store := model.NewGormStore(openTestDB(t))
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	acc := &model.Account{ID: 1003, UserID: 2003, Account: "carol", PasswordHash: "h",
		Status: model.AccountStatusActive, CreatedAt: now, UpdatedAt: now}
	if err := store.CreateAccount(ctx, acc); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	devices := []string{"dev-a", "dev-b"}
	for i := int64(0); i < 2; i++ {
		s := &model.Session{ID: uint64(3010 + i), UserID: 2003, DeviceID: devices[i],
			RefreshTokenHash: "h", ExpiresAt: now.Add(time.Hour), Status: model.SessionStatusActive,
			LastActiveAt: now, CreatedAt: now, UpdatedAt: now}
		if err := store.CreateSessionWithEvent(ctx, s, outbox.Event{EventType: "auth.login", Topic: "fim.auth", MsgKey: "2003"}); err != nil {
			t.Fatalf("create session %d: %v", i, err)
		}
	}
	if err := store.UpdateSessionActivity(ctx, 3010, "127.0.0.1", "ua", now); err != nil {
		t.Fatalf("UpdateSessionActivity: %v", err)
	}
	out, err := store.LogoutSessionWithEvent(ctx, 2003, "dev-a", now,
		outbox.Event{EventType: "auth.logout", Topic: "fim.auth", MsgKey: "2003"})
	if err != nil || len(out) != 1 || out[0] != 3010 {
		t.Fatalf("LogoutSessionWithEvent=%v err=%v want [3010]", out, err)
	}
	revoked, err := store.SetAccountStatusWithEvent(ctx, 2003, model.AccountStatusDisabled, now,
		outbox.Event{EventType: "auth.banned", Topic: "fim.auth", MsgKey: "2003"})
	if err != nil {
		t.Fatalf("SetAccountStatusWithEvent: %v", err)
	}
	_ = revoked
	if err := store.SetAccountStatus(ctx, 2003, model.AccountStatusActive, now); err != nil {
		t.Fatalf("SetAccountStatus: %v", err)
	}
	pending, err := store.ListPendingAccounts(ctx, now.Add(time.Hour), 10)
	if err != nil {
		t.Fatalf("ListPendingAccounts: %v", err)
	}
	_ = pending
	pendingAcc := &model.Account{ID: 1004, UserID: 2004, Account: "dave", PasswordHash: "h",
		Status: model.AccountStatusPending, CreatedAt: now, UpdatedAt: now}
	if err := store.CreateAccount(ctx, pendingAcc); err != nil {
		t.Fatalf("create pending: %v", err)
	}
	if err := store.RemovePendingAccount(ctx, pendingAcc.ID); err != nil {
		t.Fatalf("RemovePendingAccount: %v", err)
	}
}

func TestGormStoreRevokeSessionsWithEvent(t *testing.T) {
	store := model.NewGormStore(openTestDB(t))
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	acc := &model.Account{ID: 1005, UserID: 2005, Account: "erin", PasswordHash: "h",
		Status: model.AccountStatusActive, CreatedAt: now, UpdatedAt: now}
	if err := store.CreateAccount(ctx, acc); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	for i, dev := range []string{"dev-a", "dev-b", "dev-c"} {
		s := &model.Session{ID: uint64(3020 + i), UserID: 2005, DeviceID: dev,
			RefreshTokenHash: "h", ExpiresAt: now.Add(time.Hour), Status: model.SessionStatusActive,
			LastActiveAt: now, CreatedAt: now, UpdatedAt: now}
		if err := store.CreateSessionWithEvent(ctx, s, outbox.Event{EventType: "auth.login", Topic: "fim.auth", MsgKey: "2005"}); err != nil {
			t.Fatalf("create session %s: %v", dev, err)
		}
	}
	ev := outbox.Event{EventType: "auth.kick", Topic: "fim.auth", MsgKey: "2005"}
	ids, err := store.RevokeSessionsWithEvent(ctx, 2005, "dev-a", now, ev)
	if err != nil || len(ids) != 1 {
		t.Fatalf("revoke dev-a ids=%v err=%v want 1", ids, err)
	}
	ids, err = store.RevokeSessionsWithEvent(ctx, 2005, "", now.Add(time.Second), ev)
	if err != nil || len(ids) != 2 {
		t.Fatalf("revoke all ids=%v err=%v want 2", ids, err)
	}
	if err := store.DeleteAccounts(ctx, nil); err != nil {
		t.Fatalf("DeleteAccounts empty: %v", err)
	}
}

func TestGormStoreCleanupSessions(t *testing.T) {
	store := model.NewGormStore(openTestDB(t))
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	seed := []*model.Session{
		{ID: 4001, UserID: 5001, DeviceID: "d1", RefreshTokenHash: "h", ExpiresAt: now.Add(-time.Minute), Status: model.SessionStatusActive, LastActiveAt: now, CreatedAt: now, UpdatedAt: now},
		{ID: 4002, UserID: 5001, DeviceID: "d2", RefreshTokenHash: "h", ExpiresAt: now.Add(time.Hour), Status: model.SessionStatusRevoked, LastActiveAt: now, CreatedAt: now, UpdatedAt: now},
		{ID: 4003, UserID: 5001, DeviceID: "d3", RefreshTokenHash: "h", ExpiresAt: now.Add(time.Hour), Status: model.SessionStatusActive, LastActiveAt: now, CreatedAt: now, UpdatedAt: now},
	}
	for _, s := range seed {
		if err := store.CreateSessionWithEvent(ctx, s, outbox.Event{EventType: "auth.login", Topic: "fim.auth", MsgKey: "5001"}); err != nil {
			t.Fatalf("seed session %d: %v", s.ID, err)
		}
	}
	n, err := store.CleanupSessions(ctx, now, 10)
	if err != nil || n != 2 {
		t.Fatalf("CleanupSessions n=%d err=%v want 2", n, err)
	}
	if _, err := store.SessionByID(ctx, 4003); err != nil {
		t.Fatalf("active session missing: %v", err)
	}
	if _, err := store.SessionByID(ctx, 4001); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("expired session still present: %v", err)
	}
	if n, err := store.CleanupSessions(ctx, now, 0); err != nil || n != 0 {
		t.Fatalf("zero limit n=%d err=%v", n, err)
	}
}

func TestGormStoreCanceledContextErrors(t *testing.T) {
	store := model.NewGormStore(openTestDB(t))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	now := time.Now()
	if _, err := store.AccountByAccount(ctx, "x"); err == nil {
		t.Fatal("canceled AccountByAccount should fail")
	}
	if _, err := store.AccountByUserID(ctx, 1); err == nil {
		t.Fatal("canceled AccountByUserID should fail")
	}
	if err := store.CreateAccount(ctx, &model.Account{ID: 1, UserID: 1, Account: "cctx"}); err == nil {
		t.Fatal("canceled CreateAccount should fail")
	}
	if _, err := store.RotateSession(ctx, 1, "a", "b", now, now); err == nil {
		t.Fatal("canceled RotateSession should fail")
	}
	if _, err := store.SessionByID(ctx, 1); err == nil {
		t.Fatal("canceled SessionByID should fail")
	}
	if _, err := store.ListPendingAccounts(ctx, now, 10); err == nil {
		t.Fatal("canceled ListPendingAccounts should fail")
	}
	if err := store.DeleteAccounts(ctx, []uint64{1}); err == nil {
		t.Fatal("canceled DeleteAccounts should fail")
	}
}

func TestGormStoreConcurrentSameDeviceLogin(t *testing.T) {
	store := model.NewGormStore(openTestDB(t))
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	errCh := make(chan error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(id uint64) {
			defer wg.Done()
			s := &model.Session{ID: id, UserID: 7001, DeviceID: "dev-x",
				RefreshTokenHash: "h", ExpiresAt: now.Add(time.Hour), Status: model.SessionStatusActive,
				LastActiveAt: now, CreatedAt: now, UpdatedAt: now}
			errCh <- store.CreateSessionWithEvent(ctx, s,
				outbox.Event{EventType: "auth.login", Topic: "fim.auth", MsgKey: "7001"})
		}(uint64(6000 + i))
	}
	wg.Wait()
	close(errCh)
	okCount, activeErr := 0, 0
	for err := range errCh {
		switch {
		case err == nil:
			okCount++
		case errors.Is(err, model.ErrSessionActive):
			activeErr++
		default:
			t.Fatalf("concurrent login unexpected error: %v", err)
		}
	}
	if okCount != 1 || activeErr != 1 {
		t.Fatalf("ok=%d ErrSessionActive=%d want 1/1", okCount, activeErr)
	}
}

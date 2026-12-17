//go:build integration

package user_integration_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"gorm.io/gorm"

	"fim/app/user/rpc/model"
	"fim/pkg/rpcboot"
)

func openUserTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("FIM_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("FIM_TEST_MYSQL_DSN not set; skipping real MySQL user integration test")
	}
	db, sqlDB, err := rpcboot.OpenMySQL(dsn)
	if err != nil {
		t.Fatalf("open mysql: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.User{}); err != nil {
		t.Fatalf("migrate user: %v", err)
	}
	t.Cleanup(func() {
		_ = db.Unscoped().Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&model.User{}).Error
	})
	return db
}

func TestGormStoreUserLifecycle(t *testing.T) {
	store := model.NewGormStore(openUserTestDB(t))
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	u := &model.User{ID: 9001, Account: "u1", Nickname: "N1", Status: model.StatusNormal, CreatedAt: now, UpdatedAt: now}
	if err := store.Create(ctx, u); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := store.Create(ctx, &model.User{ID: 9002, Account: "u1", CreatedAt: now, UpdatedAt: now}); !errors.Is(err, model.ErrDuplicate) {
		t.Fatalf("duplicate err=%v want ErrDuplicate", err)
	}
	got, err := store.Get(ctx, 9001)
	if err != nil || got.Account != "u1" || got.TableName() != "user" {
		t.Fatalf("get=%+v err=%v", got, err)
	}
	if _, err := store.Get(ctx, 9999); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("missing err=%v want ErrNotFound", err)
	}
	updated, err := store.Update(ctx, 9001, map[string]any{"nickname": "N2"}, now.Add(time.Second))
	if err != nil || updated.Nickname != "N2" {
		t.Fatalf("update=%+v err=%v", updated, err)
	}
	// Same value again exercises MySQL's zero-rows-affected but existing branch.
	again, err := store.Update(ctx, 9001, map[string]any{"nickname": "N2"}, now.Add(2*time.Second))
	if err != nil || again.Nickname != "N2" {
		t.Fatalf("same-value update=%+v err=%v", again, err)
	}
	if _, err := store.Update(ctx, 9999, map[string]any{"nickname": "x"}, now); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("missing update err=%v want ErrNotFound", err)
	}
}

func TestGormStoreUserCanceledContextErrors(t *testing.T) {
	store := model.NewGormStore(openUserTestDB(t))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := store.Get(ctx, 1); err == nil {
		t.Fatal("canceled Get should fail")
	}
	if err := store.Create(ctx, &model.User{ID: 1, Account: "canceled"}); err == nil {
		t.Fatal("canceled Create should fail")
	}
	if _, err := store.Update(ctx, 1, map[string]any{"nickname": "x"}, time.Now()); err == nil {
		t.Fatal("canceled Update should fail")
	}
}

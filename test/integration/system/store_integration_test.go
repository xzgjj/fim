//go:build integration

package system_integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"fim/app/system/rpc/model"
	"fim/pkg/rpcboot"
	"fim/test/integration/testutil"
)

func openSystemDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := testutil.MySQLDSN(t)
	db, sqlDB, err := rpcboot.OpenMySQL(dsn)
	if err != nil {
		t.Fatalf("open mysql: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.Admin{}, &model.Config{}, &model.Announcement{}, &model.StatDaily{}); err != nil {
		t.Fatalf("migrate system tables: %v", err)
	}
	t.Cleanup(func() {
		for _, entity := range []any{&model.Admin{}, &model.Config{}, &model.Announcement{}, &model.StatDaily{}} {
			_ = db.Unscoped().Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(entity).Error
		}
	})
	return db
}

func TestGormStoreAdminAndConfig(t *testing.T) {
	db := openSystemDB(t)
	store := model.NewGormStore(db)
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	admin := &model.Admin{ID: 1, Username: "root", PasswordHash: "hash", Role: "super", Status: 1, CreatedAt: now, UpdatedAt: now}
	if err := db.Create(admin).Error; err != nil {
		t.Fatalf("create admin: %v", err)
	}
	got, err := store.AdminByUsername(ctx, "root")
	if err != nil || got.ID != 1 {
		t.Fatalf("admin=%+v err=%v", got, err)
	}
	if err := store.UpdateAdminLogin(ctx, 1, now.Add(time.Minute)); err != nil {
		t.Fatalf("update login: %v", err)
	}
	if _, err := store.AdminByUsername(ctx, "missing"); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("missing admin err=%v", err)
	}
	cfg := model.Config{Key: "site.name", Value: json.RawMessage(`"FIM"`), Description: "name", UpdatedBy: 1, UpdatedAt: now}
	if err := store.SetConfig(ctx, cfg); err != nil {
		t.Fatalf("set config: %v", err)
	}
	cfg.Value = json.RawMessage(`"FIM2"`)
	if err := store.SetConfig(ctx, cfg); err != nil {
		t.Fatalf("upsert config: %v", err)
	}
	rows, err := store.GetConfigs(ctx, []string{"site.name"})
	if err != nil || len(rows) != 1 || string(rows[0].Value) != `"FIM2"` {
		t.Fatalf("configs=%+v err=%v", rows, err)
	}
	deleted, err := store.DeleteConfig(ctx, "site.name")
	if err != nil || !deleted {
		t.Fatalf("delete config deleted=%v err=%v", deleted, err)
	}
}

func TestGormStoreAdminPassword(t *testing.T) {
	db := openSystemDB(t)
	store := model.NewGormStore(db)
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	admin := &model.Admin{ID: 2, Username: "ops", PasswordHash: "old-hash", Role: "operator", MustChangePassword: true, CreatedAt: now, UpdatedAt: now}
	if err := db.Create(admin).Error; err != nil {
		t.Fatalf("create admin: %v", err)
	}
	if got, err := store.AdminByID(ctx, 2); err != nil || !got.MustChangePassword {
		t.Fatalf("admin=%+v err=%v", got, err)
	}
	if err := store.UpdateAdminPassword(ctx, 2, "new-hash"); err != nil {
		t.Fatalf("update password: %v", err)
	}
	after, err := store.AdminByID(ctx, 2)
	if err != nil || after.PasswordHash != "new-hash" || after.MustChangePassword {
		t.Fatalf("admin after change=%+v err=%v", after, err)
	}
	if err := store.UpdateAdminPassword(ctx, 999, "x"); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("missing admin password err=%v", err)
	}
}

func TestGormStoreAnnouncementAndStat(t *testing.T) {
	store := model.NewGormStore(openSystemDB(t))
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	a := &model.Announcement{Title: "维护", Content: "今晚维护", Status: model.AnnouncementDraft, PublisherID: 1, CreatedAt: now, UpdatedAt: now}
	if err := store.CreateAnnouncement(ctx, a); err != nil {
		t.Fatalf("create announcement: %v", err)
	}
	if err := store.UpdateAnnouncement(ctx, a.ID, "维护通知", "内容", now.Add(time.Minute)); err != nil {
		t.Fatalf("update announcement: %v", err)
	}
	if err := store.SetAnnouncementStatus(ctx, a.ID, model.AnnouncementPublished, now.Add(2*time.Minute)); err != nil {
		t.Fatalf("publish announcement: %v", err)
	}
	active, err := store.ActiveAnnouncements(ctx, 10)
	if err != nil || len(active) != 1 || active[0].Title != "维护通知" {
		t.Fatalf("active=%+v err=%v", active, err)
	}
	if _, total, err := store.ListAnnouncements(ctx, 0, 10); err != nil || total != 1 {
		t.Fatalf("list total=%d err=%v", total, err)
	}
	if err := store.SetAnnouncementStatus(ctx, 999, model.AnnouncementOffline, now); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("missing announcement err=%v", err)
	}
	if err := store.DeleteAnnouncement(ctx, a.ID); err != nil {
		t.Fatalf("delete announcement: %v", err)
	}
}

func TestGormStoreDailyStats(t *testing.T) {
	store := model.NewGormStore(openSystemDB(t))
	ctx := context.Background()
	if err := store.IncrementStat(ctx, "2026-12-19", model.StatMessage, 2); err != nil {
		t.Fatalf("increment stat: %v", err)
	}
	if err := store.IncrementStat(ctx, "2026-12-19", model.StatMessage, 3); err != nil {
		t.Fatalf("increment stat again: %v", err)
	}
	stat, err := store.GetStat(ctx, "2026-12-19")
	if err != nil || stat.MessageCnt != 5 {
		t.Fatalf("stat=%+v err=%v", stat, err)
	}
	if err := store.IncrementStat(ctx, "2026-12-19", "bad_column", 1); err == nil {
		t.Fatalf("invalid stat column must fail")
	}
	rows, err := store.StatRange(ctx, "2026-12-18", "2026-12-20")
	if err != nil || len(rows) != 1 {
		t.Fatalf("range=%+v err=%v", rows, err)
	}
}

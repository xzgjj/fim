//go:build integration

package log_integration_test

import (
	"context"
	"testing"
	"time"

	"gorm.io/gorm"

	"fim/app/log/rpc/model"
	"fim/pkg/rpcboot"
	"fim/test/integration/testutil"
)

func openLogDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := testutil.MySQLDSN(t)
	db, sqlDB, err := rpcboot.OpenMySQL(dsn)
	if err != nil {
		t.Fatalf("open mysql: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.LogEvent{}); err != nil {
		t.Fatalf("migrate log_event: %v", err)
	}
	t.Cleanup(func() {
		_ = db.Unscoped().Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&model.LogEvent{}).Error
	})
	return db
}

func TestGormStoreLogLifecycle(t *testing.T) {
	store := model.NewGormStore(openLogDB(t))
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	rows := []model.LogEvent{
		{EventID: "evt-1", Category: "auth", Service: "gateway", Level: "info", EventType: "user.login", UserID: 11, OccurredAt: now, CreatedAt: now},
		{EventID: "evt-2", Category: "system", Service: "gateway", Level: "error", EventType: "admin.login.failed", OccurredAt: now, CreatedAt: now},
	}
	if err := store.InsertBatch(ctx, rows); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if err := store.InsertBatch(ctx, rows[:1]); err != nil {
		t.Fatalf("insert duplicate: %v", err)
	}
	page, total, err := store.Query(ctx, model.QueryFilter{Service: "gateway", Page: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if total != 2 || len(page) != 2 {
		t.Fatalf("total=%d len=%d", total, len(page))
	}
	filtered, count, err := store.Query(ctx, model.QueryFilter{Level: "error", Keyword: "admin", Page: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("query filtered: %v", err)
	}
	if count != 1 || len(filtered) != 1 || filtered[0].EventID != "evt-2" {
		t.Fatalf("filtered count=%d rows=%+v", count, filtered)
	}
	items, err := store.ErrorRate(ctx, now.Add(-time.Hour), now.Add(time.Hour))
	if err != nil {
		t.Fatalf("error rate: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("error rate items=%+v", items)
	}
	removed, err := store.DeleteBefore(ctx, now.Add(time.Hour))
	if err != nil {
		t.Fatalf("delete before: %v", err)
	}
	if removed != 2 {
		t.Fatalf("removed=%d", removed)
	}
}

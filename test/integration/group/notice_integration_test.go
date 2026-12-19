//go:build integration

package group_integration_test

import (
	"context"
	"testing"
	"time"

	"fim/app/group/rpc/model"
)

// TestGormStoreNoticeUpdateSameContentIsIdempotent guards the MySQL
// affected_rows=0 behaviour when an edit submits unchanged content.
func TestGormStoreNoticeUpdateSameContentIsIdempotent(t *testing.T) {
	store := model.NewGormStore(openGroupTestDB(t))
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	n := &model.GroupNotice{
		ID: 9201, GroupID: 9102, PublisherID: 9101, Content: "同一内容", CreatedAt: now,
	}
	igNoErr(t, store.InsertNotice(ctx, n), "insert notice")
	igNoErr(t, store.UpdateNotice(ctx, n.GroupID, n.ID, n.Content), "update notice with same content")
	got, err := store.GetNotice(ctx, n.GroupID, n.ID)
	igNoErr(t, err, "get notice")
	igTrue(t, got.Content == n.Content, "content=%q want %q", got.Content, n.Content)
}

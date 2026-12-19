package outbox

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// DefaultReplayLimit is used when ReplayDLQ receives a non-positive limit.
const DefaultReplayLimit = 100

// MaxReplayLimit caps one manual replay call so operators cannot reset the
// whole dead-letter backlog in a single transaction by accident.
const MaxReplayLimit = 1000

// ErrReplayNotConfigured is returned when ReplayDLQ has no database handle.
var ErrReplayNotConfigured = errors.New("outbox: replay database is required")

// ReplayResult reports which dead-letter rows were requeued.
type ReplayResult struct {
	Replayed int64    `json:"replayed"`
	IDs      []uint64 `json:"ids"`
}

// ReplayDLQ resets failed or DLQ-sent outbox rows back to pending so the
// normal relayer can redeliver the original payload. Only rows that are not
// actively leased are eligible; concurrent relayers are skipped with SKIP
// LOCKED. The reset clears retry_count, published_at and locked_until.
func ReplayDLQ(ctx context.Context, db *gorm.DB, ids []uint64, limit int, now time.Time) (ReplayResult, error) {
	if db == nil {
		return ReplayResult{}, ErrReplayNotConfigured
	}
	if now.IsZero() {
		now = time.Now()
	}
	if limit <= 0 {
		limit = DefaultReplayLimit
	}
	if limit > MaxReplayLimit {
		limit = MaxReplayLimit
	}
	chosen := make([]uint64, 0)
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		q := tx.Model(&Row{}).
			Where("status IN ?", []int8{StatusFailed, StatusDLQSent}).
			Where("(locked_until IS NULL OR locked_until <= ?)", now)
		if len(ids) > 0 {
			q = q.Where("id IN ?", ids)
		}
		if err := q.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Order("id ASC").Limit(limit).Pluck("id", &chosen).Error; err != nil {
			return err
		}
		if len(chosen) == 0 {
			return nil
		}
		res := tx.Model(&Row{}).Where("id IN ?", chosen).Updates(map[string]any{
			"status":        StatusPending,
			"retry_count":   0,
			"published_at":  nil,
			"locked_until":  nil,
			"next_retry_at": now,
		})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != int64(len(chosen)) {
			return fmt.Errorf("outbox: replay updated %d of %d rows", res.RowsAffected, len(chosen))
		}
		return nil
	})
	if err != nil {
		return ReplayResult{}, err
	}
	return ReplayResult{Replayed: int64(len(chosen)), IDs: chosen}, nil
}

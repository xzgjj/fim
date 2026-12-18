package outbox

import (
	"context"
	"log/slog"
	"time"

	"gorm.io/gorm"
)

// DefaultRetention is the default number of days published/DLQ rows are kept.
const DefaultRetention = 7 * 24 * time.Hour

// CleanupPublished deletes terminal rows (published or DLQ-sent) older than
// now-retention in bounded batches, using idx_published(status, published_at).
// It returns the total number of removed rows.
func CleanupPublished(ctx context.Context, db *gorm.DB, now time.Time, retention time.Duration, batch int) (int64, error) {
	if retention <= 0 {
		retention = DefaultRetention
	}
	if batch <= 0 {
		batch = 500
	}
	cutoff := now.Add(-retention)
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		res := db.WithContext(ctx).Exec(
			`DELETE FROM outbox_event
WHERE status IN ? AND published_at IS NOT NULL AND published_at < ?
ORDER BY status, published_at LIMIT ?`,
			[]int8{StatusPublished, StatusDLQSent}, cutoff, batch,
		)
		if res.Error != nil {
			return total, res.Error
		}
		total += res.RowsAffected
		if res.RowsAffected < int64(batch) {
			return total, nil
		}
	}
}

// RunRelayerRetention runs retention cleanup for a relayer's DB with a
// batch ten times the relay batch size.
func RunRelayerRetention(ctx context.Context, r *Relayer, retention time.Duration, logger *slog.Logger) {
	if r == nil || r.DB == nil {
		return
	}
	RunRetention(ctx, r.DB, time.Hour, retention, r.BatchSize*10, logger)
}

// RunRetention periodically purges terminal outbox rows until ctx ends.
func RunRetention(ctx context.Context, db *gorm.DB, interval, retention time.Duration, batch int, logger *slog.Logger) {
	if interval <= 0 {
		interval = time.Hour
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			n, err := CleanupPublished(ctx, db, time.Now(), retention, batch)
			if err != nil {
				if logger != nil && ctx.Err() == nil {
					logger.Warn("outbox retention cleanup failed", slog.Any("error", err))
				}
				continue
			}
			if n > 0 && logger != nil {
				logger.Info("outbox retention cleanup", slog.Int64("deleted", n))
			}
		}
	}
}

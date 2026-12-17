package kafka

import (
	"context"
	"log/slog"
	"time"

	"fim/pkg/errno"
)

// ConsumeLoop polls a consumer until ctx is cancelled. handler errors of
// InvalidParam are logged and committed (poison record skipped); other errors
// are retried after wait so transient failures do not lose records.
func ConsumeLoop(ctx context.Context, consumer *Consumer, wait time.Duration,
	logger *slog.Logger, label string, handler func(context.Context, []byte) error) {
	if wait <= 0 {
		wait = 500 * time.Millisecond
	}
	for ctx.Err() == nil {
		msg, err := consumer.Fetch(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			logger.Warn(label+" fetch failed", slog.Any("error", err))
			time.Sleep(wait)
			continue
		}
		if err := handler(ctx, msg.Value); err != nil {
			logger.Warn(label+" handle failed", slog.Any("error", err))
			if errno.CodeOf(err) != errno.InvalidParam {
				time.Sleep(wait)
				continue
			}
		}
		if err := consumer.Commit(ctx, msg); err != nil {
			logger.Warn(label+" commit failed", slog.Any("error", err))
		}
	}
}

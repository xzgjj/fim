package logic

import (
	"context"
	"log/slog"
	"time"

	"fim/pkg/outbox"
)

// RunRelay polls the outbox relay until ctx is cancelled.
func RunRelay(ctx context.Context, relayer *outbox.Relayer, interval time.Duration, logger *slog.Logger) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := relayer.RelayOnce(ctx); err != nil && logger != nil {
				logger.Warn("outbox relay failed", slog.Any("error", err))
			}
		}
	}
}

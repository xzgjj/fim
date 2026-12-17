package outbox

import (
	"context"
	"log/slog"
	"time"
)

// RunRelay polls the outbox relayer until ctx is cancelled.
func RunRelay(ctx context.Context, relayer *Relayer, interval time.Duration, logger *slog.Logger) {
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

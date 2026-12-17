package logic

import (
	"context"
	"log/slog"
	"time"

	"fim/pkg/outbox"
)

// RunRelay polls the outbox relay until ctx is cancelled.
func RunRelay(ctx context.Context, relayer *outbox.Relayer, interval time.Duration, logger *slog.Logger) {
	outbox.RunRelay(ctx, relayer, interval, logger)
}

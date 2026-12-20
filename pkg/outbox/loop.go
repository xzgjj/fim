package outbox

import (
	"context"
	"log/slog"
	"time"
)

func runTicker(ctx context.Context, interval time.Duration, fn func()) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			fn()
		}
	}
}

// RunLoop executes fn every interval until ctx is cancelled, and immediately
// whenever wake receives a value. A nil wake channel disables wake-ups, so the
// loop degrades to pure polling. Wake signals are coalesced by the sender and
// never block it.
func RunLoop(ctx context.Context, interval time.Duration, wake <-chan struct{}, fn func()) {
	if fn == nil {
		return
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-wake:
		}
		fn()
	}
}

// RunRelay polls the outbox relayer until ctx is cancelled. When a producer
// calls relayer.Notify after committing a transaction, the next relay pass runs
// immediately instead of waiting for the fallback interval.
func RunRelay(ctx context.Context, relayer *Relayer, interval time.Duration, logger *slog.Logger) {
	wake := relayer.Wake()
	RunLoop(ctx, interval, wake, func() {
		if _, err := relayer.RelayOnce(ctx); err != nil && logger != nil {
			logger.Warn("outbox relay failed", slog.Any("error", err))
		}
	})
}

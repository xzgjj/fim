// Package backoff provides cancel-aware exponential backoff shared by kafka
// consumers and the outbox relayer.
package backoff

import (
	"context"
	"time"
)

// Duration returns base*2^(attempt-1) capped at max. attempt < 1 is treated as 1.
func Duration(base, max time.Duration, attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	wait := base
	for i := 1; i < attempt; i++ {
		wait *= 2
		if wait >= max {
			return max
		}
	}
	if wait > max {
		return max
	}
	return wait
}

// Sleep waits for d or until ctx is cancelled. It reports whether the full
// duration elapsed (false when cancelled).
func Sleep(ctx context.Context, d time.Duration) bool {
	if ctx.Err() != nil {
		return false
	}
	if d <= 0 {
		return true
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

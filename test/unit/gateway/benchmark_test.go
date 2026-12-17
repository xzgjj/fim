package gateway_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"fim/pkg/ratelimit"
)

// BenchmarkMemoryLimiterAllow measures the Redis-outage fallback limiter under
// steady per-subject traffic. Full end-to-end load tests remain scheduled for E3.
func BenchmarkMemoryLimiterAllow(b *testing.B) {
	limiter := ratelimit.New(nil, map[string]ratelimit.Rule{
		"api:user": {Limit: 1000000, Window: time.Minute},
	}, nil, time.Now)
	ctx := context.Background()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		limiter.Allow(ctx, "api:user", fmt.Sprintf("u-%d", i%1024))
	}
}

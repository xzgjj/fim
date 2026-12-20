package gateway_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"fim/pkg/ratelimit"
)

func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestMemoryLimiterFallbackWindows(t *testing.T) {
	now := time.Unix(1000, 0)
	clock := func() time.Time { return now }
	limiter := ratelimit.New(nil, map[string]ratelimit.Rule{
		"login:ip": {Limit: 2, Window: time.Minute},
	}, quietLogger(), clock)
	ctx := context.Background()
	first := limiter.Allow(ctx, "login:ip", "1.1.1.1")
	second := limiter.Allow(ctx, "login:ip", "1.1.1.1")
	if !first || !second {
		t.Fatal("first two requests should pass")
	}
	if limiter.Allow(ctx, "login:ip", "1.1.1.1") {
		t.Fatal("third request should be limited")
	}
	if !limiter.Allow(ctx, "login:ip", "2.2.2.2") {
		t.Fatal("other subject should be independent")
	}
	for i := 0; i < 10; i++ {
		if !limiter.Allow(ctx, "unknown:scope", "x") {
			t.Fatalf("unknown scope default allow #%d rejected", i)
		}
	}
	if limiter.Allow(ctx, "unknown:scope", "x") {
		t.Fatal("unknown scope should fall back to the conservative default limit")
	}
	now = now.Add(time.Minute)
	if !limiter.Allow(ctx, "login:ip", "1.1.1.1") {
		t.Fatal("new window should reset counter")
	}
}

func TestRedisLimiterAndDegradeOnFailure(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	limiter := ratelimit.New(rdb, map[string]ratelimit.Rule{
		"api:user": {Limit: 2, Window: time.Minute},
	}, quietLogger(), time.Now)
	ctx := context.Background()
	first := limiter.Allow(ctx, "api:user", "42")
	second := limiter.Allow(ctx, "api:user", "42")
	if !first || !second {
		t.Fatal("first two redis calls should pass")
	}
	if limiter.Allow(ctx, "api:user", "42") {
		t.Fatal("third redis call should be limited")
	}

	mr.Close()
	degraded := ratelimit.New(rdb, map[string]ratelimit.Rule{
		"api:user": {Limit: 1, Window: time.Minute},
	}, quietLogger(), time.Now)
	if !degraded.Allow(ctx, "api:user", "7") {
		t.Fatal("fallback memory limiter should allow first call")
	}
	if degraded.Allow(ctx, "api:user", "7") {
		t.Fatal("fallback memory limiter must still enforce limit when redis is down")
	}
}

func TestMemoryLimiterEvictsExpiredEntries(t *testing.T) {
	now := time.Unix(0, 0)
	m := ratelimit.New(nil, map[string]ratelimit.Rule{
		"api:user": {Limit: 1, Window: time.Second},
	}, quietLogger(), func() time.Time { return now })
	ctx := context.Background()
	for i := 0; i < 50; i++ {
		if !m.Allow(ctx, "api:user", string(rune('A'+i%26))+string(rune('0'+i/26))) {
			t.Fatalf("subject %d should pass in fresh window", i)
		}
	}
	now = now.Add(2 * time.Second)
	if !m.Allow(ctx, "api:user", "again") {
		t.Fatal("expired entries should not block new subjects")
	}
}

func TestBucket(t *testing.T) {
	now := time.Unix(0, 0)
	b := ratelimit.NewBucketWithClock(2, 2, func() time.Time { return now })
	first := b.Allow()
	second := b.Allow()
	if !first || !second {
		t.Fatal("burst tokens should be available initially")
	}
	if b.Allow() {
		t.Fatal("bucket should be empty")
	}
	now = now.Add(500 * time.Millisecond)
	if !b.Allow() {
		t.Fatal("refill after 500ms at rate 2/s should yield one token")
	}
	if b.Allow() {
		t.Fatal("only one token should have been refilled")
	}
	now = now.Add(time.Hour)
	first = b.Allow()
	second = b.Allow()
	third := b.Allow()
	if !first || !second || third {
		t.Fatal("refill must be capped at burst size")
	}
	if ratelimit.NewBucket(0, 5).Allow() || ratelimit.NewBucket(5, 0).Allow() {
		t.Fatal("invalid bucket configuration must fail closed")
	}
}

func TestMemoryLimiterBoundedWhenFull(t *testing.T) {
	now := time.Unix(1000, 0)
	limiter := ratelimit.New(nil, map[string]ratelimit.Rule{
		"api:user": {Limit: 100, Window: time.Minute},
	}, nil, func() time.Time { return now })
	for i := 0; i < 1<<14; i++ {
		if !limiter.Allow(context.Background(), "api:user", fmt.Sprintf("u-%d", i)) {
			t.Fatalf("entry %d should be allowed before bound", i)
		}
	}
	if limiter.Allow(context.Background(), "api:user", "overflow") {
		t.Fatal("new subject must fail closed when memory fallback is full")
	}
	if !limiter.Allow(context.Background(), "api:user", "u-0") {
		t.Fatal("existing subject must remain usable under same window")
	}
	now = now.Add(2 * time.Minute)
	if !limiter.Allow(context.Background(), "api:user", "after-expiry") {
		t.Fatal("expired entries must be evicted to free capacity")
	}
}

func TestNewBucketWithNilClock(t *testing.T) {
	b := ratelimit.NewBucketWithClock(1, 1, nil)
	if !b.Allow() {
		t.Fatal("bucket with nil clock should start full")
	}
}

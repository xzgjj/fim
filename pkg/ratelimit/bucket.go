package ratelimit

import (
	"sync"
	"time"
)

// Bucket is a token bucket used for per-connection inbound frame limiting.
// Rate is expressed in tokens per second; Burst is the bucket capacity.
type Bucket struct {
	mu     sync.Mutex
	rate   float64
	burst  float64
	tokens float64
	last   time.Time
	now    func() time.Time
}

// NewBucket creates a token bucket starting full. Non-positive rate or burst
// yields a bucket that rejects everything, failing closed.
func NewBucket(ratePerSecond float64, burst int) *Bucket {
	return NewBucketWithClock(ratePerSecond, burst, time.Now)
}

// NewBucketWithClock is NewBucket with an injectable clock for tests.
func NewBucketWithClock(ratePerSecond float64, burst int, now func() time.Time) *Bucket {
	if now == nil {
		now = time.Now
	}
	b := &Bucket{rate: ratePerSecond, burst: float64(burst), now: now}
	if ratePerSecond > 0 && burst > 0 {
		b.tokens = float64(burst)
	}
	b.last = b.now()
	return b
}

// Allow consumes one token if available.
func (b *Bucket) Allow() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.rate <= 0 || b.burst <= 0 {
		return false
	}
	now := b.now()
	if elapsed := now.Sub(b.last).Seconds(); elapsed > 0 {
		b.tokens += elapsed * b.rate
		if b.tokens > b.burst {
			b.tokens = b.burst
		}
		b.last = now
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

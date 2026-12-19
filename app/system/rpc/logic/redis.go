package logic

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
)

// RedisDedup implements Dedup and ActiveSet over Redis.
type RedisDedup struct{ rdb redis.Cmdable }

// NewRedisDedup wraps a Redis client.
func NewRedisDedup(rdb redis.Cmdable) *RedisDedup { return &RedisDedup{rdb: rdb} }

// Mark sets im:consumed:{eventId} with TTL and reports whether it was new.
func (d *RedisDedup) Mark(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	if d == nil || d.rdb == nil {
		return true, nil
	}
	return d.rdb.SetNX(ctx, key, 1, ttl).Result()
}

// Add inserts member into a daily active set and refreshes its 8-day TTL.
func (d *RedisDedup) Add(ctx context.Context, key, member string) (bool, error) {
	if d == nil || d.rdb == nil {
		return true, nil
	}
	n, err := d.rdb.SAdd(ctx, key, member).Result()
	if err != nil {
		return false, err
	}
	_ = d.rdb.Expire(ctx, key, 8*24*time.Hour).Err()
	return n > 0, nil
}

// Count returns the active user set cardinality.
func (d *RedisDedup) Count(ctx context.Context, key string) (int64, error) {
	if d == nil || d.rdb == nil {
		return 0, nil
	}
	return d.rdb.SCard(ctx, key).Result()
}

package logic

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"

	"fim/pkg/redisx"
)

// RedisCache implements Cache on Redis.
type RedisCache struct {
	RDB redis.Cmdable
}

// SetSession marks an active session in im:session:{sid} with the given TTL.
func (c *RedisCache) SetSession(ctx context.Context, sessionID uint64, ttl time.Duration) error {
	return c.RDB.Set(ctx, redisx.SessionKey(int64(sessionID)), "1", ttl).Err()
}

// DeleteSessions removes the session markers for revoked/logged-out sessions.
func (c *RedisCache) DeleteSessions(ctx context.Context, ids []uint64) error {
	if len(ids) == 0 {
		return nil
	}
	keys := make([]string, 0, len(ids))
	for _, id := range ids {
		keys = append(keys, redisx.SessionKey(int64(id)))
	}
	return c.RDB.Del(ctx, keys...).Err()
}

// SetWsTicket stores the single-use WS ticket value with its TTL.
func (c *RedisCache) SetWsTicket(ctx context.Context, ticket, value string, ttl time.Duration) error {
	return c.RDB.Set(ctx, redisx.WSTicketKey(ticket), value, ttl).Err()
}

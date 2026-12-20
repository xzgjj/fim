// Package redisx wraps the Redis key conventions and atomic operations defined
// in docs/fim数据模型与接口设计.md section 2.8.
package redisx

import (
	"context"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	prefixWSTicket  = "im:ws:ticket:"
	prefixSession   = "im:session:"
	prefixConn      = "im:conn:"
	prefixRateLimit = "im:ratelimit:"
)

// WSTicketKey returns the Redis key of a one-time WebSocket ticket.
func WSTicketKey(ticket string) string { return prefixWSTicket + ticket }

// SessionKey returns the Redis key marking an active auth session.
func SessionKey(sessionID int64) string {
	return prefixSession + strconv.FormatInt(sessionID, 10)
}

// ConnKey returns the Redis hash key registering one online device connection.
func ConnKey(userID int64, deviceID string) string {
	return prefixConn + strconv.FormatInt(userID, 10) + ":" + deviceID
}

// ConnIndexKey is the per-user set of device ids with a registered connection.
// It lets fan-out resolve a user's devices in O(d) instead of a keyspace SCAN.
func ConnIndexKey(userID int64) string {
	return "im:connidx:" + strconv.FormatInt(userID, 10)
}

// RateLimitKey returns the Redis key of a rate-limit counter.
func RateLimitKey(scope, subject string) string {
	return prefixRateLimit + scope + ":" + subject
}

// TakeOnce atomically returns and deletes key (GETDEL), so tickets are single-use.
func TakeOnce(ctx context.Context, rdb redis.Cmdable, key string) (string, error) {
	return rdb.GetDel(ctx, key).Result()
}

// Exists reports whether key currently exists.
func Exists(ctx context.Context, rdb redis.Cmdable, key string) (bool, error) {
	n, err := rdb.Exists(ctx, key).Result()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

var windowScript = redis.NewScript(`
local n = redis.call("INCR", KEYS[1])
if n == 1 then
  redis.call("PEXPIRE", KEYS[1], ARGV[1])
end
return n
`)

// WindowAllow increments a fixed-window counter and reports whether count <= limit.
// The first increment of a window sets the TTL so counters self-expire.
func WindowAllow(ctx context.Context, rdb redis.Cmdable, key string, window time.Duration, limit int) (bool, error) {
	if limit <= 0 || window <= 0 {
		return false, nil
	}
	n, err := windowScript.Run(ctx, rdb, []string{key}, window.Milliseconds()).Int()
	if err != nil {
		return false, err
	}
	return n <= limit, nil
}

// ConnRecord is the value stored in im:conn:{userId}:{deviceId}.
type ConnRecord struct {
	GatewayID   string
	ConnID      string
	ConnectedAt time.Time
}

// UpsertConn writes the connection registration hash with the given TTL.
func UpsertConn(ctx context.Context, rdb redis.Cmdable, userID int64, deviceID string, rec ConnRecord, ttl time.Duration) error {
	key := ConnKey(userID, deviceID)
	pipe := rdb.TxPipeline()
	pipe.HSet(ctx, key, map[string]any{
		"gatewayId":   rec.GatewayID,
		"connId":      rec.ConnID,
		"connectedAt": rec.ConnectedAt.UnixMilli(),
	})
	pipe.PExpire(ctx, key, ttl)
	// The device index is best-effort metadata for O(d) resolution; the
	// connection hash TTL remains the source of truth.
	pipe.SAdd(ctx, ConnIndexKey(userID), deviceID)
	pipe.PExpire(ctx, ConnIndexKey(userID), ttl)
	_, err := pipe.Exec(ctx)
	return err
}

// RefreshConnTTL extends the TTL of an existing connection registration.
func RefreshConnTTL(ctx context.Context, rdb redis.Cmdable, userID int64, deviceID string, ttl time.Duration) error {
	return rdb.PExpire(ctx, ConnKey(userID, deviceID), ttl).Err()
}

var removeConnScript = redis.NewScript(`
if redis.call("HGET", KEYS[1], "gatewayId") == ARGV[1]
   and redis.call("HGET", KEYS[1], "connId") == ARGV[2] then
  redis.call("DEL", KEYS[1])
  redis.call("SREM", KEYS[2], ARGV[3])
  return 1
end
return 0
`)

// RemoveConnIfMatch deletes the registration only when it still belongs to the
// given gateway/connection, so a stale disconnect never removes a reconnected one.
func RemoveConnIfMatch(ctx context.Context, rdb redis.Cmdable, userID int64, deviceID, gatewayID, connID string) (bool, error) {
	deleted, err := removeConnScript.Run(ctx, rdb, []string{ConnKey(userID, deviceID), ConnIndexKey(userID)}, gatewayID, connID, deviceID).Int()
	if err != nil {
		return false, err
	}
	return deleted > 0, nil
}

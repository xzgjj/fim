package redisx

import (
	"context"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	prefixConvLast = "im:conv:last:"
	prefixPresence = "im:presence:"
	prefixConsumed = "im:consumed:"
)

// ConvLastKey returns the cached conversation.last_seq key.
func ConvLastKey(conversationID int64) string {
	return prefixConvLast + strconv.FormatInt(conversationID, 10)
}

// PresenceKey returns the last-active timestamp key of a user.
func PresenceKey(userID int64) string {
	return prefixPresence + strconv.FormatInt(userID, 10)
}

// ConsumedKey returns the consumer deduplication key of an event.
func ConsumedKey(eventID string) string { return prefixConsumed + eventID }

// ConnPrefix returns the key prefix used to scan every device of a user.
func ConnPrefix(userID int64) string {
	return prefixConn + strconv.FormatInt(userID, 10) + ":"
}

// ConvLastGet returns the cached last_seq when present.
func ConvLastGet(ctx context.Context, rdb redis.Cmdable, conversationID int64) (int64, bool, error) {
	raw, err := rdb.Get(ctx, ConvLastKey(conversationID)).Result()
	if err == redis.Nil {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, false, err
	}
	return n, true, nil
}

// ConvLastSet caches last_seq with the configured TTL.
func ConvLastSet(ctx context.Context, rdb redis.Cmdable, conversationID, lastSeq int64, ttl time.Duration) error {
	return rdb.Set(ctx, ConvLastKey(conversationID), strconv.FormatInt(lastSeq, 10), ttl).Err()
}

// ConvLastDel invalidates the cached last_seq (write-through invalidation).
func ConvLastDel(ctx context.Context, rdb redis.Cmdable, conversationID int64) error {
	return rdb.Del(ctx, ConvLastKey(conversationID)).Err()
}

// ClaimConsumed performs SETNX im:consumed:{eventId} with the dedup TTL. It
// returns true when this consumer owns the event (first delivery).
func ClaimConsumed(ctx context.Context, rdb redis.Cmdable, eventID string, ttl time.Duration) (bool, error) {
	return rdb.SetNX(ctx, ConsumedKey(eventID), time.Now().UnixMilli(), ttl).Result()
}

// SetPresence records the latest active timestamp of a user with TTL.
func SetPresence(ctx context.Context, rdb redis.Cmdable, userID int64, at time.Time, ttl time.Duration) error {
	return rdb.Set(ctx, PresenceKey(userID), strconv.FormatInt(at.UnixMilli(), 10), ttl).Err()
}

// GetPresence reads im:presence:{userId}; the bool is false when absent.
func GetPresence(ctx context.Context, rdb redis.Cmdable, userID int64) (int64, bool, error) {
	raw, err := rdb.Get(ctx, PresenceKey(userID)).Result()
	if err == redis.Nil {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, false, err
	}
	return n, true, nil
}

// DeviceConn is one device entry parsed from im:conn:{uid}:{deviceId}.
type DeviceConn struct {
	DeviceID  string
	GatewayID string
	ConnID    string
}

// ScanUserConns returns all registered connections of a user using bounded
// SCAN COUNT batches (spec2-2 requires SCAN instead of unsupported wildcard
// HGETALL).
func ScanUserConns(ctx context.Context, rdb redis.Cmdable, userID int64, scanCount int64) ([]DeviceConn, error) {
	if scanCount <= 0 {
		scanCount = 100
	}
	prefix := ConnPrefix(userID)
	var cursor uint64
	var out []DeviceConn
	for {
		keys, next, err := rdb.Scan(ctx, cursor, prefix+"*", scanCount).Result()
		if err != nil {
			return nil, err
		}
		for _, key := range keys {
			rec, ok, err := readConn(ctx, rdb, key)
			if err != nil {
				return nil, err
			}
			if ok {
				rec.DeviceID = key[len(prefix):]
				out = append(out, rec)
			}
		}
		cursor = next
		if cursor == 0 {
			return out, nil
		}
	}
}

// GetConn reads one connection hash.
func GetConn(ctx context.Context, rdb redis.Cmdable, userID int64, deviceID string) (DeviceConn, bool, error) {
	rec, ok, err := readConn(ctx, rdb, ConnKey(userID, deviceID))
	if err != nil || !ok {
		return DeviceConn{}, false, err
	}
	rec.DeviceID = deviceID
	return rec, true, nil
}

func readConn(ctx context.Context, rdb redis.Cmdable, key string) (DeviceConn, bool, error) {
	vals, err := rdb.HGetAll(ctx, key).Result()
	if err != nil {
		return DeviceConn{}, false, err
	}
	if len(vals) == 0 {
		return DeviceConn{}, false, nil
	}
	return DeviceConn{GatewayID: vals["gatewayId"], ConnID: vals["connId"]}, true, nil
}

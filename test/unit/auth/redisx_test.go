package auth_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"fim/pkg/redisx"
)

func newRedis(t *testing.T) (*miniredis.Miniredis, *redis.Client) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	return mr, rdb
}

func TestKeyConventions(t *testing.T) {
	if got := redisx.WSTicketKey("abc"); got != "im:ws:ticket:abc" {
		t.Fatalf("ticket key=%q", got)
	}
	if got := redisx.SessionKey(42); got != "im:session:42" {
		t.Fatalf("session key=%q", got)
	}
	if got := redisx.ConnKey(7, "dev1"); got != "im:conn:7:dev1" {
		t.Fatalf("conn key=%q", got)
	}
	if got := redisx.RateLimitKey("login:ip", "127.0.0.1"); got != "im:ratelimit:login:ip:127.0.0.1" {
		t.Fatalf("ratelimit key=%q", got)
	}
}

func TestTakeOnceOnlyOnce(t *testing.T) {
	_, rdb := newRedis(t)
	ctx := context.Background()
	key := redisx.WSTicketKey("t1")
	if err := rdb.Set(ctx, key, "100:dev1", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	val, err := redisx.TakeOnce(ctx, rdb, key)
	if err != nil || val != "100:dev1" {
		t.Fatalf("first take val=%q err=%v", val, err)
	}
	if _, err := redisx.TakeOnce(ctx, rdb, key); !errors.Is(err, redis.Nil) {
		t.Fatalf("second take err=%v want redis.Nil", err)
	}
	if ok, err := redisx.Exists(ctx, rdb, key); err != nil || ok {
		t.Fatalf("key should be gone, exists=%v err=%v", ok, err)
	}
}

func TestWindowAllow(t *testing.T) {
	mr, rdb := newRedis(t)
	ctx := context.Background()
	key := redisx.RateLimitKey("login:ip", "1.2.3.4")
	for i := 0; i < 2; i++ {
		ok, err := redisx.WindowAllow(ctx, rdb, key, time.Minute, 2)
		if err != nil || !ok {
			t.Fatalf("call %d ok=%v err=%v", i, ok, err)
		}
	}
	if ok, err := redisx.WindowAllow(ctx, rdb, key, time.Minute, 2); err != nil || ok {
		t.Fatalf("third call should be limited, ok=%v err=%v", ok, err)
	}
	if ttl := mr.TTL(key); ttl <= 0 || ttl > time.Minute {
		t.Fatalf("window ttl=%v", ttl)
	}
	mr.FastForward(2 * time.Minute)
	if ok, err := redisx.WindowAllow(ctx, rdb, key, time.Minute, 2); err != nil || !ok {
		t.Fatalf("after expiry should allow, ok=%v err=%v", ok, err)
	}
	if ok, _ := redisx.WindowAllow(ctx, rdb, "k", 0, 1); ok {
		t.Fatal("zero window must deny")
	}
	if ok, _ := redisx.WindowAllow(ctx, rdb, "k", time.Second, 0); ok {
		t.Fatal("zero limit must deny")
	}
}

func TestConnRegistryUpsertRefreshRemoveIfMatch(t *testing.T) {
	mr, rdb := newRedis(t)
	ctx := context.Background()
	rec := redisx.ConnRecord{GatewayID: "gw-1", ConnID: "c-1", ConnectedAt: time.Unix(1700000000, 0)}
	if err := redisx.UpsertConn(ctx, rdb, 100, "dev1", rec, 2*time.Minute); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	key := redisx.ConnKey(100, "dev1")
	vals, err := rdb.HGetAll(ctx, key).Result()
	if err != nil || vals["gatewayId"] != "gw-1" || vals["connId"] != "c-1" || vals["connectedAt"] == "" {
		t.Fatalf("registry values=%v err=%v", vals, err)
	}
	if ttl := mr.TTL(key); ttl <= 0 || ttl > 2*time.Minute {
		t.Fatalf("conn ttl=%v", ttl)
	}
	if err := redisx.RefreshConnTTL(ctx, rdb, 100, "dev1", 3*time.Minute); err != nil {
		t.Fatalf("refresh ttl: %v", err)
	}
}

func TestRemoveConnOnlyWhenMatch(t *testing.T) {
	_, rdb := newRedis(t)
	ctx := context.Background()
	rec := redisx.ConnRecord{GatewayID: "gw-1", ConnID: "c-1", ConnectedAt: time.Unix(1700000000, 0)}
	if err := redisx.UpsertConn(ctx, rdb, 100, "dev1", rec, 2*time.Minute); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	key := redisx.ConnKey(100, "dev1")
	removed, err := redisx.RemoveConnIfMatch(ctx, rdb, 100, "dev1", "gw-2", "c-1")
	if err != nil || removed {
		t.Fatalf("wrong gateway removed=%v err=%v", removed, err)
	}
	removed, err = redisx.RemoveConnIfMatch(ctx, rdb, 100, "dev1", "gw-1", "c-other")
	if err != nil || removed {
		t.Fatalf("wrong conn removed=%v err=%v", removed, err)
	}
	removed, err = redisx.RemoveConnIfMatch(ctx, rdb, 100, "dev1", "gw-1", "c-1")
	if err != nil || !removed {
		t.Fatalf("matching conn removed=%v err=%v", removed, err)
	}
	if ok, _ := redisx.Exists(ctx, rdb, key); ok {
		t.Fatal("registry key should be deleted")
	}
}

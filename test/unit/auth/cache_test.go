package auth_test

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"fim/app/auth/rpc/logic"
	"fim/pkg/redisx"
)

func TestRedisCacheSessionAndTicketHelpers(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	c := &logic.RedisCache{RDB: rdb}
	ctx := context.Background()
	if err := c.SetSession(ctx, 42, time.Minute); err != nil {
		t.Fatalf("SetSession: %v", err)
	}
	if mr.Exists(redisx.SessionKey(42)) != true {
		t.Fatal("session key missing")
	}
	if err := c.DeleteSessions(ctx, nil); err != nil {
		t.Fatalf("DeleteSessions empty: %v", err)
	}
	if err := c.DeleteSessions(ctx, []uint64{42, 43}); err != nil {
		t.Fatalf("DeleteSessions: %v", err)
	}
	if mr.Exists(redisx.SessionKey(42)) {
		t.Fatal("session key not deleted")
	}
	if err := c.SetWsTicket(ctx, "tkt", "1:dev:2", time.Minute); err != nil {
		t.Fatalf("SetWsTicket: %v", err)
	}
	if got, err := mr.Get(redisx.WSTicketKey("tkt")); err != nil || got != "1:dev:2" {
		t.Fatalf("ticket=%q err=%v", got, err)
	}
}

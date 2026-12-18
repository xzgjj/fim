package conversation_test

import (
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"fim/app/conversation/rpc/logic"
)

func TestRedisCacheAdapterRoundTrip(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer func() { _ = rdb.Close() }()
	cache := &logic.RedisCache{RDB: rdb, TTL: time.Minute}
	ctx := ctx
	if _, ok, err := cache.GetLastSeq(ctx, 10); err != nil || ok {
		t.Fatalf("initial GetLastSeq ok=%v err=%v", ok, err)
	}
	if err := cache.SetLastSeq(ctx, 10, 42); err != nil {
		t.Fatalf("SetLastSeq: %v", err)
	}
	seq, ok, err := cache.GetLastSeq(ctx, 10)
	if err != nil || !ok || seq != 42 {
		t.Fatalf("GetLastSeq after set seq=%d ok=%v err=%v", seq, ok, err)
	}
	if err := cache.DelLastSeq(ctx, 10); err != nil {
		t.Fatalf("DelLastSeq: %v", err)
	}
	if _, ok, err := cache.GetLastSeq(ctx, 10); err != nil || ok {
		t.Fatalf("GetLastSeq after del ok=%v err=%v", ok, err)
	}
}

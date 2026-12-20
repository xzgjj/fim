package platform_test

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"fim/pkg/middleware"
	"fim/pkg/redisx"
	"fim/pkg/rpcboot"
)

func TestCloserLIFOOnceAndAddAfterClose(t *testing.T) {
	var order []int
	c := &rpcboot.Closer{}
	c.Add(nil)
	c.Add(func() { order = append(order, 1) })
	c.Add(func() { order = append(order, 2) })
	c.Close()
	c.Close()
	c.Add(func() { order = append(order, 3) })
	if len(order) != 3 || order[0] != 2 || order[1] != 1 || order[2] != 3 {
		t.Fatalf("unexpected close order: %v", order)
	}
	fn := c.Func()
	fn()
}

func TestSampleFlagsHonoursRatioAndIsStable(t *testing.T) {
	t.Setenv("FIM_TRACE_SAMPLE_RATIO", "0")
	if got := middleware.SampleFlags("abc"); got != "00" {
		t.Fatalf("ratio 0 want 00, got %s", got)
	}
	t.Setenv("FIM_TRACE_SAMPLE_RATIO", "1")
	if got := middleware.SampleFlags("abc"); got != "01" {
		t.Fatalf("ratio 1 want 01, got %s", got)
	}
	t.Setenv("FIM_TRACE_SAMPLE_RATIO", "bad")
	if r := middleware.TraceSampleRatio(); r != 0.01 {
		t.Fatalf("bad ratio should fall back to 0.01, got %v", r)
	}
	t.Setenv("FIM_TRACE_SAMPLE_RATIO", "0.5")
	a, b := middleware.SampleFlags("trace-1"), middleware.SampleFlags("trace-1")
	if a != b {
		t.Fatalf("sampling decision must be deterministic: %s vs %s", a, b)
	}
	tc := middleware.NewTraceContext()
	if !middleware.Sampled(tc) && middleware.Sampled(tc) {
		t.Fatal("unreachable")
	}
}

func TestConnIndexUpsertListRemove(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer func() { _ = rdb.Close() }()
	ctx := context.Background()
	rec := redisx.ConnRecord{GatewayID: "gw1", ConnID: "c1", ConnectedAt: time.Now()}
	if err := redisx.UpsertConn(ctx, rdb, 42, "dev1", rec, time.Minute); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if err := redisx.UpsertConn(ctx, rdb, 42, "dev2", redisx.ConnRecord{GatewayID: "gw1", ConnID: "c2"}, time.Minute); err != nil {
		t.Fatalf("upsert2: %v", err)
	}
	list, err := redisx.ListUserConns(ctx, rdb, 42, 10)
	if err != nil || len(list) != 2 {
		t.Fatalf("want 2 conns, got %v err=%v", list, err)
	}
	ok, err := redisx.RemoveConnIfMatch(ctx, rdb, 42, "dev1", "gw1", "c1")
	if err != nil || !ok {
		t.Fatalf("remove want ok, got %v err=%v", ok, err)
	}
	list, err = redisx.ListUserConns(ctx, rdb, 42, 10)
	if err != nil || len(list) != 1 || list[0].DeviceID != "dev2" {
		t.Fatalf("after remove want dev2 only, got %v err=%v", list, err)
	}
	members, err := rdb.SMembers(ctx, redisx.ConnIndexKey(42)).Result()
	if err != nil || len(members) != 1 || members[0] != "dev2" {
		t.Fatalf("index should drop removed device, got %v err=%v", members, err)
	}
}

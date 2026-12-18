package gateway_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"fim/app/gateway/push"
	"fim/pkg/redisx"
)

// A remote delivery failure must not mark the event consumed: after the peer
// recovers the redelivered event is delivered, and only then deduped.
func TestConsumerDeliveryFailureNotMarkedConsumed(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer func() { _ = rdb.Close() }()
	ctx := context.Background()
	if err := rdb.HSet(ctx, redisx.ConnKey(1, "d1"), "gatewayId", "gw-b", "connId", "c1").Err(); err != nil {
		t.Fatal(err)
	}
	peers := &fakePeerClient{kickErr: errors.New("peer down")}
	hub := &fakeLocalHub{}
	router := &push.Router{
		SelfID: "gw-a", Redis: rdb, Hub: hub, Peers: peers,
		ScanCount: 10, Timeout: time.Second, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	prod := &fakePushProducer{}
	loop, err := push.NewConsumerLoop(push.ConsumerOptions{
		Broker: &fakePushBroker{}, Producer: prod, Translator: &push.Translator{}, Router: router,
		Redis: rdb, Retry: 2, RetryBackoff: time.Millisecond, Timeout: time.Second,
		DedupTTL: time.Minute, DLQTopic: push.TopicDLQ,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	ev := mustEnvelope(t, "evt-retry", "user.banned", push.AuthPayload{UserID: 1})
	raw, _ := json.Marshal(ev)
	msg := push.Message{Topic: push.TopicAuth, Key: "1", Value: raw}
	if err := loop.Handle(ctx, msg); err != nil {
		t.Fatalf("handle with DLQ fallback: %v", err)
	}
	if prod.count() != 1 {
		t.Fatalf("want DLQ after retries, got %d", prod.count())
	}
	if n, _ := rdb.Exists(ctx, redisx.ConsumedKey("evt-retry")).Result(); n != 0 {
		t.Fatalf("failed delivery must not be marked consumed")
	}
	peers.kickErr = nil
	if err := loop.Handle(ctx, msg); err != nil {
		t.Fatalf("redelivery handle: %v", err)
	}
	if len(peers.kicks) != 1 {
		t.Fatalf("redelivery should kick once, got %d", len(peers.kicks))
	}
	if n, _ := rdb.Exists(ctx, redisx.ConsumedKey("evt-retry")).Result(); n != 1 {
		t.Fatalf("successful delivery must be marked consumed")
	}
	if err := loop.Handle(ctx, msg); err != nil {
		t.Fatalf("duplicate handle: %v", err)
	}
	if len(peers.kicks) != 1 {
		t.Fatalf("duplicate must be skipped, kicks=%d", len(peers.kicks))
	}
}

func TestRouterReturnsRemoteErrors(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer func() { _ = rdb.Close() }()
	ctx := context.Background()
	_ = rdb.HSet(ctx, redisx.ConnKey(2, "d2"), "gatewayId", "gw-b", "connId", "c2").Err()
	peers := &fakePeerClient{pushErr: errors.New("peer down"), kickErr: errors.New("peer down")}
	r := &push.Router{
		SelfID: "gw-a", Redis: rdb, Hub: &fakeLocalHub{}, Peers: peers,
		ScanCount: 10, Timeout: time.Second, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	if err := r.Deliver(ctx, 2, "", []byte(`{}`)); err == nil {
		t.Fatal("want remote push error")
	}
	if err := r.Kick(ctx, 2, "", "banned"); err == nil {
		t.Fatal("want remote kick error")
	}
}

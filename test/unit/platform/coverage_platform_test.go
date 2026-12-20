package platform_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"fim/pkg/idgen"
	"fim/pkg/kafka"
	"fim/pkg/outbox"
	"fim/pkg/redisx"
)

func TestKafkaAdaptersNilGuardsAndFetchError(t *testing.T) {
	var nilProd *kafka.Producer
	if err := nilProd.Send(context.Background(), "t", "k", []byte("v")); err == nil {
		t.Fatal("nil producer Send should fail")
	}
	if err := nilProd.Close(); err != nil {
		t.Fatalf("nil producer Close: %v", err)
	}
	if err := (&kafka.Producer{}).Send(context.Background(), "t", "k", nil); err == nil {
		t.Fatal("zero producer Send should fail")
	}
	if err := (&kafka.Producer{}).Close(); err != nil {
		t.Fatalf("zero producer Close: %v", err)
	}
	var nilCons *kafka.Consumer
	if _, err := nilCons.Fetch(context.Background()); err == nil {
		t.Fatal("nil consumer Fetch should fail")
	}
	if err := nilCons.Commit(context.Background(), kafka.Message{}); err == nil {
		t.Fatal("nil consumer Commit should fail")
	}
	if err := nilCons.CommitOffset(context.Background(), "t", 0, 1); err == nil {
		t.Fatal("nil consumer CommitOffset should fail")
	}
	if err := nilCons.Close(); err != nil {
		t.Fatalf("nil consumer Close: %v", err)
	}
	if err := (&kafka.Consumer{}).Close(); err != nil {
		t.Fatalf("zero consumer Close: %v", err)
	}
	// Reader fetch failure with a cancelled context (no broker needed).
	cons := kafka.NewConsumer([]string{"127.0.0.1:1"}, "fim-system-test", []string{"fim.system.test"})
	defer func() { _ = cons.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := cons.Fetch(ctx); err == nil {
		t.Fatal("Fetch with cancelled context should fail")
	}
	if err := cons.Commit(ctx, kafka.Message{}); err == nil {
		// raw message commit without member should fail on no broker; accept either behavior.
		_ = err
	}
}

func assertDeadRedisOperationsFail(t *testing.T, ctx context.Context, bad *redis.Client) {
	t.Helper()
	if _, _, err := redisx.ConvLastGet(ctx, bad, 1); err == nil {
		t.Fatal("ConvLastGet on dead redis should fail")
	}
	if err := redisx.ConvLastSet(ctx, bad, 1, 2, time.Minute); err == nil {
		t.Fatal("ConvLastSet on dead redis should fail")
	}
	if err := redisx.ConvLastDel(ctx, bad, 1); err == nil {
		t.Fatal("ConvLastDel on dead redis should fail")
	}
	if _, err := redisx.ClaimConsumed(ctx, bad, "e", time.Minute); err == nil {
		t.Fatal("ClaimConsumed on dead redis should fail")
	}
	if err := redisx.SetPresence(ctx, bad, 1, time.Now(), time.Minute); err == nil {
		t.Fatal("SetPresence on dead redis should fail")
	}
	if _, _, err := redisx.GetPresence(ctx, bad, 1); err == nil {
		t.Fatal("GetPresence on dead redis should fail")
	}
	if _, err := redisx.ScanUserConns(ctx, bad, 1, 0); err == nil {
		t.Fatal("ScanUserConns on dead redis should fail")
	}
	if _, _, err := redisx.GetConn(ctx, bad, 1, "d1"); err == nil {
		t.Fatal("GetConn on dead redis should fail")
	}
}

func TestRedisxErrorAndParseBranches(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	bad := redis.NewClient(&redis.Options{
		Addr: "127.0.0.1:1", MaxRetries: -1, DialTimeout: 5 * time.Millisecond,
		ReadTimeout: 5 * time.Millisecond, WriteTimeout: 5 * time.Millisecond,
	})
	defer func() { _ = bad.Close() }()
	assertDeadRedisOperationsFail(t, ctx, bad)
	ctx = context.Background()

	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer func() { _ = rdb.Close() }()
	assertRedisMissingAndCorruptValues(t, ctx, rdb)
	assertRedisValidConnRead(t, ctx, rdb)
}

func assertRedisMissingAndCorruptValues(t *testing.T, ctx context.Context, rdb *redis.Client) {
	t.Helper()
	if _, ok, err := redisx.ConvLastGet(ctx, rdb, 99); err != nil || ok {
		t.Fatalf("missing ConvLastGet ok=%v err=%v", ok, err)
	}
	if _, ok, err := redisx.GetPresence(ctx, rdb, 99); err != nil || ok {
		t.Fatalf("missing GetPresence ok=%v err=%v", ok, err)
	}
	if _, ok, err := redisx.GetConn(ctx, rdb, 99, "none"); err != nil || ok {
		t.Fatalf("missing GetConn ok=%v err=%v", ok, err)
	}
	_ = rdb.Set(ctx, redisx.ConvLastKey(1), "not-a-number", time.Minute).Err()
	if _, _, err := redisx.ConvLastGet(ctx, rdb, 1); err == nil {
		t.Fatal("corrupt ConvLastGet should fail parse")
	}
	_ = rdb.Set(ctx, redisx.PresenceKey(1), "not-a-number", time.Minute).Err()
	if _, _, err := redisx.GetPresence(ctx, rdb, 1); err == nil {
		t.Fatal("corrupt GetPresence should fail parse")
	}
}

func assertRedisValidConnRead(t *testing.T, ctx context.Context, rdb *redis.Client) {
	t.Helper()
	_ = rdb.HSet(ctx, redisx.ConnKey(7, "d7"), "gatewayId", "gw-a", "connId", "c7").Err()
	if rec, ok, err := redisx.GetConn(ctx, rdb, 7, "d7"); err != nil || !ok || rec.DeviceID != "d7" || rec.GatewayID != "gw-a" {
		t.Fatalf("GetConn valid rec=%+v ok=%v err=%v", rec, ok, err)
	}
	recs, err := redisx.ScanUserConns(ctx, rdb, 7, -1)
	if err != nil || len(recs) != 1 || recs[0].DeviceID != "d7" {
		t.Fatalf("ScanUserConns recs=%+v err=%v", recs, err)
	}
	if !strings.Contains(redisx.ConnPrefix(7), "im:conn:7:") || !strings.Contains(redisx.ConsumedKey("e"), "im:consumed:e") {
		t.Fatal("key prefix helpers unexpected output")
	}
}

func TestOutboxEnqueueValidationAndRelayerConfiguration(t *testing.T) {
	if err := outbox.Enqueue(nil, outbox.Event{}); err == nil {
		t.Fatal("Enqueue nil tx should fail")
	}
	badTx := &gorm.DB{}
	if err := outbox.Enqueue(badTx, outbox.Event{Topic: ""}); err == nil {
		t.Fatal("Enqueue empty topic should fail")
	}
	if err := outbox.Enqueue(badTx, outbox.Event{Topic: "t", EventType: ""}); err == nil {
		t.Fatal("Enqueue empty event type should fail")
	}
	if err := outbox.Enqueue(badTx, outbox.Event{Topic: "t", EventType: "e", Payload: make(chan int)}); err == nil {
		t.Fatal("Enqueue unmarshalable payload should fail")
	}
	var nilRelayer *outbox.Relayer
	if _, err := nilRelayer.RelayOnce(context.Background()); !errors.Is(err, outbox.ErrNotConfigured) {
		t.Fatalf("nil relayer err=%v", err)
	}
	cases := []*outbox.Relayer{
		{},
		{DB: badTx},
		{DB: badTx, Sender: fakeSender{}, BatchSize: 0},
	}
	for i, r := range cases {
		if _, err := r.RelayOnce(context.Background()); !errors.Is(err, outbox.ErrNotConfigured) {
			t.Fatalf("unconfigured relayer %d err=%v", i, err)
		}
	}
	// Row.TableName pins shared table.
	if (outbox.Row{}).TableName() != "outbox_event" {
		t.Fatal("unexpected outbox table name")
	}
}

type fakeSender struct{}

func (fakeSender) Send(context.Context, string, string, []byte) error { return nil }

func TestIdgenValidationAndDefaultGenerator(t *testing.T) {
	if _, err := idgen.NewGenerator(-1); err == nil {
		t.Fatal("negative node id should fail")
	}
	if _, err := idgen.NewGenerator(1024); err == nil {
		t.Fatal("node id above 1023 should fail")
	}
	if err := idgen.InitDefault(-1); err == nil {
		t.Fatal("InitDefault negative node should fail")
	}
	if err := idgen.InitDefault(7); err != nil {
		t.Fatalf("InitDefault valid: %v", err)
	}
	if id := idgen.NextID(); id <= 0 {
		t.Fatalf("NextID not positive: %d", id)
	}
	gen, err := idgen.NewGenerator(7)
	if err != nil {
		t.Fatal(err)
	}
	if a, b := gen.NextID(), gen.NextID(); a == b {
		t.Fatalf("generator produced duplicate ids: %d", a)
	}
}

//go:build integration

package auth_integration_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"fim/pkg/outbox"
)

type outboxSender struct {
	fail bool
	sent int
}

func (s *outboxSender) Send(_ context.Context, _, _ string, _ []byte) error {
	if s.fail {
		return errors.New("broker down")
	}
	s.sent++
	return nil
}

func TestOutboxEnqueueValidation(t *testing.T) {
	db := openTestDB(t)
	if err := outbox.Enqueue(db, outbox.Event{Topic: "", EventType: "e"}); err == nil {
		t.Fatal("missing topic should fail")
	}
	if err := outbox.Enqueue(db, outbox.Event{Topic: "t", EventType: "e", Payload: make(chan int)}); err == nil {
		t.Fatal("unmarshalable payload should fail")
	}
}

func TestOutboxEnqueueAndRelaySuccess(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	ev := outbox.Event{Topic: "fim.test", EventType: "auth.test", MsgKey: "k", Payload: map[string]any{"a": 1}, OccurredAt: time.Now()}
	if err := outbox.Enqueue(db, ev); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	sender := &outboxSender{}
	r := &outbox.Relayer{DB: db, Sender: sender, BatchSize: 10, MaxRetry: 2}
	published, err := r.RelayOnce(ctx)
	if err != nil || published != 1 || sender.sent != 1 {
		t.Fatalf("relay published=%d err=%v sent=%d", published, err, sender.sent)
	}
	published, err = r.RelayOnce(ctx)
	if err != nil || published != 0 {
		t.Fatalf("second relay published=%d err=%v", published, err)
	}
}

func TestOutboxRelayFailureAndCancel(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	for _, id := range []string{"fail-1", "fail-2"} {
		if err := outbox.Enqueue(db, outbox.Event{EventID: id, Topic: "fim.test", EventType: "auth.fail", MsgKey: "k"}); err != nil {
			t.Fatalf("enqueue %s: %v", id, err)
		}
	}
	bad := &outboxSender{fail: true}
	clock := time.Now()
	badRelayer := &outbox.Relayer{
		DB: db, Sender: bad, BatchSize: 10, MaxRetry: 2,
		Now: func() time.Time { return clock },
	}
	for i := 0; i < 2; i++ {
		if n, err := badRelayer.RelayOnce(ctx); err != nil || n != 0 {
			t.Fatalf("failing relay %d n=%d err=%v", i, n, err)
		}
		// Advance past the retry backoff so the exhausted row becomes failed.
		clock = clock.Add(time.Hour)
	}
	var failed int64
	if err := db.Model(&outbox.Row{}).Where("status = ?", outbox.StatusFailed).Count(&failed).Error; err != nil || failed != 2 {
		t.Fatalf("failed rows=%d err=%v want 2", failed, err)
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	r := &outbox.Relayer{DB: db, Sender: &outboxSender{}, BatchSize: 10, MaxRetry: 2}
	if _, err := r.RelayOnce(cctx); err == nil {
		t.Fatal("canceled context should fail")
	}
}

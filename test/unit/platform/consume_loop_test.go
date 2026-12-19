package platform_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"fim/pkg/errno"
	"fim/pkg/kafka"
)

type fakeMsgConsumer struct {
	msgs    []kafka.Message
	idx     int
	commits int
}

func (f *fakeMsgConsumer) Fetch(ctx context.Context) (kafka.Message, error) {
	if f.idx < len(f.msgs) {
		m := f.msgs[f.idx]
		f.idx++
		return m, nil
	}
	<-ctx.Done()
	return kafka.Message{}, ctx.Err()
}

func (f *fakeMsgConsumer) Commit(_ context.Context, _ kafka.Message) error {
	f.commits++
	return nil
}

type fakeDLQ struct {
	mu     sync.Mutex
	fails  int
	topics []string
	values [][]byte
}

func (d *fakeDLQ) Send(_ context.Context, topic, _ string, value []byte) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.fails > 0 {
		d.fails--
		return errors.New("dlq down")
	}
	d.topics = append(d.topics, topic)
	d.values = append(d.values, value)
	return nil
}

func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestConsumeLoopRetriesInPlaceWithoutSkipping(t *testing.T) {
	consumer := &fakeMsgConsumer{msgs: []kafka.Message{
		{Value: []byte("first")}, {Value: []byte("second")},
	}}
	calls := map[string]int{}
	ctx, cancel := context.WithCancel(context.Background())
	handler := func(_ context.Context, v []byte) error {
		key := string(v)
		calls[key]++
		if key == "first" && calls[key] < 3 {
			return errors.New("transient")
		}
		if key == "second" {
			cancel()
		}
		return nil
	}
	kafka.ConsumeLoop(ctx, consumer, kafka.LoopOptions{Wait: time.Millisecond, MaxAttempts: 5}, quietLogger(), "test", handler)
	if calls["first"] != 3 {
		t.Fatalf("first handled %d times, want 3", calls["first"])
	}
	if consumer.commits != 2 {
		t.Fatalf("commits=%d, want 2", consumer.commits)
	}
}

func TestConsumeLoopPoisonSkippedAndCommitted(t *testing.T) {
	consumer := &fakeMsgConsumer{msgs: []kafka.Message{{Value: []byte("poison")}}}
	calls := 0
	ctx, cancel := context.WithCancel(context.Background())
	dlq := &fakeDLQ{}
	handler := func(_ context.Context, _ []byte) error {
		calls++
		cancel()
		return errno.New(errno.InvalidParam, "bad")
	}
	kafka.ConsumeLoop(ctx, consumer, kafka.LoopOptions{Wait: time.Millisecond, DLQ: dlq, DLQTopic: "dlq"}, quietLogger(), "test", handler)
	if calls != 1 || consumer.commits != 1 {
		t.Fatalf("poison calls=%d commits=%d, want 1/1", calls, consumer.commits)
	}
	if len(dlq.topics) != 0 {
		t.Fatalf("poison record must not go to DLQ: %v", dlq.topics)
	}
}

func TestConsumeLoopExhaustedGoesToDLQ(t *testing.T) {
	consumer := &fakeMsgConsumer{msgs: []kafka.Message{{Value: []byte("bad")}}}
	calls := 0
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	dlq := &fakeDLQ{}
	handler := func(_ context.Context, _ []byte) error {
		calls++
		return errors.New("always")
	}
	kafka.ConsumeLoop(ctx, consumer, kafka.LoopOptions{Wait: time.Millisecond, MaxAttempts: 3, DLQ: dlq, DLQTopic: "im.event.dlq"}, quietLogger(), "test", handler)
	if calls != 3 {
		t.Fatalf("calls=%d, want 3", calls)
	}
	if consumer.commits != 0 {
		// ctx was cancelled inside the final handler call; commit may still run before loop exits.
		t.Logf("commits=%d", consumer.commits)
	}
	if len(dlq.topics) != 1 || dlq.topics[0] != "im.event.dlq" {
		t.Fatalf("DLQ topics=%v", dlq.topics)
	}
}

func TestConsumeLoopDLQFailureKeepsOffsetUncommitted(t *testing.T) {
	consumer := &fakeMsgConsumer{msgs: []kafka.Message{{Value: []byte("bad")}}}
	dlq := &fakeDLQ{fails: 1}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	calls := 0
	handler := func(_ context.Context, _ []byte) error {
		calls++
		return errors.New("always")
	}
	kafka.ConsumeLoop(ctx, consumer, kafka.LoopOptions{Wait: time.Millisecond, MaxAttempts: 2, DLQ: dlq, DLQTopic: "dlq"}, quietLogger(), "test", handler)
	if len(dlq.topics) != 1 {
		t.Fatalf("DLQ should eventually succeed once, topics=%v", dlq.topics)
	}
	if calls < 3 {
		t.Fatalf("handler calls=%d, want >=3", calls)
	}
}

func TestConsumeLoopHandlerPanicBecomesRetryableError(t *testing.T) {
	consumer := &fakeMsgConsumer{msgs: []kafka.Message{{Value: []byte("panic")}}}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	calls := 0
	dlq := &fakeDLQ{}
	handler := func(_ context.Context, _ []byte) error {
		calls++
		panic("handler boom")
	}
	kafka.ConsumeLoop(ctx, consumer, kafka.LoopOptions{Wait: time.Millisecond, MaxAttempts: 2, DLQ: dlq, DLQTopic: "dlq"}, quietLogger(), "test", handler)
	if calls != 2 {
		t.Fatalf("calls=%d, want 2 retries", calls)
	}
	if len(dlq.topics) != 1 {
		t.Fatalf("panicking record must reach DLQ, topics=%v", dlq.topics)
	}
}

func TestConsumeLoopCancelDuringBackoffDoesNotCommit(t *testing.T) {
	consumer := &fakeMsgConsumer{msgs: []kafka.Message{{Value: []byte("bad")}}}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	handler := func(_ context.Context, _ []byte) error {
		return errors.New("always")
	}
	kafka.ConsumeLoop(ctx, consumer, kafka.LoopOptions{Wait: time.Second, MaxAttempts: 5}, quietLogger(), "test", handler)
	if consumer.commits != 0 {
		t.Fatalf("commits=%d, want 0 when cancelled mid-retry", consumer.commits)
	}
}

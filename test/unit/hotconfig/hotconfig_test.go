package hotconfig_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"fim/pkg/hotconfig"
)

type fetchFunc func(ctx context.Context, keys []string) (map[string]json.RawMessage, error)

func (f fetchFunc) Fetch(ctx context.Context, keys []string) (map[string]json.RawMessage, error) {
	return f(ctx, keys)
}

func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestPollOnceAppliesOnSuccessAndSkipsOnError(t *testing.T) {
	calls := 0
	fetcher := fetchFunc(func(_ context.Context, keys []string) (map[string]json.RawMessage, error) {
		calls++
		if len(keys) != 1 || keys[0] != "conv.recall_window" {
			t.Fatalf("unexpected keys: %v", keys)
		}
		if calls == 1 {
			return map[string]json.RawMessage{"conv.recall_window": json.RawMessage(`120`)}, nil
		}
		return nil, errors.New("boom")
	})
	applied := make([]int, 0, 1)
	watcher := hotconfig.Watcher{
		Fetcher: fetcher,
		Keys:    []string{"conv.recall_window"},
		Apply: func(values map[string]json.RawMessage) {
			n, ok := hotconfig.PositiveInt(values["conv.recall_window"])
			if !ok {
				t.Fatal("expected positive int")
			}
			applied = append(applied, n)
		},
	}
	if err := watcher.PollOnce(t.Context()); err != nil {
		t.Fatalf("first poll: %v", err)
	}
	if err := watcher.PollOnce(t.Context()); err == nil {
		t.Fatal("expected fetch error")
	}
	if len(applied) != 1 || applied[0] != 120 {
		t.Fatalf("applied=%v, error must not apply values", applied)
	}
}

func TestPollOnceTimeoutAndNilHandling(t *testing.T) {
	if err := (&hotconfig.Watcher{}).PollOnce(t.Context()); err != nil {
		t.Fatalf("nil watcher PollOnce must be no-op: %v", err)
	}
	watcher := hotconfig.Watcher{
		Fetcher: fetchFunc(func(ctx context.Context, _ []string) (map[string]json.RawMessage, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}),
		Keys:    []string{"k"},
		Timeout: 10 * time.Millisecond,
		Apply:   func(map[string]json.RawMessage) { t.Fatal("must not apply on timeout") },
	}
	if err := watcher.PollOnce(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout err=%v", err)
	}
	empty := hotconfig.Watcher{
		Fetcher: fetchFunc(func(context.Context, []string) (map[string]json.RawMessage, error) {
			return nil, nil
		}),
		Keys: []string{"k"},
		Apply: func(values map[string]json.RawMessage) {
			if values == nil {
				t.Fatal("nil map must be normalized")
			}
		},
	}
	if err := empty.PollOnce(t.Context()); err != nil {
		t.Fatalf("empty poll: %v", err)
	}
}

func TestRunPeriodicRefreshKeepsLastValueOnError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var mu sync.Mutex
	calls := 0
	fetcher := fetchFunc(func(context.Context, []string) (map[string]json.RawMessage, error) {
		mu.Lock()
		defer mu.Unlock()
		calls++
		switch calls {
		case 1:
			return map[string]json.RawMessage{"k": json.RawMessage(`1`)}, nil
		case 2:
			return nil, errors.New("transient")
		default:
			return map[string]json.RawMessage{"k": json.RawMessage(`3`)}, nil
		}
	})
	got := make(chan int, 8)
	done := make(chan struct{})
	watcher := hotconfig.Watcher{
		Fetcher:  fetcher,
		Keys:     []string{"k"},
		Interval: 10 * time.Millisecond,
		Logger:   quietLogger(),
		Apply: func(values map[string]json.RawMessage) {
			n, ok := hotconfig.PositiveInt(values["k"])
			if !ok {
				t.Fatal("expected positive int")
			}
			got <- n
		},
	}
	go func() {
		defer close(done)
		watcher.Run(ctx)
	}()
	waitValue := func() int {
		t.Helper()
		select {
		case v := <-got:
			return v
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for hot config value")
			return 0
		}
	}
	if v := waitValue(); v != 1 {
		t.Fatalf("first value=%d", v)
	}
	if v := waitValue(); v != 3 {
		t.Fatalf("second applied value=%d, failed poll must not apply", v)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Run did not stop after cancel")
	}
	mu.Lock()
	defer mu.Unlock()
	if calls < 3 {
		t.Fatalf("calls=%d", calls)
	}
}

func TestRunRejectsInvalidConfig(t *testing.T) {
	called := false
	fetcher := fetchFunc(func(context.Context, []string) (map[string]json.RawMessage, error) {
		called = true
		return nil, nil
	})
	done := make(chan struct{})
	go func() {
		defer close(done)
		(&hotconfig.Watcher{Fetcher: fetcher, Keys: []string{"k"}, Interval: 0, Apply: func(map[string]json.RawMessage) {}}).Run(context.Background())
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Run with zero interval must return immediately")
	}
	if called {
		t.Fatal("invalid watcher must not fetch")
	}
}

func TestParseHelpers(t *testing.T) {
	if n, ok := hotconfig.PositiveInt64(json.RawMessage(`42`)); !ok || n != 42 {
		t.Fatalf("PositiveInt64=%d,%v", n, ok)
	}
	for _, raw := range []string{`0`, `-1`, `"1"`, `1.5`, `null`, `{}`} {
		if _, ok := hotconfig.PositiveInt64(json.RawMessage(raw)); ok {
			t.Fatalf("PositiveInt64(%s) should fail", raw)
		}
	}
	if _, ok := hotconfig.PositiveInt(json.RawMessage(`2147483648`)); ok {
		t.Fatal("PositiveInt must reject values above int32")
	}
	if n, ok := hotconfig.PositiveInt(json.RawMessage(`100`)); !ok || n != 100 {
		t.Fatalf("PositiveInt=%d,%v", n, ok)
	}
	if b, ok := hotconfig.Bool(json.RawMessage(`true`)); !ok || !b {
		t.Fatalf("Bool=%v,%v", b, ok)
	}
	if _, ok := hotconfig.Bool(json.RawMessage(`"true"`)); ok {
		t.Fatal("Bool must reject non-bool")
	}
}

func TestSnapshotCopiesValues(t *testing.T) {
	snap := hotconfig.NewSnapshot()
	if _, ok := snap.Get("missing"); ok {
		t.Fatal("missing key must not be found")
	}
	original := json.RawMessage(`"v1"`)
	snap.Replace(map[string]json.RawMessage{"k": original})
	original[1] = 'X'
	got, ok := snap.Get("k")
	if !ok || string(got) != `"v1"` {
		t.Fatalf("snapshot mutated through input: %s", got)
	}
	got[1] = 'Y'
	again, _ := snap.Get("k")
	if string(again) != `"v1"` {
		t.Fatalf("snapshot mutated through Get: %s", again)
	}
	snap.Replace(map[string]json.RawMessage{"other": json.RawMessage(`1`)})
	if _, ok := snap.Get("k"); ok {
		t.Fatal("Replace must drop old keys")
	}
}

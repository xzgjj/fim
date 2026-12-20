package platform_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"fim/pkg/lifecycle"
	"fim/pkg/safe"
)

func TestSafeCaptureConvertsPanicToError(t *testing.T) {
	err := safe.Capture(quietLogger(), "unit", func() error { panic("boom") })
	if err == nil {
		t.Fatal("want error from panic")
	}
	safe.Call(quietLogger(), "unit", func() { panic("goroutine boom") })
	if err := safe.Capture(quietLogger(), "unit", func() error { return errors.New("plain") }); err == nil {
		t.Fatal("want plain error passthrough")
	}
}

func TestLifecycleGroupStopWaitsAndRecoversPanic(t *testing.T) {
	g := lifecycle.New(context.Background(), quietLogger())
	var ran atomic.Bool
	g.Go("loop", func(ctx context.Context) {
		ran.Store(true)
		<-ctx.Done()
	})
	g.Go("panics", func(ctx context.Context) {
		panic("background boom")
	})
	deadline := time.Now().Add(time.Second)
	for !ran.Load() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !g.Stop(2 * time.Second) {
		t.Fatal("group did not stop in time")
	}
	if !ran.Load() {
		t.Fatal("loop never started")
	}
	if g.Context().Err() == nil {
		t.Fatal("context should be cancelled after Stop")
	}
}

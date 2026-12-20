package auth_test

import (
	"context"
	"testing"
	"time"

	"fim/pkg/outbox"
)

func TestRunLoopWakesImmediatelyAndStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	wake := make(chan struct{}, 1)
	ran := make(chan struct{}, 4)
	done := make(chan struct{})
	go func() {
		defer close(done)
		outbox.RunLoop(ctx, time.Hour, wake, func() { ran <- struct{}{} })
	}()
	wake <- struct{}{}
	select {
	case <-ran:
	case <-time.After(time.Second):
		t.Fatal("wake did not trigger fn before interval")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("RunLoop did not stop after cancel")
	}
}

func TestRunLoopPollsWithoutWakeAndHandlesNilFn(t *testing.T) {
	outbox.RunLoop(context.Background(), time.Hour, nil, nil) // nil fn returns at once

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	count := make(chan struct{}, 4)
	done := make(chan struct{})
	go func() {
		defer close(done)
		outbox.RunLoop(ctx, 5*time.Millisecond, nil, func() { count <- struct{}{} })
	}()
	for i := 0; i < 2; i++ {
		select {
		case <-count:
		case <-time.After(time.Second):
			t.Fatalf("ticker call %d missing", i+1)
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("RunLoop ticker loop did not stop after cancel")
	}
}

func TestRelayerNotifyCoalescesAndNilIsSafe(t *testing.T) {
	r := &outbox.Relayer{}
	r.Notify()
	r.Notify()
	wake := r.Wake()
	select {
	case <-wake:
	case <-time.After(time.Second):
		t.Fatal("Notify did not signal Wake channel")
	}
	select {
	case <-wake:
		t.Fatal("concurrent Notify should coalesce into a single pending wake")
	default:
	}

	var nilRelayer *outbox.Relayer
	nilRelayer.Notify()
	if nilRelayer.Wake() != nil {
		t.Fatal("nil relayer Wake should return nil channel")
	}
}

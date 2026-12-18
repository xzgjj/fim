// Package lifecycle tracks background goroutines of a service so shutdown can
// cancel them and wait before closing shared resources (DB/Redis/Kafka).
package lifecycle

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"fim/pkg/safe"
)

// Group owns a cancellable context and the WaitGroup of its goroutines.
type Group struct {
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	logger *slog.Logger
}

// New creates a Group derived from parent (context.Background() when nil).
func New(parent context.Context, logger *slog.Logger) *Group {
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	return &Group{ctx: ctx, cancel: cancel, logger: logger}
}

// Context returns the group's cancellable context.
func (g *Group) Context() context.Context { return g.ctx }

// Go starts fn in a tracked goroutine with panic recovery. fn should return
// promptly once ctx is cancelled.
func (g *Group) Go(label string, fn func(ctx context.Context)) {
	g.wg.Add(1)
	go func() {
		defer g.wg.Done()
		safe.Call(g.logger, label, func() { fn(g.ctx) })
	}()
}

// Stop cancels the group and waits up to timeout for every goroutine to exit.
// It reports whether all goroutines exited in time.
func (g *Group) Stop(timeout time.Duration) bool {
	g.cancel()
	done := make(chan struct{})
	go func() {
		g.wg.Wait()
		close(done)
	}()
	if timeout <= 0 {
		<-done
		return true
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-done:
		return true
	case <-timer.C:
		if g.logger != nil {
			g.logger.Warn("lifecycle stop timed out waiting for background loops")
		}
		return false
	}
}

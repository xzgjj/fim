package rpcboot

import "sync"

// Closer collects cleanup functions and runs them in reverse registration
// order exactly once. It is the shared "release on every error path" helper
// for service composition roots (replaces hand-written Close chains).
type Closer struct {
	mu     sync.Mutex
	fns    []func()
	closed bool
}

// Add registers a cleanup function (nil is ignored).
func (c *Closer) Add(fn func()) {
	if fn == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		fn()
		return
	}
	c.fns = append(c.fns, fn)
}

// Close runs registered cleanups in LIFO order. Safe to call multiple times.
func (c *Closer) Close() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	fns := c.fns
	c.fns = nil
	c.mu.Unlock()
	for i := len(fns) - 1; i >= 0; i-- {
		fns[i]()
	}
}

// Func returns c.Close as a cleanup callback for composition roots that
// expose a func() cleanup value.
func (c *Closer) Func() func() { return c.Close }

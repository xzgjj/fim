// Package idgen provides Snowflake-style 64-bit IDs that are unique per
// process node and roughly time ordered.
package idgen

import (
	"errors"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// epochMillis is the structural epoch (2024-01-01T00:00:00Z), not a tunable parameter.
	// Layout is 41-bit millisecond delta + 10-bit node + 2-bit sequence (53 bits
	// total) so every ID stays within JavaScript's Number.MAX_SAFE_INTEGER and
	// survives JSON serialization in browsers without rounding.
	epochMillis  int64 = 1704067200000
	nodeBits     uint8 = 10
	sequenceBits uint8 = 2
	maxNodeID    int64 = (1 << nodeBits) - 1
	maxSequence  int64 = (1 << sequenceBits) - 1
)

// Generator produces Snowflake IDs for a single node.
type Generator struct {
	mu       sync.Mutex
	nodeID   int64
	lastMS   int64
	sequence int64
	now      func() time.Time
}

// NewGenerator creates a generator for nodeID in [0, 1023].
func NewGenerator(nodeID int64) (*Generator, error) {
	if nodeID < 0 || nodeID > maxNodeID {
		return nil, errors.New("idgen: node id out of range")
	}
	return &Generator{nodeID: nodeID, now: time.Now}, nil
}

// NextID returns the next unique ID. If the wall clock moves backwards it
// waits until a millisecond beyond the last used one, never reusing a sequence.
func (g *Generator) NextID() int64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	ms := g.now().UnixMilli()
	if ms < g.lastMS {
		ms = g.waitBeyondLocked(g.lastMS)
	}
	if ms == g.lastMS {
		g.sequence = (g.sequence + 1) & maxSequence
		if g.sequence == 0 {
			ms = g.waitBeyondLocked(g.lastMS)
		}
	}
	g.lastMS = ms
	return ((ms - epochMillis) << (nodeBits + sequenceBits)) | (g.nodeID << sequenceBits) | g.sequence
}

const clockPollInterval = 50 * time.Microsecond

// waitBeyondLocked blocks (holding g.mu) until now is strictly after lastMS.
func (g *Generator) waitBeyondLocked(lastMS int64) int64 {
	ms := g.now().UnixMilli()
	for ms <= lastMS {
		time.Sleep(clockPollInterval)
		ms = g.now().UnixMilli()
	}
	return ms
}

var defaultGenerator atomic.Pointer[Generator]

// InitDefault sets the process-wide generator node id.
func InitDefault(nodeID int64) error {
	gen, err := NewGenerator(nodeID)
	if err != nil {
		return err
	}
	defaultGenerator.Store(gen)
	return nil
}

// NextID returns an ID from the default generator. It panics if InitDefault
// has not been called, so misconfigured binaries fail fast at startup.
func NextID() int64 {
	gen := defaultGenerator.Load()
	if gen == nil {
		panic("idgen: default generator not initialized; call InitDefault")
	}
	return gen.NextID()
}

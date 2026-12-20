// Package hub implements the gateway WebSocket connection hub (spec1-3).
package hub

import (
	"sort"
	"sync"
	"sync/atomic"
)

const registryShards = 64

// registryShard guards a disjoint subset of users. Sharding keeps connect,
// disconnect and local-deliver lookups off one global mutex.
type registryShard struct {
	mu    sync.RWMutex
	users map[int64]map[string]*Conn
}

// registry tracks local connections as userId -> deviceId -> Conn.
type registry struct {
	shards [registryShards]registryShard
	conns  atomic.Int64
	users  atomic.Int64
}

func newRegistry() *registry {
	r := &registry{}
	for i := range r.shards {
		r.shards[i].users = make(map[int64]map[string]*Conn)
	}
	return r
}

func (r *registry) shard(userID int64) *registryShard {
	// Fibonacci-style multiplicative hash spreads sequential user ids evenly.
	const shift = 64 - 6
	return &r.shards[(uint64(userID)*11400714819323198485)>>shift]
}

// full reports whether userID already holds max connections; a reconnect for
// an existing device does not need a new slot.
func (r *registry) full(userID int64, deviceID string, max int) bool {
	sh := r.shard(userID)
	sh.mu.RLock()
	defer sh.mu.RUnlock()
	devices := sh.users[userID]
	if len(devices) == 0 {
		return false
	}
	if _, exists := devices[deviceID]; exists {
		return false
	}
	return len(devices) >= max
}

// add registers c when a slot is available. A connection for the same device is
// replaced and returned as old so the caller can close it.
func (r *registry) add(c *Conn, max int) (old *Conn, ok bool) {
	sh := r.shard(c.userID)
	sh.mu.Lock()
	defer sh.mu.Unlock()
	devices := sh.users[c.userID]
	if prev, exists := devices[c.deviceID]; exists {
		devices[c.deviceID] = c
		return prev, true
	}
	if len(devices) >= max {
		return nil, false
	}
	if devices == nil {
		devices = make(map[string]*Conn)
		sh.users[c.userID] = devices
		r.users.Add(1)
	}
	devices[c.deviceID] = c
	r.conns.Add(1)
	return nil, true
}

// remove deletes c only when it is still the registered connection for its slot.
func (r *registry) remove(c *Conn) bool {
	sh := r.shard(c.userID)
	sh.mu.Lock()
	defer sh.mu.Unlock()
	devices := sh.users[c.userID]
	if devices == nil || devices[c.deviceID] != c {
		return false
	}
	delete(devices, c.deviceID)
	r.conns.Add(-1)
	if len(devices) == 0 {
		delete(sh.users, c.userID)
		r.users.Add(-1)
	}
	return true
}

func (r *registry) get(userID int64, deviceID string) *Conn {
	sh := r.shard(userID)
	sh.mu.RLock()
	defer sh.mu.RUnlock()
	return sh.users[userID][deviceID]
}

func (r *registry) userConns(userID int64) []*Conn {
	sh := r.shard(userID)
	sh.mu.RLock()
	defer sh.mu.RUnlock()
	out := make([]*Conn, 0, len(sh.users[userID]))
	for _, c := range sh.users[userID] {
		out = append(out, c)
	}
	return out
}

func (r *registry) all() []*Conn {
	out := make([]*Conn, 0, int(r.conns.Load()))
	for i := range r.shards {
		sh := &r.shards[i]
		sh.mu.RLock()
		for _, devices := range sh.users {
			for _, c := range devices {
				out = append(out, c)
			}
		}
		sh.mu.RUnlock()
	}
	return out
}

func (r *registry) count() int { return int(r.conns.Load()) }

func (r *registry) userCount() int { return int(r.users.Load()) }

func (r *registry) devices(userID int64) []string {
	sh := r.shard(userID)
	sh.mu.RLock()
	defer sh.mu.RUnlock()
	out := make([]string, 0, len(sh.users[userID]))
	for did := range sh.users[userID] {
		out = append(out, did)
	}
	sort.Strings(out)
	return out
}

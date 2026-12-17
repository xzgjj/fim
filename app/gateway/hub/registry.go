// Package hub implements the gateway WebSocket connection hub (spec1-3).
package hub

import (
	"sort"
	"sync"
)

// registry tracks local connections as userId -> deviceId -> Conn.
type registry struct {
	mu    sync.RWMutex
	users map[int64]map[string]*Conn
}

func newRegistry() *registry {
	return &registry{users: make(map[int64]map[string]*Conn)}
}

// full reports whether userID already holds max connections; a reconnect for
// an existing device does not need a new slot.
func (r *registry) full(userID int64, deviceID string, max int) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	devices := r.users[userID]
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
	r.mu.Lock()
	defer r.mu.Unlock()
	devices := r.users[c.userID]
	if devices == nil {
		devices = make(map[string]*Conn)
		r.users[c.userID] = devices
	}
	if prev, exists := devices[c.deviceID]; exists {
		devices[c.deviceID] = c
		return prev, true
	}
	if len(devices) >= max {
		return nil, false
	}
	devices[c.deviceID] = c
	return nil, true
}

// remove deletes c only when it is still the registered connection for its slot.
func (r *registry) remove(c *Conn) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	devices := r.users[c.userID]
	if devices == nil || devices[c.deviceID] != c {
		return false
	}
	delete(devices, c.deviceID)
	if len(devices) == 0 {
		delete(r.users, c.userID)
	}
	return true
}

func (r *registry) get(userID int64, deviceID string) *Conn {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.users[userID][deviceID]
}

func (r *registry) userConns(userID int64) []*Conn {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]*Conn, 0, len(r.users[userID]))
	for _, c := range r.users[userID] {
		out = append(out, c)
	}
	return out
}

func (r *registry) all() []*Conn {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]*Conn, 0)
	for _, devices := range r.users {
		for _, c := range devices {
			out = append(out, c)
		}
	}
	return out
}

func (r *registry) count() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	total := 0
	for _, devices := range r.users {
		total += len(devices)
	}
	return total
}

func (r *registry) userCount() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.users)
}

func (r *registry) devices(userID int64) []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.users[userID]))
	for did := range r.users[userID] {
		out = append(out, did)
	}
	sort.Strings(out)
	return out
}

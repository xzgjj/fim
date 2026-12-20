// Package hotconfig polls a remote config source and pushes updated values to
// a local cache callback. Failures keep the previous local state unchanged.
package hotconfig

import (
	"context"
	"encoding/json"
	"log/slog"
	"math"
	"sync"
	"time"
)

// Fetcher loads the requested config keys. Missing keys are omitted.
type Fetcher interface {
	Fetch(ctx context.Context, keys []string) (map[string]json.RawMessage, error)
}

// Watcher periodically fetches a fixed key set and applies the snapshot.
type Watcher struct {
	Fetcher  Fetcher
	Keys     []string
	Interval time.Duration
	Timeout  time.Duration
	Apply    func(values map[string]json.RawMessage)
	Logger   *slog.Logger
}

// Run executes an immediate poll followed by periodic polls until ctx ends.
func (w *Watcher) Run(ctx context.Context) {
	if w.Fetcher == nil || len(w.Keys) == 0 || w.Interval <= 0 || w.Apply == nil {
		return
	}
	if w.Logger == nil {
		w.Logger = slog.Default()
	}
	if err := w.PollOnce(ctx); err != nil {
		w.Logger.Warn("hot config initial fetch failed", slog.Any("error", err))
	}
	ticker := time.NewTicker(w.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := w.PollOnce(ctx); err != nil {
				w.Logger.Warn("hot config refresh failed", slog.Any("error", err))
			}
		}
	}
}

// PollOnce fetches keys once and calls Apply when the fetch succeeds.
func (w *Watcher) PollOnce(ctx context.Context) error {
	if w.Fetcher == nil || w.Apply == nil {
		return nil
	}
	timeout := w.Timeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	pollCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	values, err := w.Fetcher.Fetch(pollCtx, w.Keys)
	if err != nil {
		return err
	}
	if values == nil {
		values = map[string]json.RawMessage{}
	}
	w.Apply(values)
	return nil
}

// PositiveInt64 decodes a JSON number as a positive int64.
func PositiveInt64(raw json.RawMessage) (int64, bool) {
	var v int64
	if err := json.Unmarshal(raw, &v); err != nil || v <= 0 {
		return 0, false
	}
	return v, true
}

// PositiveInt decodes a JSON number as a positive int within int32 range.
func PositiveInt(raw json.RawMessage) (int, bool) {
	v, ok := PositiveInt64(raw)
	if !ok || v > math.MaxInt32 {
		return 0, false
	}
	return int(v), true
}

// Bool decodes a JSON boolean.
func Bool(raw json.RawMessage) (bool, bool) {
	var v bool
	if err := json.Unmarshal(raw, &v); err != nil {
		return false, false
	}
	return v, true
}

// Snapshot is a concurrency-safe cache of the last successfully fetched values.
type Snapshot struct {
	mu     sync.RWMutex
	values map[string]json.RawMessage
}

// NewSnapshot builds an empty snapshot cache.
func NewSnapshot() *Snapshot {
	return &Snapshot{values: map[string]json.RawMessage{}}
}

// Replace swaps the cached snapshot with a deep copy of values.
func (s *Snapshot) Replace(values map[string]json.RawMessage) {
	next := make(map[string]json.RawMessage, len(values))
	for k, v := range values {
		next[k] = append(json.RawMessage(nil), v...)
	}
	s.mu.Lock()
	s.values = next
	s.mu.Unlock()
}

// Get returns one cached value by key.
func (s *Snapshot) Get(key string) (json.RawMessage, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.values[key]
	if !ok {
		return nil, false
	}
	return append(json.RawMessage(nil), v...), true
}

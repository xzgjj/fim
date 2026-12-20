// Package ratelimit provides scope-based rate limiting. The primary limiter is
// a Redis fixed-window counter; when Redis is unavailable it degrades to an
// in-process counter (never to allow-all), per docs/fim架构设计.md FB-03.
package ratelimit

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"fim/pkg/redisx"
)

// Rule is a limit for one scope: at most Limit requests per Window.
type Rule struct {
	Limit  int           `json:"limit"`
	Window time.Duration `json:"window"`
}

// Valid reports whether the rule can be enforced.
func (r Rule) Valid() bool { return r.Limit > 0 && r.Window > 0 }

// defaultUnknownRule is applied when a scope has no configured rule so an
// unregistered scope can never become an unlimited bypass (GWHTTP-004).
var defaultUnknownRule = Rule{Limit: 10, Window: time.Minute}

// Limiter enforces configured rules per (scope, subject).
type Limiter struct {
	rdb    redis.Cmdable
	rules  map[string]Rule
	memory *MemoryLimiter
	logger *slog.Logger
	now    func() time.Time
}

// New creates a Limiter. A nil rdb disables the Redis tier and uses memory only.
func New(rdb redis.Cmdable, rules map[string]Rule, logger *slog.Logger, now func() time.Time) *Limiter {
	if logger == nil {
		logger = slog.Default()
	}
	if now == nil {
		now = time.Now
	}
	return &Limiter{rdb: rdb, rules: rules, memory: newMemoryLimiter(now), logger: logger, now: now}
}

// Allow reports whether the request identified by scope/subject is allowed.
// Unknown or invalid scopes fall back to a conservative default rule instead
// of being allowed without limit.
func (l *Limiter) Allow(ctx context.Context, scope, subject string) bool {
	rule, ok := l.rules[scope]
	if !ok || !rule.Valid() {
		scope, rule = "default:unknown", defaultUnknownRule
	}
	if l.rdb != nil {
		allowed, err := redisx.WindowAllow(ctx, l.rdb, redisx.RateLimitKey(scope, subject), rule.Window, rule.Limit)
		if err == nil {
			return allowed
		}
		l.logger.Warn("ratelimit redis failed, degrading to memory",
			slog.String("scope", scope), slog.Any("error", err))
	}
	return l.memory.Allow(scope, subject, rule)
}

// MemoryLimiter is a per-process fixed-window fallback limiter.
type MemoryLimiter struct {
	mu      sync.Mutex
	now     func() time.Time
	entries map[string]*memoryEntry
}

type memoryEntry struct {
	windowEnd time.Time
	count     int
}

// maxMemoryEntries bounds fallback memory under abuse; expired entries are
// dropped first and new subjects fail closed when the bound is still full.
const maxMemoryEntries = 1 << 14

func newMemoryLimiter(now func() time.Time) *MemoryLimiter {
	return &MemoryLimiter{now: now, entries: make(map[string]*memoryEntry)}
}

// Allow applies rule for key scope+subject using the in-process clock.
func (m *MemoryLimiter) Allow(scope, subject string, rule Rule) bool {
	if !rule.Valid() {
		return true
	}
	key := scope + "\x00" + subject
	now := m.now()
	m.mu.Lock()
	defer m.mu.Unlock()
	entry, ok := m.entries[key]
	if !ok || !now.Before(entry.windowEnd) {
		if !ok && len(m.entries) >= maxMemoryEntries {
			m.evictExpiredLocked(now)
			if len(m.entries) >= maxMemoryEntries {
				return false
			}
		}
		entry = &memoryEntry{windowEnd: now.Add(rule.Window)}
		m.entries[key] = entry
	}
	if entry.count >= rule.Limit {
		return false
	}
	entry.count++
	return true
}

func (m *MemoryLimiter) evictExpiredLocked(now time.Time) {
	for key, entry := range m.entries {
		if !now.Before(entry.windowEnd) {
			delete(m.entries, key)
		}
	}
}

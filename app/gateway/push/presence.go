package push

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"fim/pkg/redisx"
)

// PresenceOptions configures the presence manager.
type PresenceOptions struct {
	Redis     redis.Cmdable
	Producer  Producer
	SelfID    string
	Debounce  time.Duration
	TTL       time.Duration
	ScanCount int64
	Timeout   time.Duration
	Logger    *slog.Logger
	Now       func() time.Time
}

// Presence tracks online/offline transitions with a debounce window and
// publishes im.event.presence events via the producer.
type Presence struct {
	opts     PresenceOptions
	mu       sync.Mutex
	flushMu  sync.Mutex
	timers map[int64]*time.Timer
	cached map[int64]presenceCacheEntry
	stopped bool
}

// NewPresence validates options and builds the manager.
func NewPresence(opts PresenceOptions) (*Presence, error) {
	if opts.Redis == nil || opts.Producer == nil || opts.SelfID == "" {
		return nil, errors.New("presence: redis, producer and selfId are required")
	}
	if opts.Debounce <= 0 || opts.TTL <= 0 {
		return nil, errors.New("presence: debounce and ttl must be positive")
	}
	if opts.ScanCount <= 0 {
		opts.ScanCount = 100
	}
	if opts.Timeout <= 0 {
		opts.Timeout = opts.TTL
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	return &Presence{opts: opts, timers: map[int64]*time.Timer{}, cached: map[int64]presenceCacheEntry{}}, nil
}

// OnOpen refreshes the presence TTL and schedules an online check.
func (p *Presence) OnOpen(userID int64, _ string) {
	p.touch(userID)
	p.schedule(userID)
}

// OnActivity refreshes the presence TTL without scheduling a state check.
func (p *Presence) OnActivity(userID int64) { p.touch(userID) }

// OnClose schedules an offline check after the debounce window.
func (p *Presence) OnClose(userID int64, _ string) { p.schedule(userID) }

func (p *Presence) touch(userID int64) {
	ctx, cancel := context.WithTimeout(context.Background(), p.opts.Timeout)
	defer cancel()
	if err := redisx.SetPresence(ctx, p.opts.Redis, userID, p.opts.Now(), p.opts.TTL); err != nil {
		p.opts.Logger.Warn("presence refresh failed", slog.Int64("userId", userID), slog.Any("error", err))
	}
}

func (p *Presence) schedule(userID int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopped {
		return
	}
	if t, ok := p.timers[userID]; ok {
		t.Stop()
	}
	p.timers[userID] = time.AfterFunc(p.opts.Debounce, func() { p.flush(userID) })
}

func (p *Presence) flush(userID int64) {
	p.flushMu.Lock()
	defer p.flushMu.Unlock()
	p.mu.Lock()
	if p.stopped {
		p.mu.Unlock()
		return
	}
	delete(p.timers, userID)
	p.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), p.opts.Timeout)
	defer cancel()
	conns, err := redisx.ScanUserConns(ctx, p.opts.Redis, userID, p.opts.ScanCount)
	if err != nil {
		p.opts.Logger.Warn("presence scan failed", slog.Int64("userId", userID), slog.Any("error", err))
		return
	}
	online := len(conns) > 0
	p.mu.Lock()
	prev := false // missing entry defaults to offline
	if entry, ok := p.cached[userID]; ok {
		prev = entry.online
	}
	p.mu.Unlock()
	if prev == online {
		return
	}
	if err := p.publish(ctx, userID, online, conns); err != nil {
		p.opts.Logger.Warn("presence publish failed", slog.Int64("userId", userID), slog.Any("error", err))
		return
	}
	p.mu.Lock()
	p.storeCachedLocked(userID, online)
	p.mu.Unlock()
}

const maxPresenceCache = 4096

type presenceCacheEntry struct {
	online bool
	at     time.Time
}

// storeCachedLocked records the last published state and enforces a hard cap:
// when the cache is full, expired entries are purged first and if it is still
// full the oldest entry (by cachedAt) is evicted. This fixes GWRT-002 where
// 4096 fresh entries let the cache grow past the cap.
func (p *Presence) storeCachedLocked(userID int64, online bool) {
	now := p.opts.Now()
	if _, exists := p.bufferedEntry(userID); !exists && len(p.cached) >= maxPresenceCache {
		var oldestID int64
		var oldestAt time.Time
		first := true
		for id, entry := range p.cached {
			if now.Sub(entry.at) > p.opts.TTL {
				delete(p.cached, id)
				continue
			}
			if first || entry.at.Before(oldestAt) {
				oldestID, oldestAt, first = id, entry.at, false
			}
		}
		if len(p.cached) >= maxPresenceCache && !first {
			delete(p.cached, oldestID)
		}
	}
	p.cached[userID] = presenceCacheEntry{online: online, at: now}
}

func (p *Presence) bufferedEntry(userID int64) (presenceCacheEntry, bool) {
	e, ok := p.cached[userID]
	return e, ok
}

func (p *Presence) publish(ctx context.Context, userID int64, online bool, conns []redisx.DeviceConn) error {
	eventType := "presence.offline"
	if online {
		eventType = "presence.online"
	}
	devices := make([]PresenceDevice, 0, len(conns))
	for _, c := range conns {
		devices = append(devices, PresenceDevice{DeviceID: c.DeviceID, GatewayID: c.GatewayID})
	}
	now := p.opts.Now().UnixMilli()
	payload := PresenceEventPayload{UserID: userID, Online: online, Devices: devices, TS: now, LastActiveAt: now}
	envelope := Envelope{
		EventID: uuid.NewString(), EventType: eventType, OccurredAt: now,
		Producer: "gateway", Payload: mustJSON(payload),
	}
	body, err := json.Marshal(envelope)
	if err != nil {
		return err
	}
	return p.opts.Producer.Publish(ctx, TopicPresence, strconv.FormatInt(userID, 10), body)
}

// Stop cancels pending debounce timers and waits for any in-flight flush to
// finish before returning.
func (p *Presence) Stop() {
	p.mu.Lock()
	if p.stopped {
		p.mu.Unlock()
		return
	}
	p.stopped = true
	for _, t := range p.timers {
		t.Stop()
	}
	p.timers = map[int64]*time.Timer{}
	p.mu.Unlock()
	p.flushMu.Lock()
	p.flushMu.Unlock() //nolint:staticcheck // synchronization barrier waits for any in-flight flush
}

// PresenceState is the REST presence projection.
type PresenceState struct {
	UserID       int64 `json:"userId"`
	Online       bool  `json:"online"`
	LastActiveAt int64 `json:"lastActiveAt"`
}

// Query returns presence only when callerID and targetID are friends (or the
// same user); non-friends always receive an offline placeholder.
func (p *Presence) Query(ctx context.Context, callerID, targetID int64, friends FriendResolver) (PresenceState, error) {
	if callerID != targetID {
		allowed, err := isFriend(ctx, friends, callerID, targetID)
		if err != nil {
			return PresenceState{}, err
		}
		if !allowed {
			return PresenceState{UserID: targetID}, nil
		}
	}
	at, ok, err := redisx.GetPresence(ctx, p.opts.Redis, targetID)
	if err != nil {
		return PresenceState{}, err
	}
	if !ok {
		return PresenceState{UserID: targetID}, nil
	}
	conns, err := redisx.ScanUserConns(ctx, p.opts.Redis, targetID, p.opts.ScanCount)
	if err != nil {
		return PresenceState{}, err
	}
	if len(conns) == 0 {
		return PresenceState{UserID: targetID}, nil
	}
	return PresenceState{UserID: targetID, Online: true, LastActiveAt: at}, nil
}

func isFriend(ctx context.Context, friends FriendResolver, callerID, targetID int64) (bool, error) {
	if friends == nil {
		return false, nil
	}
	ids, err := friends.ListFriendIDs(ctx, callerID)
	if err != nil {
		return false, err
	}
	for _, id := range ids {
		if id == targetID {
			return true, nil
		}
	}
	return false, nil
}

func mustJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic("push: marshal payload failed: " + err.Error())
	}
	return b
}

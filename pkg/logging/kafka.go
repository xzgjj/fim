package logging

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"fim/pkg/kafka"
)

// Sender is the minimal producer surface consumed by logging.
type Sender interface {
	Send(ctx context.Context, topic, key string, value []byte) error
}

// RemotePublisher asynchronously forwards structured log records to
// im.log.service. Records are dropped (and counted) when the queue is full so
// logging never blocks business traffic.
type RemotePublisher struct {
	sender Sender
	topic  string
	ch     chan []byte
	done   chan struct{}
	drops  atomic.Int64
	// mu guards the closed flag and the channel send so Enqueue can never send
	// on a closed channel while Close drains pending records.
	mu        sync.RWMutex
	closed    bool
	closeOnce sync.Once
}

// NewRemotePublisher starts a single background sender.
func NewRemotePublisher(sender Sender, topic string, queue int) *RemotePublisher {
	if queue <= 0 {
		queue = 1024
	}
	p := &RemotePublisher{sender: sender, topic: topic, ch: make(chan []byte, queue), done: make(chan struct{})}
	go p.run()
	return p
}

// NewRemotePublisherWithProducer builds a publisher on a real Kafka producer.
func NewRemotePublisherWithProducer(brokers []string, topic string, queue int) *RemotePublisher {
	return NewRemotePublisher(kafka.NewProducer(brokers), topic, queue)
}

func (p *RemotePublisher) run() {
	defer close(p.done)
	for msg := range p.ch {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = p.sender.Send(ctx, p.topic, "", msg)
		cancel()
	}
}

// Enqueue tries to buffer one record without blocking. Records arriving after
// Close are dropped and counted instead of panicking.
func (p *RemotePublisher) Enqueue(msg []byte) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.closed {
		p.drops.Add(1)
		return
	}
	select {
	case p.ch <- msg:
	default:
		p.drops.Add(1)
	}
}

// Dropped returns the number of records dropped due to backpressure.
func (p *RemotePublisher) Dropped() int64 { return p.drops.Load() }

// Close drains queued records and stops the sender. It is safe to call Close
// more than once and concurrently with Enqueue.
func (p *RemotePublisher) Close() {
	p.closeOnce.Do(func() {
		p.mu.Lock()
		p.closed = true
		close(p.ch)
		p.mu.Unlock()
		<-p.done
	})
}

// publishingHandler mirrors each record to the remote log publisher.
type publishingHandler struct {
	inner   slog.Handler
	service string
	pub     *RemotePublisher
}

func (h *publishingHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.inner.Enabled(ctx, level)
}

func (h *publishingHandler) Handle(ctx context.Context, r slog.Record) error {
	detail := map[string]any{"message": r.Message}
	r.Attrs(func(a slog.Attr) bool {
		detail[a.Key] = a.Value.Any()
		return true
	})
	level := "info"
	switch {
	case r.Level >= slog.LevelError:
		level = "error"
	case r.Level >= slog.LevelWarn:
		level = "warn"
	case r.Level <= slog.LevelDebug:
		level = "debug"
	}
	type remoteEvent struct {
		EventType  string         `json:"eventType"`
		Service    string         `json:"service"`
		Level      string         `json:"level"`
		OccurredAt int64          `json:"occurredAt"`
		Detail     map[string]any `json:"detail"`
	}
	body, err := json.Marshal(remoteEvent{
		EventType: "log." + strings.ToLower(r.Level.String()), Service: h.service,
		Level: level, OccurredAt: r.Time.UnixMilli(), Detail: detail,
	})
	if err == nil {
		h.pub.Enqueue(body)
	}
	return h.inner.Handle(ctx, r)
}

func (h *publishingHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &publishingHandler{inner: h.inner.WithAttrs(attrs), service: h.service, pub: h.pub}
}

func (h *publishingHandler) WithGroup(name string) slog.Handler {
	return &publishingHandler{inner: h.inner.WithGroup(name), service: h.service, pub: h.pub}
}

type closerFunc func() error

func (f closerFunc) Close() error { return f() }

type multiCloser []io.Closer

func (m multiCloser) Close() error {
	var first error
	for _, c := range m {
		if err := c.Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// enableRemoteLogging wires Kafka publishing when brokers are configured.
func enableRemoteLogging(service string, h slog.Handler) (slog.Handler, io.Closer) {
	brokers := strings.TrimSpace(os.Getenv("FIM_KAFKA_BROKERS"))
	if brokers == "" {
		return h, nopCloser{}
	}
	parts := strings.Split(brokers, ",")
	pub := NewRemotePublisherWithProducer(parts, "im.log.service", 1024)
	return &publishingHandler{inner: h, service: service, pub: pub}, closerFunc(func() error {
		pub.Close()
		return nil
	})
}

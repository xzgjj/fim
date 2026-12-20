package push

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"

	"fim/pkg/backoff"
	"fim/pkg/redisx"
	"fim/pkg/safe"
)

// ConsumerOptions configures the gateway-push consumer loop.
type ConsumerOptions struct {
	Broker       Consumer
	Producer     Producer
	Translator   *Translator
	Router       *Router
	Redis        redis.Cmdable
	Retry        int
	RetryBackoff time.Duration
	Timeout      time.Duration
	DedupTTL     time.Duration
	DLQTopic     string
	Logger       *slog.Logger
}

// ConsumerLoop consumes events, dedups by eventId, retries, forwards poisons
// to the DLQ and commits offsets manually.
type ConsumerLoop struct {
	opts ConsumerOptions
}

// NewConsumerLoop validates options and builds the loop.
func NewConsumerLoop(opts ConsumerOptions) (*ConsumerLoop, error) {
	if opts.Broker == nil || opts.Router == nil || opts.Translator == nil {
		return nil, errors.New("push consumer: broker, router and translator are required")
	}
	// A missing DLQ producer turns poison messages into an endless
	// fail → DLQ-fail → retry loop that blocks the partition (GWRT-011).
	if opts.Producer == nil {
		return nil, errors.New("push consumer: producer for DLQ is required")
	}
	if opts.Retry < 0 || opts.Timeout <= 0 || opts.DedupTTL <= 0 {
		return nil, errors.New("push consumer: retry/timeout/dedupTTL invalid")
	}
	if opts.DLQTopic == "" {
		opts.DLQTopic = TopicDLQ
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	return &ConsumerLoop{opts: opts}, nil
}

// Run polls until ctx is cancelled. A failing record is retried in place and
// never skipped: the next offset is only fetched or committed after the
// current record succeeds or is moved to the DLQ.
func (c *ConsumerLoop) Run(ctx context.Context) {
	for ctx.Err() == nil {
		msg, err := c.opts.Broker.Fetch(ctx)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, context.Canceled) {
				return
			}
			c.opts.Logger.Warn("push consumer fetch failed", slog.Any("error", err))
			if !backoff.Sleep(ctx, c.opts.RetryBackoff) {
				return
			}
			continue
		}
		if !c.process(ctx, msg) {
			return
		}
	}
}

// process handles one fetched message until it can be committed or ctx ends.
func (c *ConsumerLoop) process(ctx context.Context, msg Message) bool {
	for {
		err := c.Handle(ctx, msg)
		if err == nil {
			if cerr := c.opts.Broker.Commit(ctx, msg); cerr != nil {
				c.opts.Logger.Warn("push consumer commit failed", slog.Any("error", cerr))
			}
			return ctx.Err() == nil
		}
		c.opts.Logger.Error("push consumer handle failed, offset not committed",
			slog.String("topic", msg.Topic), slog.Any("error", err))
		if !backoff.Sleep(ctx, c.opts.RetryBackoff) {
			return false
		}
	}
}

// Handle processes one message with retries, DLQ forwarding and dedup. A nil
// return means the offset may be committed.
func (c *ConsumerLoop) Handle(ctx context.Context, msg Message) error {
	var lastErr error
	for attempt := 0; attempt <= c.opts.Retry; attempt++ {
		lastErr = c.attempt(ctx, msg)
		if lastErr == nil {
			return nil
		}
		if attempt < c.opts.Retry && !backoff.Sleep(ctx, c.opts.RetryBackoff) {
			return ctx.Err()
		}
	}
	if err := c.publishDLQ(ctx, msg); err != nil {
		return err
	}
	c.opts.Logger.Warn("push event moved to DLQ",
		slog.String("topic", msg.Topic), slog.Int("retries", c.opts.Retry), slog.Any("error", lastErr))
	return nil
}

func (c *ConsumerLoop) attempt(ctx context.Context, msg Message) error {
	return safe.Capture(c.opts.Logger, "push consumer event", func() error { return c.attemptInner(ctx, msg) })
}

func (c *ConsumerLoop) attemptInner(ctx context.Context, msg Message) error {
	actx, cancel := context.WithTimeout(ctx, c.opts.Timeout)
	defer cancel()
	var env Envelope
	if err := json.Unmarshal(msg.Value, &env); err != nil {
		return err
	}
	if env.EventID == "" {
		return errors.New("push: eventId missing")
	}
	// Dedup is checked before delivery and written only after every action
	// succeeds: a crash mid-delivery is redelivered (at-least-once), while a
	// completed event is suppressed on redelivery.
	if c.opts.Redis != nil {
		done, err := redisx.IsConsumed(actx, c.opts.Redis, env.EventID)
		if err != nil {
			return err
		}
		if done {
			return nil
		}
	}
	actions, err := c.opts.Translator.Translate(actx, msg.Topic, &env)
	if err != nil {
		return err
	}
	for _, act := range actions {
		if act.KickReason != "" {
			if err := c.opts.Router.Kick(actx, act.UserID, act.DeviceID, act.KickReason); err != nil {
				return err
			}
			continue
		}
		if err := c.opts.Router.Deliver(actx, act.UserID, act.DeviceID, act.Frame); err != nil {
			return err
		}
	}
	if c.opts.Redis != nil {
		if err := redisx.MarkConsumed(actx, c.opts.Redis, env.EventID, c.opts.DedupTTL); err != nil {
			return err
		}
	}
	return nil
}

func (c *ConsumerLoop) publishDLQ(ctx context.Context, msg Message) error {
	if c.opts.Producer == nil {
		return errors.New("push: DLQ producer not configured")
	}
	dctx, cancel := context.WithTimeout(ctx, c.opts.Timeout)
	defer cancel()
	if err := c.opts.Producer.Publish(dctx, c.opts.DLQTopic, msg.Key, msg.Value); err != nil {
		c.opts.Logger.Error("push DLQ publish failed", slog.Any("error", err))
		return err
	}
	return nil
}

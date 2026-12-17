package push

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"

	"fim/pkg/redisx"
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

// Run polls until ctx is cancelled, keeping failed offsets uncommitted.
func (c *ConsumerLoop) Run(ctx context.Context) {
	for {
		msg, err := c.opts.Broker.Fetch(ctx)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, context.Canceled) {
				return
			}
			c.opts.Logger.Warn("push consumer fetch failed", slog.Any("error", err))
			sleepCtx(ctx, c.opts.RetryBackoff)
			continue
		}
		if err := c.Handle(ctx, msg); err != nil {
			c.opts.Logger.Error("push consumer handle failed, offset not committed",
				slog.String("topic", msg.Topic), slog.Any("error", err))
			sleepCtx(ctx, c.opts.RetryBackoff)
			continue
		}
		if err := c.opts.Broker.Commit(ctx, msg); err != nil {
			c.opts.Logger.Warn("push consumer commit failed", slog.Any("error", err))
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
		if attempt < c.opts.Retry {
			sleepCtx(ctx, c.opts.RetryBackoff)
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
	actx, cancel := context.WithTimeout(ctx, c.opts.Timeout)
	defer cancel()
	var env Envelope
	if err := json.Unmarshal(msg.Value, &env); err != nil {
		return err
	}
	if env.EventID == "" {
		return errors.New("push: eventId missing")
	}
	// Translate before claiming idempotency: a malformed event must stay
	// retryable and eventually reach the DLQ instead of being deduped away.
	actions, err := c.opts.Translator.Translate(actx, msg.Topic, &env)
	if err != nil {
		return err
	}
	if c.opts.Redis != nil {
		claimed, err := redisx.ClaimConsumed(actx, c.opts.Redis, env.EventID, c.opts.DedupTTL)
		if err != nil {
			return err
		}
		if !claimed {
			return nil
		}
	}
	for _, act := range actions {
		if act.KickReason != "" {
			c.opts.Router.Kick(actx, act.UserID, act.DeviceID, act.KickReason)
		} else {
			c.opts.Router.Deliver(actx, act.UserID, act.DeviceID, act.Frame)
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

func sleepCtx(ctx context.Context, d time.Duration) {
	if d <= 0 {
		return
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}

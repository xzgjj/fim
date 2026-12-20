package push

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"fim/pkg/backoff"
	"fim/pkg/observability"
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
	// DeliverConcurrency bounds concurrent per-user delivery within one event
	// (default 16). Users are merged into one worker job each.
	DeliverConcurrency int
}

const defaultDeliverConcurrency = 16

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
	err := safe.Capture(c.opts.Logger, "push consumer event", func() error { return c.attemptInner(ctx, msg) })
	if err != nil {
		observability.Default().Inc("fim_kafka_consume_failures_total", map[string]string{"topic": msg.Topic})
	}
	return err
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
	err = c.deliverGrouped(actx, env.EventID, actions)
	if err != nil {
		return err
	}
	if c.opts.Redis != nil {
		if err := redisx.MarkConsumed(actx, c.opts.Redis, env.EventID, c.opts.DedupTTL); err != nil {
			return err
		}
	}
	return nil
}

// GroupActionsByUser merges actions that target the same user while preserving
// first-seen user order and per-user action order. It is the fan-out unit of
// deliverGrouped: one worker job per recipient user.
func GroupActionsByUser(actions []Action) ([]int64, map[int64][]Action) {
	order := make([]int64, 0, len(actions))
	byUser := make(map[int64][]Action, len(actions))
	for _, act := range actions {
		if _, ok := byUser[act.UserID]; !ok {
			order = append(order, act.UserID)
		}
		byUser[act.UserID] = append(byUser[act.UserID], act)
	}
	return order, byUser
}

func progressKey(eventID string, uid int64) string {
	return "im:push:progress:" + eventID + ":" + strconv.FormatInt(uid, 10)
}

// progressDone reports whether uid already completed for eventID.
func (c *ConsumerLoop) progressDone(ctx context.Context, eventID string, uid int64) bool {
	if c.opts.Redis == nil || eventID == "" {
		return false
	}
	done, err := redisx.IsConsumed(ctx, c.opts.Redis, progressKey(eventID, uid))
	return err == nil && done
}

// markProgress records best-effort per-user completion.
func (c *ConsumerLoop) markProgress(ctx context.Context, eventID string, uid int64) {
	if c.opts.Redis == nil || eventID == "" {
		return
	}
	_ = redisx.MarkConsumed(ctx, c.opts.Redis, progressKey(eventID, uid), c.opts.DedupTTL)
}

// deliverUser runs one user's actions sequentially in order.
func (c *ConsumerLoop) deliverUser(ctx context.Context, uid int64, acts []Action) error {
	return safe.Capture(c.opts.Logger, "push deliver user", func() error {
		for _, act := range acts {
			if act.KickReason != "" {
				if err := c.opts.Router.Kick(ctx, uid, act.DeviceID, act.KickReason); err != nil {
					return err
				}
				continue
			}
			if err := c.opts.Router.Deliver(ctx, uid, act.DeviceID, act.Frame); err != nil {
				return err
			}
		}
		return nil
	})
}

func (c *ConsumerLoop) deliverWorkers(runCtx context.Context, eventID string, jobs <-chan int64,
	byUser map[int64][]Action, workers int, recordErr func(error)) {
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for uid := range jobs {
				if runCtx.Err() != nil {
					return
				}
				if c.progressDone(runCtx, eventID, uid) {
					continue
				}
				if err := c.deliverUser(runCtx, uid, byUser[uid]); err != nil {
					recordErr(err)
					return
				}
				c.markProgress(runCtx, eventID, uid)
			}
		}()
	}
	wg.Wait()
}

func (c *ConsumerLoop) workerCount(jobs int) int {
	limit := c.opts.DeliverConcurrency
	if limit <= 0 {
		limit = defaultDeliverConcurrency
	}
	if limit > jobs {
		limit = jobs
	}
	return limit
}

// deliverGrouped merges actions per recipient user, delivers users with
// bounded concurrency (order within one user is preserved), and records
// per-user progress in Redis so a retried event only redelivers users that
// have not completed yet. Redis progress is best-effort; delivery errors are
// authoritative and keep the event uncommitted for retry.
func (c *ConsumerLoop) deliverGrouped(ctx context.Context, eventID string, actions []Action) error {
	if len(actions) == 0 {
		return nil
	}
	order, byUser := GroupActionsByUser(actions)
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		mu       sync.Mutex
		firstErr error
	)
	recordErr := func(err error) {
		mu.Lock()
		if firstErr == nil {
			firstErr = err
		}
		mu.Unlock()
		cancel()
	}
	jobs := make(chan int64)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		c.deliverWorkers(runCtx, eventID, jobs, byUser, c.workerCount(len(order)), recordErr)
	}()
	for _, uid := range order {
		select {
		case jobs <- uid:
		case <-runCtx.Done():
			goto drain
		}
	}
drain:
	close(jobs)
	wg.Wait()
	if firstErr != nil {
		return firstErr
	}
	return ctx.Err()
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
	observability.Default().Inc("fim_dlq_events_total", map[string]string{"topic": msg.Topic})
	return nil
}

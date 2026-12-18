package kafka

import (
	"context"
	"log/slog"
	"time"

	"fim/pkg/backoff"
	"fim/pkg/errno"
	"fim/pkg/safe"
)

// MessageConsumer is the minimal consumer surface used by ConsumeLoop; *Consumer
// implements it and tests can supply an in-memory implementation.
type MessageConsumer interface {
	Fetch(ctx context.Context) (Message, error)
	Commit(ctx context.Context, msg Message) error
}

// LoopOptions controls retry, dead-letter and cancellation behaviour.
type LoopOptions struct {
	// Wait is the base backoff between attempts (default 500ms).
	Wait time.Duration
	// MaxAttempts bounds in-place retries for one record before DLQ (default 5).
	MaxAttempts int
	// MaxWait caps exponential backoff (default 30s).
	MaxWait time.Duration
	// DLQ receives records that exhausted retries. Nil keeps retrying forever.
	DLQ interface {
		Send(ctx context.Context, topic, key string, value []byte) error
	}
	// DLQTopic is the dead-letter topic used when DLQ is set.
	DLQTopic string
	// DLQTimeout bounds one DLQ publish (default SendTimeout).
	DLQTimeout time.Duration
}

const (
	defaultWait        = 500 * time.Millisecond
	defaultMaxAttempts = 5
	defaultMaxWait     = 30 * time.Second
	defaultDLQTimeout  = 5 * time.Second
)

func (o LoopOptions) normalized() LoopOptions {
	if o.Wait <= 0 {
		o.Wait = defaultWait
	}
	if o.MaxAttempts <= 0 {
		o.MaxAttempts = defaultMaxAttempts
	}
	if o.MaxWait <= 0 {
		o.MaxWait = defaultMaxWait
	}
	if o.DLQTimeout <= 0 {
		o.DLQTimeout = defaultDLQTimeout
	}
	return o
}

// ConsumeLoop polls consumer until ctx is cancelled. A handler error of
// InvalidParam (poison record) is logged and committed. Other errors are
// retried in place with exponential backoff: the failed offset is never
// committed past, so a later record cannot skip an unresolved failure.
// After MaxAttempts the record is forwarded to the DLQ (when configured) and
// committed; if DLQ publishing fails the loop keeps retrying without
// committing. Cancellation during backoff returns without committing the
// in-flight record so the next owner redelivers it.
func ConsumeLoop(ctx context.Context, consumer MessageConsumer, opts LoopOptions, logger *slog.Logger, label string, handler func(context.Context, []byte) error) {
	if consumer == nil || handler == nil {
		return
	}
	if logger == nil {
		logger = slog.Default()
	}
	opts = opts.normalized()
	for ctx.Err() == nil {
		msg, err := consumer.Fetch(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			logger.Warn(label+" fetch failed", slog.Any("error", err))
			if !backoff.Sleep(ctx, opts.Wait) {
				return
			}
			continue
		}
		if !consumeOne(ctx, consumer, msg, opts, logger, label, handler) {
			return
		}
	}
}

// consumeOne handles one record and reports whether the loop should continue.
func consumeOne(ctx context.Context, consumer MessageConsumer, msg Message, opts LoopOptions, logger *slog.Logger, label string, handler func(context.Context, []byte) error) bool {
	attempt := 0
	for {
		err := safe.Capture(logger, label+" handler", func() error { return handler(ctx, msg.Value) })
		if err == nil {
			break
		}
		if errno.CodeOf(err) == errno.InvalidParam {
			logger.Warn(label+" poison record skipped", slog.Any("error", err))
			break
		}
		attempt++
		logger.Warn(label+" handle failed", slog.Int("attempt", attempt), slog.Any("error", err))
		if attempt >= opts.MaxAttempts {
			if opts.DLQ == nil || opts.DLQTopic == "" {
				// No DLQ configured: wait and retry the same record again.
				if !backoff.Sleep(ctx, backoff.Duration(opts.Wait, opts.MaxWait, attempt)) {
					return false
				}
				attempt = opts.MaxAttempts - 1
				continue
			}
			if !forwardDLQ(ctx, opts, msg, logger, label) {
				if ctx.Err() != nil {
					return false
				}
				if !backoff.Sleep(ctx, backoff.Duration(opts.Wait, opts.MaxWait, attempt)) {
					return false
				}
				attempt--
				continue
			}
			break
		}
		if !backoff.Sleep(ctx, backoff.Duration(opts.Wait, opts.MaxWait, attempt)) {
			return false
		}
	}
	if err := consumer.Commit(ctx, msg); err != nil {
		logger.Warn(label+" commit failed", slog.Any("error", err))
	}
	return ctx.Err() == nil
}

func forwardDLQ(ctx context.Context, opts LoopOptions, msg Message, logger *slog.Logger, label string) bool {
	dctx, cancel := context.WithTimeout(ctx, opts.DLQTimeout)
	defer cancel()
	if err := opts.DLQ.Send(dctx, opts.DLQTopic, msg.Key, msg.Value); err != nil {
		logger.Error(label+" DLQ publish failed", slog.Any("error", err))
		return false
	}
	logger.Warn(label+" record moved to DLQ", slog.String("topic", opts.DLQTopic))
	return true
}

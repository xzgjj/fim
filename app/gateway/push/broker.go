// Package push implements gateway Kafka consumption, cross-node routing and
// presence tracking (spec2-2).
package push

import (
	"context"
	"errors"
)

// Topics consumed/produced by gateway-push.
const (
	TopicMessage      = "im.message"
	TopicConversation = "im.event.conversation"
	TopicAuth         = "im.event.auth"
	TopicUser         = "im.event.user"
	TopicGroup        = "im.event.group"
	TopicPresence     = "im.event.presence"
	TopicDLQ          = "im.event.dlq"
)

// ErrNoMessage is returned by broker fakes when no record is ready.
var ErrNoMessage = errors.New("push: no message")

// Message is one Kafka record independent of client library.
type Message struct {
	Topic     string
	Key       string
	Value     []byte
	Partition int
	Offset    int64
}

// Consumer fetches records and commits them manually after processing.
type Consumer interface {
	Fetch(ctx context.Context) (Message, error)
	Commit(ctx context.Context, msg Message) error
	Close() error
}

// Producer publishes records (outbox relay and presence events).
type Producer interface {
	Publish(ctx context.Context, topic, key string, value []byte) error
	Close() error
}

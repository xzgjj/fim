// Package kafka wraps the production Kafka producer/consumer adapters on top
// of segmentio/kafka-go. Business packages depend on small interfaces so tests
// can substitute in-memory brokers without a running Kafka cluster.
package kafka

import (
	"context"
	"errors"
	"time"

	kafkago "github.com/segmentio/kafka-go"
)

// Producer publishes events with key-based partitioning (Hash balancer keeps
// one conversationId on one partition).
type Producer struct {
	writer kafkaWriter
}

type kafkaWriter interface {
	WriteMessages(ctx context.Context, msgs ...kafkago.Message) error
	Close() error
}

// NewProducer builds a synchronous, all-acks producer for brokers.
func NewProducer(brokers []string) *Producer {
	return &Producer{writer: &kafkago.Writer{
		Addr:         kafkago.TCP(brokers...),
		RequiredAcks: kafkago.RequireAll,
		Balancer:     &kafkago.Hash{},
		BatchTimeout: 10 * time.Millisecond,
		WriteTimeout: 10 * time.Second,
		ReadTimeout:  10 * time.Second,
		Async:        false,
	}}
}

// Send publishes one event (implements outbox.Sender).
func (p *Producer) Send(ctx context.Context, topic, key string, value []byte) error {
	if p == nil || p.writer == nil {
		return errors.New("kafka: producer not configured")
	}
	return p.writer.WriteMessages(ctx, kafkago.Message{
		Topic: topic, Key: []byte(key), Value: value,
	})
}

// Close flushes and closes the underlying writer.
func (p *Producer) Close() error {
	if p == nil || p.writer == nil {
		return nil
	}
	return p.writer.Close()
}

// Message is one consumed record plus the handle needed for manual commit.
type Message struct {
	Topic     string
	Key       string
	Value     []byte
	Partition int
	Offset    int64
	raw       kafkago.Message
}

// Consumer reads from a Kafka consumer group with manual offset commits.
type Consumer struct {
	reader *kafkago.Reader
}

// NewConsumer joins group and subscribes to topics.
func NewConsumer(brokers []string, group string, topics []string) *Consumer {
	return &Consumer{reader: kafkago.NewReader(kafkago.ReaderConfig{
		Brokers:        brokers,
		GroupID:        group,
		GroupTopics:    topics,
		MinBytes:       1,
		MaxBytes:       10 << 20,
		CommitInterval: 0, // manual commit only
		StartOffset:    kafkago.FirstOffset,
	})}
}

// Fetch blocks until one record is available or ctx ends.
func (c *Consumer) Fetch(ctx context.Context) (Message, error) {
	if c == nil || c.reader == nil {
		return Message{}, errors.New("kafka: consumer not configured")
	}
	m, err := c.reader.ReadMessage(ctx)
	if err != nil {
		return Message{}, err
	}
	return Message{Topic: m.Topic, Key: string(m.Key), Value: m.Value, Partition: m.Partition, Offset: m.Offset, raw: m}, nil
}

// Commit marks the record processed.
func (c *Consumer) Commit(ctx context.Context, m Message) error {
	if c == nil || c.reader == nil {
		return errors.New("kafka: consumer not configured")
	}
	return c.reader.CommitMessages(ctx, m.raw)
}

// CommitOffset commits one consumed offset for a topic/partition.
func (c *Consumer) CommitOffset(ctx context.Context, topic string, partition int, offset int64) error {
	if c == nil || c.reader == nil {
		return errors.New("kafka: consumer not configured")
	}
	return c.reader.CommitMessages(ctx, kafkago.Message{Topic: topic, Partition: partition, Offset: offset})
}

// Close closes the group reader.
func (c *Consumer) Close() error {
	if c == nil || c.reader == nil {
		return nil
	}
	return c.reader.Close()
}

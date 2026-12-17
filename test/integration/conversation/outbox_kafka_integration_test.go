//go:build integration

package conversation_integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	kafkago "github.com/segmentio/kafka-go"

	"fim/pkg/kafka"
	"fim/pkg/outbox"
)

// TestOutboxRelayRealKafkaBroker verifies the outbox relayer against a real
// Kafka broker when FIM_TEST_KAFKA_BROKERS is set (comma-separated list).
// It creates a unique topic, publishes one outbox row, consumes it back and
// checks the terminal outbox state.
func TestOutboxRelayRealKafkaBroker(t *testing.T) {
	rawBrokers := os.Getenv("FIM_TEST_KAFKA_BROKERS")
	if rawBrokers == "" {
		t.Skip("FIM_TEST_KAFKA_BROKERS not set; skipping real Kafka outbox test")
	}
	brokers := strings.Split(rawBrokers, ",")
	topic := fmt.Sprintf("fim.outbox.real.%d", time.Now().UnixNano())
	createKafkaTopic(t, brokers[0], topic)

	fx := newServiceFixture(t, nil)
	ctx := context.Background()
	payload := []byte(`{"eventId":"real-kafka-event","eventType":"test.real"}`)
	row := outbox.Row{
		EventID: uuid.NewString(), Topic: topic, MsgKey: "real-kafka-key",
		Payload: payload, Status: outbox.StatusPending, CreatedAt: time.Now(),
	}
	mustNoErr(t, fx.db.Create(&row).Error, "insert real kafka outbox row")
	t.Cleanup(func() { _ = fx.db.Where("id = ?", row.ID).Delete(&outbox.Row{}).Error })

	producer := kafka.NewProducer(brokers)
	t.Cleanup(func() { _ = producer.Close() })
	relayer := &outbox.Relayer{
		DB: fx.db, Sender: producer, BatchSize: 10, MaxRetry: 2,
		DLQTopic: "im.event.dlq", Logger: discardLogger(),
	}
	published, err := relayer.RelayOnce(ctx)
	mustNoErr(t, err, "RelayOnce to real Kafka")
	mustTrue(t, published == 1, "real Kafka published=%d", published)

	consumer := kafka.NewConsumer(brokers, fmt.Sprintf("fim-outbox-test-%d", time.Now().UnixNano()), []string{topic})
	t.Cleanup(func() { _ = consumer.Close() })
	readCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	for {
		msg, fetchErr := consumer.Fetch(readCtx)
		if fetchErr != nil {
			t.Fatalf("consume real Kafka topic %s: %v", topic, fetchErr)
		}
		if msg.Key == "real-kafka-key" {
			var want, got map[string]any
			mustNoErr(t, json.Unmarshal(payload, &want), "decode expected payload")
			mustNoErr(t, json.Unmarshal(msg.Value, &got), "decode consumed payload")
			mustTrue(t, fmt.Sprint(want) == fmt.Sprint(got), "consumed payload=%s", msg.Value)
			mustNoErr(t, consumer.Commit(ctx, msg), "commit real Kafka message")
			break
		}
	}

	var stored outbox.Row
	mustNoErr(t, fx.db.First(&stored, "id = ?", row.ID).Error, "reload real kafka outbox row")
	mustTrue(t, stored.Status == outbox.StatusPublished && stored.PublishedAt != nil, "real kafka row=%+v", stored)
}

func createKafkaTopic(t *testing.T, broker, topic string) {
	t.Helper()
	conn, err := kafkago.Dial("tcp", broker)
	if err != nil {
		t.Fatalf("dial kafka %s: %v", broker, err)
	}
	controller, err := conn.Controller()
	_ = conn.Close()
	if err != nil {
		t.Fatalf("kafka controller lookup: %v", err)
	}
	admin, err := kafkago.Dial("tcp", net.JoinHostPort(controller.Host, strconv.Itoa(controller.Port)))
	if err != nil {
		t.Fatalf("dial kafka controller: %v", err)
	}
	err = admin.CreateTopics(kafkago.TopicConfig{Topic: topic, NumPartitions: 1, ReplicationFactor: 1})
	_ = admin.Close()
	if err != nil && !strings.Contains(strings.ToLower(err.Error()), "already exists") {
		t.Fatalf("create kafka topic %s: %v", topic, err)
	}
	deadline := time.Now().Add(10 * time.Second)
	probe, err := kafkago.Dial("tcp", broker)
	if err != nil {
		t.Fatalf("dial kafka metadata: %v", err)
	}
	defer probe.Close()
	for time.Now().Before(deadline) {
		parts, partErr := probe.ReadPartitions(topic)
		if partErr == nil && len(parts) > 0 {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("kafka topic %s not ready before timeout", topic)
}

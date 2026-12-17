//go:build integration

package conversation_integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"fim/app/conversation/rpc/logic"
	"fim/pkg/outbox"
)

func loadOutboxRow(t *testing.T, fx *serviceFixture, eventType, key string) outbox.Row {
	t.Helper()
	var row outbox.Row
	if err := fx.db.Where("topic = ? AND msg_key = ?", logic.TopicIMMessage, key).
		Order("id ASC").First(&row).Error; err != nil {
		t.Fatalf("load outbox row (%s/%s): %v", eventType, key, err)
	}
	return row
}

func TestOutboxRelayKafkaOutageAndRecovery(t *testing.T) {
	fx := newServiceFixture(t, nil)
	ctx := context.Background()
	convID := createSingle(t, fx.svc, 1, 2)
	key := fmt.Sprint(convID)

	sender := newFlakySender()
	sender.setDown(true)

	// The send ACK only requires the DB transaction; Kafka being down must not
	// block or fail message persistence.
	sent := sendText(t, fx.svc, convID, 1, "outage-1", "during outage")
	mustTrue(t, sent.Seq == 1, "send seq=%d", sent.Seq)
	row := loadOutboxRow(t, fx, "message.created", key)
	mustTrue(t, row.Status == outbox.StatusPending && row.RetryCount == 0, "initial outbox=%+v", row)

	relayer := &outbox.Relayer{
		DB: fx.db, Sender: sender, BatchSize: 10, MaxRetry: 3,
		DLQTopic: "im.event.dlq", Logger: discardLogger(),
	}
	published, err := relayer.RelayOnce(ctx)
	mustNoErr(t, err, "RelayOnce during outage")
	mustTrue(t, published == 0, "published while kafka down=%d", published)
	row = loadOutboxRow(t, fx, "message.created", key)
	mustTrue(t, row.Status == outbox.StatusPending && row.RetryCount == 1, "failed attempt row=%+v", row)
	mustTrue(t, row.PublishedAt == nil, "published_at set while down: %v", row.PublishedAt)
	mustTrue(t, sender.attemptsCount() == 1 && len(sender.sentTo(logic.TopicIMMessage)) == 0, "sender state")
	mustTrue(t, countOutbox(t, fx, logic.TopicIMMessage, convID) == 1, "duplicate outbox rows during outage")

	// Still down: retry count increases but below MaxRetry stays pending.
	published, err = relayer.RelayOnce(ctx)
	mustNoErr(t, err, "second RelayOnce during outage")
	mustTrue(t, published == 0, "second published=%d", published)
	row = loadOutboxRow(t, fx, "message.created", key)
	mustTrue(t, row.Status == outbox.StatusPending && row.RetryCount == 2, "second failed row=%+v", row)

	// Kafka recovers: the same pending row publishes once and is marked sent.
	sender.setDown(false)
	published, err = relayer.RelayOnce(ctx)
	mustNoErr(t, err, "RelayOnce after recovery")
	mustTrue(t, published == 1, "published after recovery=%d", published)
	row = loadOutboxRow(t, fx, "message.created", key)
	mustTrue(t, row.Status == outbox.StatusPublished && row.PublishedAt != nil, "published row=%+v", row)
	sentMsgs := sender.sentTo(logic.TopicIMMessage)
	mustTrue(t, len(sentMsgs) == 1 && sentMsgs[0].Key == key, "kafka messages=%+v", sentMsgs)
	var env outbox.Envelope
	mustNoErr(t, json.Unmarshal(sentMsgs[0].Value, &env), "decode kafka envelope")
	mustTrue(t, env.EventType == "message.created" && env.EventID == row.EventID, "kafka envelope=%+v", env)
	var envelopeMap map[string]any
	mustNoErr(t, json.Unmarshal(sentMsgs[0].Value, &envelopeMap), "decode kafka envelope map")
	payload, ok := envelopeMap["payload"].(map[string]any)
	mustTrue(t, ok && payload["conversationId"].(float64) == float64(convID), "payload=%v", envelopeMap["payload"])

	// Already published rows are not delivered again.
	published, err = relayer.RelayOnce(ctx)
	mustNoErr(t, err, "RelayOnce after published")
	mustTrue(t, published == 0 && len(sender.sentTo(logic.TopicIMMessage)) == 1, "redelivery published=%d", published)

	// New writes after recovery flow through the same relay path.
	sent2 := sendText(t, fx.svc, convID, 2, "outage-2", "after recovery")
	mustTrue(t, sent2.Seq == 2, "second send seq=%d", sent2.Seq)
	published, err = relayer.RelayOnce(ctx)
	mustNoErr(t, err, "RelayOnce new row")
	mustTrue(t, published == 1 && len(sender.sentTo(logic.TopicIMMessage)) == 2, "new row published=%d", published)
}

func TestOutboxRelayMaxRetryMarksFailedAndDeadLetters(t *testing.T) {
	fx := newServiceFixture(t, nil)
	ctx := context.Background()
	convID := createSingle(t, fx.svc, 1, 2)
	key := fmt.Sprint(convID)
	sendText(t, fx.svc, convID, 1, "dlq-1", "will dead letter")
	original := loadOutboxRow(t, fx, "message.created", key)

	sender := newFlakySender()
	sender.failTopic(logic.TopicIMMessage)
	relayer := &outbox.Relayer{
		DB: fx.db, Sender: sender, BatchSize: 10, MaxRetry: 2,
		DLQTopic: "im.event.dlq", Logger: discardLogger(),
	}

	published, err := relayer.RelayOnce(ctx)
	mustNoErr(t, err, "RelayOnce attempt 1")
	mustTrue(t, published == 0, "attempt1 published=%d", published)
	row := loadOutboxRow(t, fx, "message.created", key)
	mustTrue(t, row.Status == outbox.StatusPending && row.RetryCount == 1, "attempt1 row=%+v", row)
	mustTrue(t, len(sender.sentTo("im.event.dlq")) == 0, "DLQ sent before max retry")

	published, err = relayer.RelayOnce(ctx)
	mustNoErr(t, err, "RelayOnce attempt 2")
	mustTrue(t, published == 0, "attempt2 published=%d", published)
	row = loadOutboxRow(t, fx, "message.created", key)
	mustTrue(t, row.Status == outbox.StatusFailed && row.RetryCount == 2, "failed row=%+v", row)
	dlq := sender.sentTo("im.event.dlq")
	mustTrue(t, len(dlq) == 1 && dlq[0].Key == key, "DLQ messages=%+v", dlq)
	mustTrue(t, bytes.Equal(dlq[0].Value, original.Payload), "DLQ payload differs from outbox payload")

	// Failed rows are terminal and not retried by subsequent polls.
	published, err = relayer.RelayOnce(ctx)
	mustNoErr(t, err, "RelayOnce after failed")
	mustTrue(t, published == 0 && len(sender.sentTo("im.event.dlq")) == 1, "failed row was retried")
}

//go:build integration

package conversation_integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"fim/app/conversation/rpc/logic"
	"fim/internal/cli"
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

	clock := time.Now()
	relayer := &outbox.Relayer{
		DB: fx.db, Sender: sender, BatchSize: 10, MaxRetry: 3,
		DLQTopic: "im.event.dlq", Logger: discardLogger(),
		Now: func() time.Time { return clock },
	}
	published, err := relayer.RelayOnce(ctx)
	mustNoErr(t, err, "RelayOnce during outage")
	mustTrue(t, published == 0, "published while kafka down=%d", published)
	row = loadOutboxRow(t, fx, "message.created", key)
	mustTrue(t, row.Status == outbox.StatusPending && row.RetryCount == 1, "failed attempt row=%+v", row)
	mustTrue(t, row.PublishedAt == nil, "published_at set while down: %v", row.PublishedAt)
	mustTrue(t, row.NextRetryAt != nil, "next_retry_at not set: %+v", row)
	mustTrue(t, sender.attemptsCount() == 1 && len(sender.sentTo(logic.TopicIMMessage)) == 0, "sender state")
	mustTrue(t, countOutbox(t, fx, logic.TopicIMMessage, convID) == 1, "duplicate outbox rows during outage")

	// Before the backoff deadline the row is skipped entirely.
	published, err = relayer.RelayOnce(ctx)
	mustNoErr(t, err, "RelayOnce before backoff")
	mustTrue(t, published == 0 && sender.attemptsCount() == 1, "row retried before backoff")

	// Still down: after backoff retry count increases but below MaxRetry stays pending.
	clock = clock.Add(time.Hour)
	published, err = relayer.RelayOnce(ctx)
	mustNoErr(t, err, "second RelayOnce during outage")
	mustTrue(t, published == 0, "second published=%d", published)
	row = loadOutboxRow(t, fx, "message.created", key)
	mustTrue(t, row.Status == outbox.StatusPending && row.RetryCount == 2, "second failed row=%+v", row)

	// Kafka recovers: the same pending row publishes once and is marked sent.
	sender.setDown(false)
	clock = clock.Add(time.Hour)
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
	clock := time.Now()
	relayer := &outbox.Relayer{
		DB: fx.db, Sender: sender, BatchSize: 10, MaxRetry: 2,
		DLQTopic: "im.event.dlq", Logger: discardLogger(),
		Now: func() time.Time { return clock },
	}

	published, err := relayer.RelayOnce(ctx)
	mustNoErr(t, err, "RelayOnce attempt 1")
	mustTrue(t, published == 0, "attempt1 published=%d", published)
	row := loadOutboxRow(t, fx, "message.created", key)
	mustTrue(t, row.Status == outbox.StatusPending && row.RetryCount == 1, "attempt1 row=%+v", row)
	mustTrue(t, len(sender.sentTo("im.event.dlq")) == 0, "DLQ sent before max retry")

	clock = clock.Add(time.Hour)
	published, err = relayer.RelayOnce(ctx)
	mustNoErr(t, err, "RelayOnce attempt 2")
	mustTrue(t, published == 0, "attempt2 published=%d", published)
	row = loadOutboxRow(t, fx, "message.created", key)
	mustTrue(t, row.Status == outbox.StatusDLQSent && row.RetryCount == 2, "failed row=%+v", row)
	mustTrue(t, row.PublishedAt != nil, "DLQ-sent row has no published_at for retention")
	dlq := sender.sentTo("im.event.dlq")
	mustTrue(t, len(dlq) == 1 && dlq[0].Key == key, "DLQ messages=%+v", dlq)
	mustTrue(t, bytes.Equal(dlq[0].Value, original.Payload), "DLQ payload differs from outbox payload")

	// Failed rows are terminal and not retried by subsequent polls.
	published, err = relayer.RelayOnce(ctx)
	mustNoErr(t, err, "RelayOnce after failed")
	mustTrue(t, published == 0 && len(sender.sentTo("im.event.dlq")) == 1, "failed row was retried")
}

func TestOutboxRelayGlobalOutageRecoversDLQ(t *testing.T) {
	fx := newServiceFixture(t, nil)
	ctx := context.Background()
	convID := createSingle(t, fx.svc, 1, 2)
	key := fmt.Sprint(convID)
	sendText(t, fx.svc, convID, 1, "global-outage", "kafka fully down")

	sender := newFlakySender()
	sender.setDown(true)
	clock := time.Now()
	relayer := &outbox.Relayer{
		DB: fx.db, Sender: sender, BatchSize: 10, MaxRetry: 2,
		DLQTopic: "im.event.dlq", Logger: discardLogger(),
		Now: func() time.Time { return clock },
	}
	for i := 0; i < 2; i++ {
		published, err := relayer.RelayOnce(ctx)
		mustNoErr(t, err, "RelayOnce during global outage")
		mustTrue(t, published == 0, "published during outage=%d", published)
		clock = clock.Add(time.Hour)
	}
	row := loadOutboxRow(t, fx, "message.created", key)
	mustTrue(t, row.Status == outbox.StatusFailed && row.RetryCount == 2, "outage exhausted row=%+v", row)
	mustTrue(t, len(sender.sentTo("im.event.dlq")) == 0, "DLQ sent while kafka down")

	// Kafka recovers: the failed row is forwarded to DLQ, not replayed to the
	// business topic, and reaches the terminal DLQ-sent state.
	sender.setDown(false)
	published, err := relayer.RelayOnce(ctx)
	mustNoErr(t, err, "RelayOnce DLQ recovery")
	mustTrue(t, published == 0, "recovered business publish=%d", published)
	row = loadOutboxRow(t, fx, "message.created", key)
	mustTrue(t, row.Status == outbox.StatusDLQSent && row.RetryCount == 2, "recovered row=%+v", row)
	mustTrue(t, row.PublishedAt != nil, "recovered DLQ-sent row has no published_at")
	mustTrue(t, len(sender.sentTo(logic.TopicIMMessage)) == 0, "failed row replayed to business topic")
	dlq := sender.sentTo("im.event.dlq")
	mustTrue(t, len(dlq) == 1 && dlq[0].Key == key, "recovered DLQ=%+v", dlq)

	published, err = relayer.RelayOnce(ctx)
	mustNoErr(t, err, "RelayOnce after DLQ sent")
	mustTrue(t, published == 0 && len(sender.sentTo("im.event.dlq")) == 1, "DLQ redelivered")
}

func TestOutboxRelayConcurrentRelayersPublishOnce(t *testing.T) {
	fx := newServiceFixture(t, nil)
	ctx := context.Background()
	convID := createSingle(t, fx.svc, 1, 2)
	for i := 0; i < 4; i++ {
		sendText(t, fx.svc, convID, 1, fmt.Sprintf("concurrent-%d", i), "concurrent")
	}
	sender := newFlakySender()
	sender.setSleep(40 * time.Millisecond)
	mkRelayer := func() *outbox.Relayer {
		return &outbox.Relayer{DB: fx.db, Sender: sender, BatchSize: 2, MaxRetry: 3, Logger: discardLogger()}
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	counts := make([]int, 2)
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			counts[idx], errs[idx] = mkRelayer().RelayOnce(ctx)
		}(i)
	}
	close(start)
	wg.Wait()
	for i, err := range errs {
		mustNoErr(t, err, fmt.Sprintf("concurrent relayer %d", i))
	}
	mustTrue(t, counts[0]+counts[1] == 4, "concurrent published total=%d (%v)", counts[0]+counts[1], counts)
	sent := sender.sentTo(logic.TopicIMMessage)
	mustTrue(t, len(sent) == 4, "concurrent kafka messages=%d", len(sent))
	seen := map[string]int{}
	for _, rec := range sent {
		var env outbox.Envelope
		mustNoErr(t, json.Unmarshal(rec.Value, &env), "decode concurrent event")
		seen[env.EventID]++
	}
	for eventID, n := range seen {
		mustTrue(t, n == 1, "duplicate publish for event %s count=%d", eventID, n)
	}
	var pending int64
	mustNoErr(t, fx.db.Model(&outbox.Row{}).Where("status = ?", outbox.StatusPending).Count(&pending).Error, "count pending")
	mustTrue(t, pending == 0, "pending rows left=%d", pending)
}

func TestOutboxReplayDLQResetsEligibleRows(t *testing.T) {
	fx := newServiceFixture(t, nil)
	now := time.Now()
	old := now.Add(-2 * time.Hour)
	future := now.Add(time.Hour)
	rows := []outbox.Row{
		{EventID: "replay-failed", Topic: logic.TopicIMMessage, MsgKey: "k", Payload: []byte(`{"n":1}`), Status: outbox.StatusFailed, RetryCount: 3, NextRetryAt: &old},
		{EventID: "replay-dlq", Topic: logic.TopicIMMessage, MsgKey: "k", Payload: []byte(`{"n":2}`), Status: outbox.StatusDLQSent, RetryCount: 4, PublishedAt: &old, NextRetryAt: &old},
		{EventID: "replay-pending", Topic: logic.TopicIMMessage, MsgKey: "k", Payload: []byte(`{}`), Status: outbox.StatusPending},
		{EventID: "replay-published", Topic: logic.TopicIMMessage, MsgKey: "k", Payload: []byte(`{}`), Status: outbox.StatusPublished, PublishedAt: &old},
		{EventID: "replay-leased", Topic: logic.TopicIMMessage, MsgKey: "k", Payload: []byte(`{}`), Status: outbox.StatusFailed, LockedUntil: &future},
		{EventID: "replay-selected", Topic: logic.TopicIMMessage, MsgKey: "k", Payload: []byte(`{}`), Status: outbox.StatusDLQSent, PublishedAt: &old},
	}
	for i := range rows {
		mustNoErr(t, fx.db.Create(&rows[i]).Error, "seed replay row")
	}
	byEvent := map[string]uint64{}
	for _, r := range rows {
		byEvent[r.EventID] = r.ID
	}
	res, err := outbox.ReplayDLQ(context.Background(), fx.db, nil, 2, now)
	mustNoErr(t, err, "ReplayDLQ first batch")
	mustTrue(t, res.Replayed == 2 && len(res.IDs) == 2, "first replay result=%+v", res)
	for _, id := range res.IDs {
		var row outbox.Row
		mustNoErr(t, fx.db.First(&row, id).Error, "reload replayed row")
		mustTrue(t, row.Status == outbox.StatusPending && row.RetryCount == 0, "replayed row=%+v", row)
		mustTrue(t, row.PublishedAt == nil && row.LockedUntil == nil && row.NextRetryAt != nil, "replayed timestamps=%+v", row)
	}
	res, err = outbox.ReplayDLQ(context.Background(), fx.db, []uint64{byEvent["replay-selected"], byEvent["replay-published"]}, 10, now)
	mustNoErr(t, err, "ReplayDLQ selected")
	mustTrue(t, res.Replayed == 1 && res.IDs[0] == byEvent["replay-selected"], "selected replay=%+v", res)
	var leased outbox.Row
	mustNoErr(t, fx.db.First(&leased, byEvent["replay-leased"]).Error, "reload leased row")
	mustTrue(t, leased.Status == outbox.StatusFailed, "actively leased row must not be reset: %+v", leased)

	sender := newFlakySender()
	relayer := &outbox.Relayer{DB: fx.db, Sender: sender, BatchSize: 10, MaxRetry: 3, Logger: discardLogger()}
	published, err := relayer.RelayOnce(context.Background())
	mustNoErr(t, err, "RelayOnce replayed rows")
	mustTrue(t, published == 3 && len(sender.sentTo(logic.TopicIMMessage)) == 3, "published replayed=%d sent=%d", published, len(sender.sentTo(logic.TopicIMMessage)))
}

func TestOutboxReplayCLI(t *testing.T) {
	fx := newServiceFixture(t, nil)
	now := time.Now()
	row := outbox.Row{EventID: "cli-replay", Topic: logic.TopicIMMessage, MsgKey: "k",
		Payload: []byte(`{"cli":true}`), Status: outbox.StatusFailed, RetryCount: 2, NextRetryAt: &now}
	mustNoErr(t, fx.db.Create(&row).Error, "seed CLI replay row")
	dsn := os.Getenv("FIM_TEST_MYSQL_DSN")
	var out, errBuf bytes.Buffer
	code := cli.Run([]string{"outbox", "replay", "--dsn", dsn, "--ids", fmt.Sprint(row.ID), "--json"}, &out, &errBuf)
	mustTrue(t, code == cli.ExitOK && errBuf.Len() == 0, "cli json code=%d err=%q", code, errBuf.String())
	var res outbox.ReplayResult
	mustNoErr(t, json.Unmarshal(out.Bytes(), &res), "decode replay json")
	mustTrue(t, res.Replayed == 1 && len(res.IDs) == 1 && res.IDs[0] == row.ID, "cli json result=%+v", res)
	mustNoErr(t, fx.db.Model(&outbox.Row{}).Where("id = ?", row.ID).Update("status", outbox.StatusFailed).Error, "reset row")

	out.Reset()
	code = cli.Run([]string{"outbox", "replay", "--dsn", dsn, "--ids", fmt.Sprint(row.ID)}, &out, &errBuf)
	mustTrue(t, code == cli.ExitOK && strings.TrimSpace(out.String()) == fmt.Sprintf("replayed=1 ids=%d", row.ID), "cli text code=%d out=%q", code, out.String())
	out.Reset()
	code = cli.Run([]string{"outbox", "replay", "--dsn", dsn, "--ids", fmt.Sprint(row.ID)}, &out, &errBuf)
	mustTrue(t, code == cli.ExitOK && strings.TrimSpace(out.String()) == "replayed=0", "cli empty code=%d out=%q", code, out.String())
	mustTrue(t, !strings.Contains(out.String()+errBuf.String(), dsn), "CLI leaked DSN")
}

func TestOutboxRetentionCleanupBatched(t *testing.T) {
	fx := newServiceFixture(t, nil)
	now := time.Now()
	old := now.Add(-48 * time.Hour)
	recent := now.Add(-time.Hour)
	rows := []outbox.Row{
		{EventID: "ret-old-pub", Topic: "t", MsgKey: "k", Payload: []byte(`{}`), Status: outbox.StatusPublished, PublishedAt: &old, NextRetryAt: &old, CreatedAt: old},
		{EventID: "ret-old-dlq", Topic: "t", MsgKey: "k", Payload: []byte(`{}`), Status: outbox.StatusDLQSent, PublishedAt: &old, NextRetryAt: &old, CreatedAt: old},
		{EventID: "ret-new-pub", Topic: "t", MsgKey: "k", Payload: []byte(`{}`), Status: outbox.StatusPublished, PublishedAt: &recent, NextRetryAt: &recent, CreatedAt: recent},
		{EventID: "ret-pending", Topic: "t", MsgKey: "k", Payload: []byte(`{}`), Status: outbox.StatusPending, NextRetryAt: &old, CreatedAt: old},
	}
	for i := range rows {
		mustNoErr(t, fx.db.Create(&rows[i]).Error, "seed retention row")
	}
	deleted, err := outbox.CleanupPublished(context.Background(), fx.db, now, 24*time.Hour, 1)
	mustNoErr(t, err, "cleanup published")
	mustTrue(t, deleted == 2, "deleted=%d want 2", deleted)
	var left []outbox.Row
	mustNoErr(t, fx.db.Where("event_id IN ?", []string{"ret-new-pub", "ret-pending", "ret-old-pub", "ret-old-dlq"}).Find(&left).Error, "reload rows")
	mustTrue(t, len(left) == 2, "kept=%d want 2: %+v", len(left), left)
}

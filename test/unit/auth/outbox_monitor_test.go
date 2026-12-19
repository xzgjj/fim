package auth_test

import (
	"context"
	"testing"
	"time"

	"fim/pkg/outbox"
)

func TestOutboxStatsAlerts(t *testing.T) {
	now := time.Date(2026, 12, 19, 1, 0, 0, 0, time.UTC)
	thresholds := outbox.Thresholds{MaxPending: 100, MaxOldestAge: time.Minute}
	stats := outbox.Stats{
		Pending:         137,
		OldestPendingAt: now.Add(-2 * time.Hour),
		Failed:          1,
		DLQSent:         2,
	}
	alerts := stats.Alerts(now, thresholds)
	kinds := map[string]bool{}
	for _, alert := range alerts {
		kinds[alert.Kind] = true
		if alert.Count == 0 {
			t.Fatalf("alert %s missing count", alert.Kind)
		}
	}
	for _, want := range []string{"pending_count", "oldest_age", "dlq_failed", "dlq_sent"} {
		if !kinds[want] {
			t.Fatalf("missing alert kind %s in %+v", want, alerts)
		}
	}
	if got := (outbox.Stats{Pending: 10, OldestPendingAt: now.Add(-time.Second)}).Alerts(now, thresholds); len(got) != 0 {
		t.Fatalf("healthy stats should not alert: %+v", got)
	}
	if got := (outbox.Stats{Pending: 10}).Alerts(now, outbox.Thresholds{}); len(got) != 0 {
		t.Fatalf("disabled thresholds should not alert: %+v", got)
	}
}

func TestOutboxMonitorRejectsMissingDB(t *testing.T) {
	if _, err := outbox.QueryStats(context.Background(), nil); err == nil {
		t.Fatal("nil db should fail")
	}
}

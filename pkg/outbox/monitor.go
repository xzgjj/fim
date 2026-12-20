package outbox

import (
	"context"
	"log/slog"
	"time"

	"gorm.io/gorm"

	"fim/pkg/observability"
)

// Thresholds configures outbox backlog alerts. Non-positive values disable
// the corresponding count or age alert; DLQ rows always alert when present.
type Thresholds struct {
	MaxPending    int64
	MaxOldestAge  time.Duration
	CheckInterval time.Duration
}

// Stats is a snapshot of outbox_event grouped by status.
type Stats struct {
	Pending         int64
	Failed          int64
	DLQSent         int64
	OldestPendingAt time.Time
}

// Alert describes one backlog condition with machine-readable kind.
type Alert struct {
	Kind    string
	Message string
	Count   int64
	Age     time.Duration
}

// Alerts evaluates backlog thresholds at now. It is pure so alert routing can
// be unit tested without a database.
func (s Stats) Alerts(now time.Time, t Thresholds) []Alert {
	var alerts []Alert
	if t.MaxPending > 0 && s.Pending > t.MaxPending {
		alerts = append(alerts, Alert{
			Kind: "pending_count", Count: s.Pending,
			Message: "outbox pending count exceeds threshold",
		})
	}
	if t.MaxOldestAge > 0 && !s.OldestPendingAt.IsZero() {
		age := now.Sub(s.OldestPendingAt)
		if age > t.MaxOldestAge {
			alerts = append(alerts, Alert{
				Kind: "oldest_age", Count: s.Pending, Age: age,
				Message: "oldest pending outbox event exceeds threshold age",
			})
		}
	}
	if s.Failed > 0 {
		alerts = append(alerts, Alert{
			Kind: "dlq_failed", Count: s.Failed,
			Message: "outbox has events waiting for DLQ delivery",
		})
	}
	if s.DLQSent > 0 {
		alerts = append(alerts, Alert{
			Kind: "dlq_sent", Count: s.DLQSent,
			Message: "outbox DLQ contains permanently failed events",
		})
	}
	return alerts
}

type statusAggregate struct {
	Status   int8
	Total    int64
	OldestAt *time.Time
}

// QueryStats reads current outbox aggregates from db.
func QueryStats(ctx context.Context, db *gorm.DB) (Stats, error) {
	if db == nil {
		return Stats{}, ErrNotConfigured
	}
	var rows []statusAggregate
	err := db.WithContext(ctx).Raw(
		"SELECT status, COUNT(*) AS total, MIN(created_at) AS oldest_at "+
			"FROM outbox_event WHERE status <> ? GROUP BY status", StatusPublished,
	).Scan(&rows).Error
	if err != nil {
		return Stats{}, err
	}
	var stats Stats
	for _, row := range rows {
		switch row.Status {
		case StatusPending:
			stats.Pending = row.Total
			if row.OldestAt != nil {
				stats.OldestPendingAt = *row.OldestAt
			}
		case StatusFailed:
			stats.Failed = row.Total
		case StatusDLQSent:
			stats.DLQSent = row.Total
		}
	}
	return stats, nil
}

// LogAlerts emits one error log per active alert so log-based alerting can
// match on outbox.alert kind.
func LogAlerts(logger *slog.Logger, alerts []Alert) {
	if logger == nil {
		return
	}
	for _, alert := range alerts {
		logger.Error("outbox alert",
			slog.String("kind", alert.Kind),
			slog.Int64("count", alert.Count),
			slog.Duration("age", alert.Age),
			slog.String("message", alert.Message),
		)
	}
}

// RunMonitor polls outbox aggregates until ctx is cancelled.
func RunMonitor(ctx context.Context, db *gorm.DB, interval time.Duration, thresholds Thresholds, logger *slog.Logger) {
	if interval <= 0 {
		interval = time.Minute
	}
	runTicker(ctx, interval, func() {
		stats, err := QueryStats(ctx, db)
		if err != nil {
			if logger != nil {
				logger.Warn("outbox monitor query failed", slog.Any("error", err))
			}
			return
		}
		m := observability.Default()
		now := time.Now()
		m.Set("fim_outbox_pending", nil, float64(stats.Pending))
		m.Set("fim_outbox_failed", nil, float64(stats.Failed))
		m.Set("fim_outbox_dlq", nil, float64(stats.DLQSent))
		if !stats.OldestPendingAt.IsZero() {
			m.Set("fim_outbox_oldest_age_seconds", nil, now.Sub(stats.OldestPendingAt).Seconds())
		}
		LogAlerts(logger, stats.Alerts(now, thresholds))
	})
}

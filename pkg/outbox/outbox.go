// Package outbox implements the transactional outbox: business state and the
// event row are written in the same database transaction, then a relay
// publishes pending rows to Kafka. The Envelope layout is shared by all topics
// (docs/fim数据模型与接口设计.md section 2.10).
package outbox

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"fim/pkg/errno"
)

// Envelope is the JSON payload stored in outbox_event.payload and sent to Kafka.
type Envelope struct {
	EventID    string `json:"eventId"`
	EventType  string `json:"eventType"`
	TraceID    string `json:"traceId"`
	OccurredAt int64  `json:"occurredAt"`
	Producer   string `json:"producer"`
	Payload    any    `json:"payload"`
}

// Event is the input to Enqueue.
type Event struct {
	EventID    string
	EventType  string
	TraceID    string
	Producer   string
	Topic      string
	MsgKey     string
	Payload    any
	OccurredAt time.Time
}

// Status values of outbox_event.status.
const (
	StatusPending   int8 = 0
	StatusPublished int8 = 1
	StatusFailed    int8 = 2
)

// Row is the gorm mapping of the shared outbox_event table.
type Row struct {
	ID          uint64     `gorm:"primaryKey;column:id;autoIncrement"`
	EventID     string     `gorm:"column:event_id;size:36;uniqueIndex:uk_event_id"`
	Topic       string     `gorm:"column:topic;size:128"`
	MsgKey      string     `gorm:"column:msg_key;size:128"`
	Payload     []byte     `gorm:"column:payload;type:json"`
	Status      int8       `gorm:"column:status"`
	RetryCount  int        `gorm:"column:retry_count"`
	CreatedAt   time.Time  `gorm:"column:created_at"`
	PublishedAt *time.Time `gorm:"column:published_at"`
}

// TableName pins the shared table name.
func (Row) TableName() string { return "outbox_event" }

// Enqueue inserts an event row inside the caller's transaction tx. Passing the
// business transaction is mandatory so both commit or roll back together.
func Enqueue(tx *gorm.DB, ev Event) error {
	if tx == nil {
		return errno.New(errno.InternalError, "outbox 事务缺失")
	}
	if ev.Topic == "" || ev.EventType == "" {
		return errno.New(errno.InvalidParam, "outbox 事件不完整")
	}
	if ev.EventID == "" {
		ev.EventID = uuid.NewString()
	}
	if ev.OccurredAt.IsZero() {
		ev.OccurredAt = time.Now()
	}
	envelope := Envelope{
		EventID:    ev.EventID,
		EventType:  ev.EventType,
		TraceID:    ev.TraceID,
		OccurredAt: ev.OccurredAt.UnixMilli(),
		Producer:   ev.Producer,
		Payload:    ev.Payload,
	}
	body, err := json.Marshal(envelope)
	if err != nil {
		return errno.New(errno.InternalError, "事件序列化失败")
	}
	row := Row{
		EventID:    ev.EventID,
		Topic:      ev.Topic,
		MsgKey:     ev.MsgKey,
		Payload:    body,
		Status:     StatusPending,
		RetryCount: 0,
		CreatedAt:  ev.OccurredAt,
	}
	if err := tx.Create(&row).Error; err != nil {
		return err
	}
	return nil
}

// Sender publishes one encoded event to a topic (Kafka producer adapter).
type Sender interface {
	Send(ctx context.Context, topic, key string, value []byte) error
}

// Relayer publishes pending outbox rows in batches.
type Relayer struct {
	DB        *gorm.DB
	Sender    Sender
	BatchSize int
	MaxRetry  int
	DLQTopic  string // optional: failed rows are also forwarded here
	Logger    *slog.Logger
	Now       func() time.Time
}

// ErrNotConfigured is returned when the relayer lacks required dependencies.
var ErrNotConfigured = errors.New("outbox: relayer not configured")

// RelayOnce claims a batch of pending rows and publishes each one. Rows whose
// send fails get retry_count incremented and become failed after MaxRetry.
func (r *Relayer) RelayOnce(ctx context.Context) (int, error) {
	if r == nil || r.DB == nil || r.Sender == nil || r.BatchSize <= 0 {
		return 0, ErrNotConfigured
	}
	if r.Now == nil {
		r.Now = time.Now
	}
	var rows []Row
	err := r.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return tx.Raw(
			"SELECT * FROM outbox_event WHERE status = ? ORDER BY id LIMIT ? FOR UPDATE SKIP LOCKED",
			StatusPending, r.BatchSize,
		).Scan(&rows).Error
	})
	if err != nil {
		return 0, err
	}
	published := 0
	for i := range rows {
		row := &rows[i]
		if sendErr := r.Sender.Send(ctx, row.Topic, row.MsgKey, row.Payload); sendErr != nil {
			newRetry := row.RetryCount + 1
			status := StatusPending
			if r.MaxRetry > 0 && newRetry >= r.MaxRetry {
				status = StatusFailed
				r.forwardDLQ(ctx, row)
			}
			_ = r.DB.WithContext(ctx).Model(&Row{}).Where("id = ?", row.ID).
				Updates(map[string]any{"retry_count": newRetry, "status": status}).Error
			if r.Logger != nil {
				r.Logger.Warn("outbox publish failed", slog.Uint64("id", row.ID), slog.Any("error", sendErr))
			}
			continue
		}
		now := r.Now()
		if err := r.DB.WithContext(ctx).Model(&Row{}).Where("id = ?", row.ID).
			Updates(map[string]any{"status": StatusPublished, "published_at": now}).Error; err == nil {
			published++
		}
	}
	return published, nil
}

// forwardDLQ forwards a permanently failed row to the configured DLQ topic.
func (r *Relayer) forwardDLQ(ctx context.Context, row *Row) {
	if r.DLQTopic == "" {
		return
	}
	if err := r.Sender.Send(ctx, r.DLQTopic, row.MsgKey, row.Payload); err != nil && r.Logger != nil {
		r.Logger.Error("outbox DLQ forward failed", slog.Uint64("id", row.ID), slog.Any("error", err))
	}
}

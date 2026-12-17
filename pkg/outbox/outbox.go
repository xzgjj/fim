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
	StatusPending   int8 = 0 // awaiting first/subsequent publish attempt
	StatusPublished int8 = 1 // published to the business topic
	StatusFailed    int8 = 2 // retry exhausted; DLQ delivery still pending
	StatusDLQSent   int8 = 3 // forwarded to DLQ successfully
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

// RelayOnce claims pending rows (and failed rows awaiting DLQ delivery when a
// DLQ topic is configured), publishes them, and updates their state. The
// SELECT ... FOR UPDATE SKIP LOCKED lock is held for the whole transaction,
// including the Sender.Send calls, so two concurrent relayers never publish the
// same row. A failed DLQ forward leaves status=StatusFailed so a later poll
// retries it after Kafka recovers.
func (r *Relayer) RelayOnce(ctx context.Context) (int, error) {
	if r == nil || r.DB == nil || r.Sender == nil || r.BatchSize <= 0 {
		return 0, ErrNotConfigured
	}
	nowFn := r.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	published := 0
	err := r.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		rows, err := r.claimRows(tx)
		if err != nil {
			return err
		}
		for i := range rows {
			ok, processErr := r.processRow(ctx, tx, &rows[i], nowFn)
			if processErr != nil {
				return processErr
			}
			if ok {
				published++
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return published, nil
}

func (r *Relayer) claimRows(tx *gorm.DB) ([]Row, error) {
	statuses := []int8{StatusPending}
	if r.DLQTopic != "" {
		statuses = append(statuses, StatusFailed)
	}
	var rows []Row
	err := tx.Raw(
		"SELECT * FROM outbox_event WHERE status IN ? ORDER BY id LIMIT ? FOR UPDATE SKIP LOCKED",
		statuses, r.BatchSize,
	).Scan(&rows).Error
	return rows, err
}

func (r *Relayer) processRow(ctx context.Context, tx *gorm.DB, row *Row, nowFn func() time.Time) (bool, error) {
	if row.Status == StatusFailed {
		return false, r.retryDLQ(ctx, tx, row)
	}
	if sendErr := r.Sender.Send(ctx, row.Topic, row.MsgKey, row.Payload); sendErr != nil {
		return false, r.handleSendFailure(ctx, tx, row, sendErr)
	}
	now := nowFn()
	res := tx.Model(&Row{}).Where("id = ? AND status = ?", row.ID, StatusPending).
		Updates(map[string]any{"status": StatusPublished, "published_at": now})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

func (r *Relayer) retryDLQ(ctx context.Context, tx *gorm.DB, row *Row) error {
	if err := r.forwardDLQ(ctx, row); err != nil {
		r.logError("outbox DLQ forward failed", row.ID, err)
		return nil
	}
	return tx.Model(&Row{}).Where("id = ?", row.ID).Update("status", StatusDLQSent).Error
}

func (r *Relayer) handleSendFailure(ctx context.Context, tx *gorm.DB, row *Row, sendErr error) error {
	newRetry := row.RetryCount + 1
	updates := map[string]any{"retry_count": newRetry}
	if r.MaxRetry > 0 && newRetry >= r.MaxRetry {
		updates["status"] = r.exhaustedStatus(ctx, row)
	}
	if err := tx.Model(&Row{}).Where("id = ?", row.ID).Updates(updates).Error; err != nil {
		return err
	}
	r.logWarn("outbox publish failed", row.ID, sendErr)
	return nil
}

func (r *Relayer) exhaustedStatus(ctx context.Context, row *Row) int8 {
	if r.DLQTopic == "" {
		return StatusFailed
	}
	if err := r.forwardDLQ(ctx, row); err != nil {
		r.logError("outbox DLQ forward failed", row.ID, err)
		return StatusFailed
	}
	return StatusDLQSent
}

// forwardDLQ forwards a permanently failed row to the configured DLQ topic.
func (r *Relayer) forwardDLQ(ctx context.Context, row *Row) error {
	if r.DLQTopic == "" {
		return errors.New("outbox: DLQ topic not configured")
	}
	return r.Sender.Send(ctx, r.DLQTopic, row.MsgKey, row.Payload)
}

func (r *Relayer) logWarn(msg string, id uint64, err error) {
	if r.Logger != nil {
		r.Logger.Warn(msg, slog.Uint64("id", id), slog.Any("error", err))
	}
}

func (r *Relayer) logError(msg string, id uint64, err error) {
	if r.Logger != nil {
		r.Logger.Error(msg, slog.Uint64("id", id), slog.Any("error", err))
	}
}

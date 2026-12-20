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
	"sync"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"fim/pkg/backoff"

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

// Relayer defaults. They are conservative dev values; production values must
// be回填 from measured Kafka latency (see implementation-notes).
const (
	DefaultMaxRetry     = 5
	DefaultLease        = 30 * time.Second
	DefaultRetryBackoff = 1 * time.Second
	DefaultMaxBackoff   = 5 * time.Minute
	DefaultSendTimeout  = 5 * time.Second
)

// Row is the gorm mapping of the shared outbox_event table.
type Row struct {
	ID          uint64     `gorm:"primaryKey;column:id;autoIncrement"`
	EventID     string     `gorm:"column:event_id;size:36;uniqueIndex:uk_event_id"`
	Topic       string     `gorm:"column:topic;size:128"`
	MsgKey      string     `gorm:"column:msg_key;size:128"`
	Payload     []byte     `gorm:"column:payload;type:json"`
	Status      int8       `gorm:"column:status;index:idx_claim,priority:1;index:idx_published,priority:1"`
	RetryCount  int        `gorm:"column:retry_count"`
	CreatedAt   time.Time  `gorm:"column:created_at"`
	PublishedAt *time.Time `gorm:"column:published_at;index:idx_published,priority:2"`
	NextRetryAt *time.Time `gorm:"column:next_retry_at;type:datetime(3);index:idx_claim,priority:2"`
	LockedUntil *time.Time `gorm:"column:locked_until;type:datetime(3)"`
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
	retryAt := ev.OccurredAt
	row := Row{
		EventID:     ev.EventID,
		Topic:       ev.Topic,
		MsgKey:      ev.MsgKey,
		Payload:     body,
		Status:      StatusPending,
		RetryCount:  0,
		CreatedAt:   ev.OccurredAt,
		NextRetryAt: &retryAt,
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

// Relayer publishes pending outbox rows in batches using a claim-lease model:
// a short transaction claims a batch (locked_until), network sends happen
// outside any transaction, and a second short transaction records the result.
// A crashed relayer never holds row locks and its lease expires for reclaim.
type Relayer struct {
	DB             *gorm.DB
	Sender         Sender
	BatchSize      int
	MaxRetry       int
	DLQTopic       string // optional: failed rows are also forwarded here
	Logger         *slog.Logger
	Now            func() time.Time
	Lease          time.Duration
	RetryBackoff   time.Duration
	MaxBackoff     time.Duration
	MaxConcurrency int // parallel publishes within one claimed batch (default 4)
	SendTimeout    time.Duration

	wakeOnce sync.Once
	wake     chan struct{}
}

// ErrNotConfigured is returned when the relayer lacks required dependencies.
var ErrNotConfigured = errors.New("outbox: relayer not configured")

// Wake returns the coalesced wake-up channel consumed by RunLoop/RunRelay. A
// nil relayer yields a nil channel so polling still works.
func (r *Relayer) Wake() <-chan struct{} {
	if r == nil {
		return nil
	}
	return r.wakeCh()
}

// Notify asks the relay loop to run a pass immediately. Producers call it
// after the transaction that enqueued the outbox row commits. It never blocks
// and coalesces concurrent signals into one pending wake-up.
func (r *Relayer) Notify() {
	if r == nil {
		return
	}
	select {
	case r.wakeCh() <- struct{}{}:
	default:
	}
}

func (r *Relayer) wakeCh() chan struct{} {
	r.wakeOnce.Do(func() {
		r.wake = make(chan struct{}, 1)
	})
	return r.wake
}

func (r *Relayer) defaults() {
	if r.MaxRetry <= 0 {
		r.MaxRetry = DefaultMaxRetry
	}
	if r.Lease <= 0 {
		r.Lease = DefaultLease
	}
	if r.RetryBackoff <= 0 {
		r.RetryBackoff = DefaultRetryBackoff
	}
	if r.MaxBackoff <= 0 {
		r.MaxBackoff = DefaultMaxBackoff
	}
	if r.SendTimeout <= 0 {
		r.SendTimeout = DefaultSendTimeout
	}
	if r.Now == nil {
		r.Now = time.Now
	}
}

// RelayOnce claims a batch, publishes outside the transaction and records the
// result. Send failures and deferred DLQ forwarding failures are recorded on
// the row (status / retry_count / next_retry_at) and are not returned as
// errors so one bad event cannot block the batch; monitor alerts surface the
// failed backlog. Only failures to persist state are returned.
func (r *Relayer) RelayOnce(ctx context.Context) (int, error) {
	if r == nil || r.DB == nil || r.Sender == nil || r.BatchSize <= 0 {
		return 0, ErrNotConfigured
	}
	r.defaults()
	rows, err := r.claim(ctx)
	if err != nil {
		return 0, err
	}
	published := 0
	var okIDs []uint64
	ok, errs := r.processBatch(ctx, rows)
	for i, id := range ok {
		if id {
			okIDs = append(okIDs, rows[i].ID)
		}
	}
	if len(okIDs) > 0 {
		now := r.Now()
		res := r.DB.WithContext(ctx).Model(&Row{}).
			Where("id IN ? AND status = ?", okIDs, StatusPending).
			Updates(map[string]any{
				"status": StatusPublished, "published_at": now,
				"locked_until": nil, "next_retry_at": nil,
			})
		if res.Error != nil {
			errs = append(errs, res.Error)
		} else {
			published = int(res.RowsAffected)
		}
	}
	return published, errors.Join(errs...)
}

// claim leases up to BatchSize eligible rows in a short transaction and
// releases the row locks before returning.
func (r *Relayer) claim(ctx context.Context) ([]Row, error) {
	var rows []Row
	now := r.Now()
	err := r.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		pending, err := r.claimStatus(tx, StatusPending, now, r.BatchSize)
		if err != nil {
			return err
		}
		rows = pending
		if r.DLQTopic != "" && len(rows) < r.BatchSize {
			failed, err := r.claimStatus(tx, StatusFailed, now, r.BatchSize-len(rows))
			if err != nil {
				return err
			}
			rows = append(rows, failed...)
		}
		if len(rows) == 0 {
			return nil
		}
		ids := make([]uint64, 0, len(rows))
		for i := range rows {
			ids = append(ids, rows[i].ID)
		}
		leaseUntil := now.Add(r.Lease)
		for i := range rows {
			rows[i].LockedUntil = &leaseUntil
		}
		return tx.Model(&Row{}).Where("id IN ?", ids).Update("locked_until", leaseUntil).Error
	})
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// claimStatus claims one lifecycle status ordered by next_retry_at/id so
// idx_claim(status, next_retry_at, id) supplies the order without filesort.
func (r *Relayer) claimStatus(tx *gorm.DB, status int8, now time.Time, limit int) ([]Row, error) {
	query, args := r.claimQuery(status, now, limit)
	var rows []Row
	if err := tx.Raw(query, args...).Scan(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *Relayer) claimQuery(status int8, now time.Time, limit int) (string, []any) {
	query := `SELECT * FROM outbox_event
WHERE status = ?
  AND next_retry_at <= ?
  AND (locked_until IS NULL OR locked_until <= ?)
ORDER BY next_retry_at, id
LIMIT ? FOR UPDATE SKIP LOCKED`
	return query, []any{status, now, now, limit}
}

// processBatch publishes claimed rows with bounded in-batch concurrency and
// returns per-row success flags (true = pending row ready to mark published).
func (r *Relayer) processBatch(ctx context.Context, rows []Row) ([]bool, []error) {
	ok := make([]bool, len(rows))
	var (
		mu   sync.Mutex
		errs []error
		wg   sync.WaitGroup
	)
	workers := r.MaxConcurrency
	if workers <= 0 {
		workers = 4
	}
	if workers > len(rows) {
		workers = len(rows)
	}
	if workers == 0 {
		return ok, nil
	}
	jobs := make(chan int)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				success, err := r.process(ctx, &rows[i])
				mu.Lock()
				ok[i] = success
				if err != nil {
					errs = append(errs, err)
				}
				mu.Unlock()
			}
		}()
	}
	for i := range rows {
		select {
		case jobs <- i:
		case <-ctx.Done():
			close(jobs)
			wg.Wait()
			return ok, append(errs, ctx.Err())
		}
	}
	close(jobs)
	wg.Wait()
	return ok, errs
}

func (r *Relayer) process(ctx context.Context, row *Row) (bool, error) {
	if row.Status == StatusFailed {
		return false, r.retryDLQ(ctx, row)
	}
	if err := r.sendWithTimeout(ctx, row.Topic, row); err != nil {
		return false, r.recordSendFailure(ctx, row, err)
	}
	return true, nil
}

func (r *Relayer) sendWithTimeout(ctx context.Context, topic string, row *Row) error {
	sctx, cancel := context.WithTimeout(ctx, r.SendTimeout)
	defer cancel()
	return r.Sender.Send(sctx, topic, row.MsgKey, row.Payload)
}

func (r *Relayer) recordSendFailure(ctx context.Context, row *Row, sendErr error) error {
	newRetry := row.RetryCount + 1
	now := r.Now()
	updates := map[string]any{
		"retry_count":   newRetry,
		"locked_until":  nil,
		"next_retry_at": now.Add(backoff.Duration(r.RetryBackoff, r.MaxBackoff, newRetry)),
	}
	if newRetry >= r.MaxRetry {
		updates["status"] = StatusFailed
		if r.DLQTopic != "" {
			if dlqErr := r.sendWithTimeout(ctx, r.DLQTopic, row); dlqErr == nil {
				updates["status"] = StatusDLQSent
				updates["published_at"] = now
				updates["next_retry_at"] = nil
			} else {
				r.logError("outbox DLQ forward failed", row.ID, dlqErr)
				r.logWarn("outbox publish failed", row.ID, sendErr)
				if res := r.DB.WithContext(ctx).Model(&Row{}).Where("id = ?", row.ID).Updates(updates); res.Error != nil {
					return errors.Join(res.Error, dlqErr)
				}
				return nil
			}
		}
	}
	if err := r.DB.WithContext(ctx).Model(&Row{}).Where("id = ?", row.ID).Updates(updates).Error; err != nil {
		return err
	}
	r.logWarn("outbox publish failed", row.ID, sendErr)
	return nil
}

// retryDLQ forwards a permanently failed row outside any transaction. A
// forwarding failure keeps the row in StatusFailed with backoff and is
// returned so callers/alerting are aware.
func (r *Relayer) retryDLQ(ctx context.Context, row *Row) error {
	now := r.Now()
	if err := r.sendWithTimeout(ctx, r.DLQTopic, row); err != nil {
		r.logError("outbox DLQ forward failed", row.ID, err)
		updates := map[string]any{
			"locked_until":  nil,
			"next_retry_at": now.Add(backoff.Duration(r.RetryBackoff, r.MaxBackoff, row.RetryCount+1)),
		}
		if dbErr := r.DB.WithContext(ctx).Model(&Row{}).Where("id = ?", row.ID).Updates(updates).Error; dbErr != nil {
			return errors.Join(err, dbErr)
		}
		return err
	}
	return r.DB.WithContext(ctx).Model(&Row{}).
		Where("id = ? AND status = ?", row.ID, StatusFailed).
		Updates(map[string]any{
			"status": StatusDLQSent, "published_at": now,
			"locked_until": nil, "next_retry_at": nil,
		}).Error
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

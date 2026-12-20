// Package logic implements the unified log service (spec5-1).
package logic

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"fim/app/log/rpc/model"
	logpb "fim/app/log/rpc/pb"
	"fim/pkg/adminauth"
	"fim/pkg/errno"
)

// Dedup records consumed event ids so Kafka redelivery is ignored. Seen must
// only report events that were persisted successfully; Mark is called after
// the batch insert succeeds.
type Dedup interface {
	Seen(ctx context.Context, key string) (bool, error)
	Mark(ctx context.Context, key string, ttl time.Duration) (bool, error)
}

// RedisDedup implements Dedup over Redis.
type RedisDedup struct{ rdb redis.Cmdable }

// NewRedisDedup wraps a Redis client.
func NewRedisDedup(rdb redis.Cmdable) *RedisDedup { return &RedisDedup{rdb: rdb} }

// Seen reports whether the event id was already persisted.
func (d *RedisDedup) Seen(ctx context.Context, key string) (bool, error) {
	if d == nil || d.rdb == nil {
		return false, nil
	}
	n, err := d.rdb.Exists(ctx, key).Result()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// Mark sets im:consumed:{eventId} with TTL.
func (d *RedisDedup) Mark(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	if d == nil || d.rdb == nil {
		return true, nil
	}
	return d.rdb.SetNX(ctx, key, 1, ttl).Result()
}

// Options configures a Service.
type Options struct {
	Store             model.Store
	Dedup             Dedup
	AdminToken        string
	BatchSize         int
	DetailMaxBytes    int
	DedupTTL          time.Duration
	MaxRangeDays      int
	QueryMaxLimit     int
	MaxBufferRows     int
	MaxBufferBytes    int
	Now               func() time.Time
	Logger            *slog.Logger
	OnDroppedRedacted func()
}

// Service implements logpb.LogServer and consumes Kafka log messages.
type Service struct {
	opts       Options
	admin      adminauth.Authorizer
	mu         sync.Mutex
	buffer     []model.LogEvent
	buffered   map[string]struct{}
	bufferSize int
	flushMu    sync.Mutex
	flushFail  bool
	dropped    int64
}

// bufferLimits returns the effective hard bounds of the in-memory buffer.
// When not configured they are derived from BatchSize and DetailMaxBytes
// (10 batches) so the buffer can never grow without bound during an outage.
func (o Options) bufferLimits() (int, int) {
	rows := o.MaxBufferRows
	if rows <= 0 {
		rows = 10 * o.BatchSize
	}
	bytes := o.MaxBufferBytes
	if bytes <= 0 {
		bytes = rows * (o.DetailMaxBytes + 512)
	}
	return rows, bytes
}

// New validates options and builds a Service.
func New(opts Options) (*Service, error) {
	if opts.Store == nil {
		return nil, errors.New("log logic: Store is required")
	}
	if opts.BatchSize <= 0 || opts.BatchSize > 1000 {
		return nil, errors.New("log logic: batch size must be in 1..1000")
	}
	if opts.DetailMaxBytes <= 0 {
		return nil, errors.New("log logic: detail max bytes must be positive")
	}
	if opts.MaxRangeDays <= 0 {
		opts.MaxRangeDays = 31
	}
	if opts.QueryMaxLimit <= 0 {
		opts.QueryMaxLimit = 200
	}
	if opts.DedupTTL <= 0 {
		opts.DedupTTL = 72 * time.Hour
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	return &Service{opts: opts, admin: adminauth.New(opts.AdminToken), buffered: map[string]struct{}{}}, nil
}

// sensitiveKeys are substrings that mark detail fields for masking.
var sensitiveKeys = []string{"password", "passwd", "token", "secret", "authorization", "cookie", "credential", "sdp", "privatekey"}

// Redact returns a deep copy of detail with sensitive fields replaced by "***".
func Redact(detail map[string]any) map[string]any {
	if detail == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(detail))
	for k, v := range detail {
		lower := strings.ToLower(k)
		masked := false
		for _, s := range sensitiveKeys {
			if strings.Contains(lower, s) {
				masked = true
				break
			}
		}
		if masked {
			out[k] = "***"
			continue
		}
		out[k] = redactValue(v)
	}
	return out
}

func redactValue(v any) any {
	switch typed := v.(type) {
	case map[string]any:
		return Redact(typed)
	case []any:
		out := make([]any, len(typed))
		for i := range typed {
			out[i] = redactValue(typed[i])
		}
		return out
	default:
		return v
	}
}

// Categorize maps an event type/source to a log category.
func Categorize(eventType, source string) string {
	if source == "client" {
		return "client"
	}
	switch eventType {
	case "user.login", "user.logout", "session.revoked":
		return "login"
	case "group.member.kicked", "admin.operation":
		return "audit"
	case "ws.disconnect":
		return "operation"
	}
	if strings.HasPrefix(eventType, "log.") {
		return "service"
	}
	return "service"
}

type incomingEvent struct {
	EventID    string          `json:"eventId"`
	EventType  string          `json:"eventType"`
	Service    string          `json:"service"`
	Level      string          `json:"level"`
	Category   string          `json:"category"`
	Source     string          `json:"source"`
	TraceID    string          `json:"traceId"`
	UserID     int64           `json:"userId"`
	IP         string          `json:"ip"`
	Producer   string          `json:"producer"`
	Detail     json.RawMessage `json:"detail"`
	Payload    json.RawMessage `json:"payload"`
	OccurredAt int64           `json:"occurredAt"`
}

func normalizeLevel(raw string) string {
	switch level := strings.ToLower(strings.TrimSpace(raw)); level {
	case "debug", "info", "warn", "error":
		return level
	default:
		return "info"
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func (s *Service) safeDetail(detailBytes json.RawMessage) []byte {
	detail := map[string]any{}
	if len(detailBytes) > 0 {
		_ = json.Unmarshal(detailBytes, &detail)
	}
	body, err := json.Marshal(Redact(detail))
	if err != nil {
		return []byte("{}")
	}
	if len(body) > s.opts.DetailMaxBytes {
		return []byte(`{"truncated":true}`)
	}
	return body
}

func (s *Service) normalize(ctx context.Context, raw []byte) (model.LogEvent, error) {
	var in incomingEvent
	if err := json.Unmarshal(raw, &in); err != nil {
		return model.LogEvent{}, errno.New(errno.InvalidParam, "日志事件格式错误")
	}
	if strings.TrimSpace(in.EventType) == "" {
		return model.LogEvent{}, errno.New(errno.InvalidParam, "缺少 eventType")
	}
	if in.EventID == "" {
		in.EventID = uuid.NewString()
	}
	detailBytes := in.Detail
	if len(in.Payload) > 0 && string(in.Payload) != "null" {
		detailBytes = in.Payload
	}
	category := strings.TrimSpace(in.Category)
	if category == "" {
		category = Categorize(in.EventType, in.Source)
	}
	occurred := s.opts.Now()
	if in.OccurredAt > 0 {
		occurred = time.UnixMilli(in.OccurredAt)
	}
	return model.LogEvent{
		EventID: truncate(in.EventID, 36), Category: truncate(category, 32),
		Service: truncate(firstNonEmpty(in.Service, in.Producer, "unknown"), 64),
		Level:   normalizeLevel(in.Level), EventType: truncate(in.EventType, 128), TraceID: truncate(in.TraceID, 64),
		UserID: in.UserID, IP: truncate(in.IP, 64), Source: truncate(firstNonEmpty(in.Source, "service"), 32),
		Detail: s.safeDetail(detailBytes), OccurredAt: occurred,
	}, nil
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

// ConsumeRaw handles one Kafka message (outbox envelope or direct event JSON).
// The buffer is bounded by MaxBufferRows/MaxBufferBytes: when the store is
// unavailable and the buffer is full new events are dropped and counted
// instead of growing memory without bound.
func (s *Service) ConsumeRaw(ctx context.Context, raw []byte) error {
	row, err := s.normalize(ctx, raw)
	if err != nil {
		return err
	}
	dedupKey := "im:consumed:" + row.EventID
	if s.opts.Dedup != nil {
		seen, err := s.opts.Dedup.Seen(ctx, dedupKey)
		if err != nil {
			s.opts.Logger.Warn("log dedup lookup failed, relying on unique key", slog.Any("error", err))
		} else if seen {
			return nil
		}
	}
	maxRows, maxBytes := s.opts.bufferLimits()
	rowSize := logRowSize(row)
	s.mu.Lock()
	if _, ok := s.buffered[row.EventID]; ok {
		failed := s.flushFail
		s.mu.Unlock()
		if !failed {
			return nil
		}
		// Redelivery of an event whose flush already failed: retry persisting it
		// so the Kafka offset is only committed after the row is durable.
		return s.Flush(ctx)
	}
	if len(s.buffer) >= maxRows || s.bufferSize+rowSize > maxBytes {
		s.dropped++
		s.mu.Unlock()
		s.opts.Logger.Warn("log buffer full, dropping event",
			slog.String("eventId", row.EventID), slog.Int("buffered", maxRows))
		return nil
	}
	s.buffer = append(s.buffer, row)
	s.buffered[row.EventID] = struct{}{}
	s.bufferSize += rowSize
	full := len(s.buffer) >= s.opts.BatchSize
	s.mu.Unlock()
	if full {
		return s.Flush(ctx)
	}
	return nil
}

func logRowSize(row model.LogEvent) int {
	return len(row.Detail) + len(row.EventID) + len(row.Category) + len(row.Service) +
		len(row.Level) + len(row.EventType) + len(row.TraceID) + len(row.IP) + len(row.Source) + 128
}

// Flush writes up to BatchSize buffered events; failed batches stay buffered
// for retry and dedup markers are only written after a successful insert.
func (s *Service) Flush(ctx context.Context) error {
	s.flushMu.Lock()
	defer s.flushMu.Unlock()
	s.mu.Lock()
	if len(s.buffer) == 0 {
		s.mu.Unlock()
		return nil
	}
	n := len(s.buffer)
	if n > s.opts.BatchSize {
		n = s.opts.BatchSize
	}
	batch := make([]model.LogEvent, n)
	copy(batch, s.buffer[:n])
	s.mu.Unlock()
	if err := s.opts.Store.InsertBatch(ctx, batch); err != nil {
		s.mu.Lock()
		s.flushFail = true
		s.mu.Unlock()
		return err
	}
	s.mu.Lock()
	s.flushFail = false
	s.mu.Unlock()
	if s.opts.Dedup != nil {
		for i := range batch {
			if _, err := s.opts.Dedup.Mark(ctx, "im:consumed:"+batch[i].EventID, s.opts.DedupTTL); err != nil {
				s.opts.Logger.Warn("log dedup mark failed, unique key still protects duplicates",
					slog.String("eventId", batch[i].EventID), slog.Any("error", err))
			}
		}
	}
	s.mu.Lock()
	s.buffer = append(s.buffer[:0], s.buffer[n:]...)
	for i := range batch {
		delete(s.buffered, batch[i].EventID)
	}
	s.bufferSize = 0
	for i := range s.buffer {
		s.bufferSize += logRowSize(s.buffer[i])
	}
	s.mu.Unlock()
	return nil
}

// BufferLen returns the number of buffered (unflushed) rows.
func (s *Service) BufferLen() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.buffer)
}

// Dropped returns the number of events dropped because the buffer was full.
func (s *Service) Dropped() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dropped
}

// RunFlusher periodically flushes the buffer until ctx ends. Consecutive
// failures back off exponentially up to 32x the base interval.
func (s *Service) RunFlusher(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		return
	}
	const maxBackoffFactor = 32
	wait := interval
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			_ = s.Flush(context.Background())
			return
		case <-timer.C:
			if err := s.Flush(ctx); err != nil {
				s.opts.Logger.Warn("log flush failed", slog.Any("error", err), slog.Duration("nextWait", wait))
				if next := wait * 2; next <= interval*maxBackoffFactor {
					wait = next
				}
			} else {
				wait = interval
			}
			timer.Reset(wait)
		}
	}
}

// RunCleanup deletes events older than retentionDays in bounded batches.
func (s *Service) RunCleanup(ctx context.Context, retentionDays int, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_, _ = s.Cleanup(ctx, retentionDays)
		}
	}
}

// Cleanup removes expired rows and returns the deleted count.
func (s *Service) Cleanup(ctx context.Context, retentionDays int) (int64, error) {
	if retentionDays <= 0 {
		retentionDays = 30
	}
	cutoff := s.opts.Now().AddDate(0, 0, -retentionDays)
	var total int64
	for i := 0; i < 10; i++ {
		n, err := s.opts.Store.DeleteBefore(ctx, cutoff)
		if err != nil {
			return total, err
		}
		total += n
		if n < 1000 {
			break
		}
	}
	return total, nil
}

// itemFromRow converts a stored row into its pb projection.
func itemFromRow(row *model.LogEvent) *logpb.LogItem {
	detail := map[string]any{}
	_ = json.Unmarshal(row.Detail, &detail)
	return &logpb.LogItem{
		EventID: row.EventID, Category: row.Category, Service: row.Service, Level: row.Level,
		EventType: row.EventType, TraceID: row.TraceID, UserID: row.UserID, IP: row.IP,
		Source: row.Source, Detail: detail, OccurredAt: row.OccurredAt.UnixMilli(),
	}
}

// QueryLogs validates filters and returns one page of logs.
func (s *Service) QueryLogs(ctx context.Context, req *logpb.QueryLogsReq) (*logpb.QueryLogsResp, error) {
	if _, err := s.admin.Authorize(ctx); err != nil {
		return nil, err
	}
	if req == nil {
		return nil, errno.New(errno.InvalidParam, "")
	}
	now := s.opts.Now()
	from, to := now.Add(-24*time.Hour), now
	if req.From > 0 {
		from = time.UnixMilli(req.From)
	}
	if req.To > 0 {
		to = time.UnixMilli(req.To)
	}
	if from.After(to) || to.Sub(from) > time.Duration(s.opts.MaxRangeDays)*24*time.Hour {
		return nil, errno.New(errno.InvalidParam, "查询时间范围不合法")
	}
	page, size := int(req.Page), int(req.PageSize)
	if page < 1 {
		page = 1
	}
	if size <= 0 {
		size = 20
	}
	if size > s.opts.QueryMaxLimit {
		size = s.opts.QueryMaxLimit
	}
	rows, total, err := s.opts.Store.Query(ctx, model.QueryFilter{
		Category: req.Category, Level: req.Level, Service: req.Service, EventType: req.EventType,
		UserID: req.UserID, TraceID: req.TraceID, Keyword: req.Keyword, From: from, To: to,
		Page: page, PageSize: size,
	})
	if err != nil {
		s.opts.Logger.Error("QueryLogs failed", slog.Any("error", err))
		return nil, errno.New(errno.InternalError, "")
	}
	items := make([]*logpb.LogItem, 0, len(rows))
	for i := range rows {
		items = append(items, itemFromRow(&rows[i]))
	}
	return &logpb.QueryLogsResp{Items: items, Total: total, HasMore: int64((page-1)*size+len(items)) < total}, nil
}

// WriteBatch writes explicit log items (internal/test path).
func (s *Service) WriteBatch(ctx context.Context, req *logpb.WriteBatchReq) (*logpb.WriteBatchResp, error) {
	if _, err := s.admin.Authorize(ctx); err != nil {
		return nil, err
	}
	if req == nil {
		return nil, errno.New(errno.InvalidParam, "")
	}
	if len(req.Events) > 1000 {
		return nil, errno.New(errno.InvalidParam, "单次写入事件数量超过上限")
	}
	rows := make([]model.LogEvent, 0, len(req.Events))
	for _, item := range req.Events {
		if item == nil || strings.TrimSpace(item.EventType) == "" {
			return nil, errno.New(errno.InvalidParam, "")
		}
		raw, _ := json.Marshal(item)
		row, err := s.normalize(ctx, raw)
		if err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	if err := s.opts.Store.InsertBatch(ctx, rows); err != nil {
		s.opts.Logger.Error("WriteBatch failed", slog.Any("error", err))
		return nil, errno.New(errno.InternalError, "")
	}
	return &logpb.WriteBatchResp{Written: int32(len(rows))}, nil
}

// StatsErrorRate aggregates per-event-type totals and error counts.
func (s *Service) StatsErrorRate(ctx context.Context, req *logpb.StatsErrorRateReq) (*logpb.StatsErrorRateResp, error) {
	if _, err := s.admin.Authorize(ctx); err != nil {
		return nil, err
	}
	if req == nil || req.From <= 0 || req.To <= req.From {
		return nil, errno.New(errno.InvalidParam, "")
	}
	if req.To-req.From > int64(s.opts.MaxRangeDays)*24*3600*1000 {
		return nil, errno.New(errno.InvalidParam, "查询时间范围不合法")
	}
	rows, err := s.opts.Store.ErrorRate(ctx, time.UnixMilli(req.From), time.UnixMilli(req.To))
	if err != nil {
		s.opts.Logger.Error("StatsErrorRate failed", slog.Any("error", err))
		return nil, errno.New(errno.InternalError, "")
	}
	items := make([]*logpb.ErrorRateItem, 0, len(rows))
	for i := range rows {
		items = append(items, &logpb.ErrorRateItem{EventType: rows[i].EventType, Total: rows[i].Total, Errors: rows[i].Errors})
	}
	return &logpb.StatsErrorRateResp{Items: items}, nil
}

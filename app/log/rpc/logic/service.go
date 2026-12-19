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

// Dedup marks consumed event ids so Kafka redelivery is ignored.
type Dedup interface {
	// Mark returns true when key was newly added.
	Mark(ctx context.Context, key string, ttl time.Duration) (bool, error)
}

// RedisDedup implements Dedup over Redis SET NX.
type RedisDedup struct{ rdb redis.Cmdable }

// NewRedisDedup wraps a Redis client.
func NewRedisDedup(rdb redis.Cmdable) *RedisDedup { return &RedisDedup{rdb: rdb} }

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
	Now               func() time.Time
	Logger            *slog.Logger
	OnDroppedRedacted func()
}

// Service implements logpb.LogServer and consumes Kafka log messages.
type Service struct {
	opts   Options
	admin  adminauth.Authorizer
	mu     sync.Mutex
	buffer []model.LogEvent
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
	return &Service{opts: opts, admin: adminauth.New(opts.AdminToken)}, nil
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
func (s *Service) ConsumeRaw(ctx context.Context, raw []byte) error {
	row, err := s.normalize(ctx, raw)
	if err != nil {
		return err
	}
	if s.opts.Dedup != nil {
		added, err := s.opts.Dedup.Mark(ctx, "im:consumed:"+row.EventID, s.opts.DedupTTL)
		if err != nil {
			s.opts.Logger.Warn("log dedup failed, relying on unique key", slog.Any("error", err))
		} else if !added {
			return nil
		}
	}
	s.mu.Lock()
	s.buffer = append(s.buffer, row)
	full := len(s.buffer) >= s.opts.BatchSize
	s.mu.Unlock()
	if full {
		return s.Flush(ctx)
	}
	return nil
}

// Flush writes buffered events; failed batches stay buffered for retry.
func (s *Service) Flush(ctx context.Context) error {
	s.mu.Lock()
	if len(s.buffer) == 0 {
		s.mu.Unlock()
		return nil
	}
	batch := make([]model.LogEvent, len(s.buffer))
	copy(batch, s.buffer)
	s.mu.Unlock()
	if err := s.opts.Store.InsertBatch(ctx, batch); err != nil {
		return err
	}
	s.mu.Lock()
	s.buffer = s.buffer[len(batch):]
	s.mu.Unlock()
	return nil
}

// BufferLen returns the number of buffered (unflushed) rows.
func (s *Service) BufferLen() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.buffer)
}

// RunFlusher periodically flushes the buffer until ctx ends.
func (s *Service) RunFlusher(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			_ = s.Flush(context.Background())
			return
		case <-ticker.C:
			if err := s.Flush(ctx); err != nil {
				s.opts.Logger.Warn("log flush failed", slog.Any("error", err))
			}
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

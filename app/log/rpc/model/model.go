// Package model persists structured log events (fim_log.log_event).
package model

import (
	"context"
	"encoding/json"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"fim/pkg/search"
)

// LogEvent is the gorm projection of fim_log.log_event.
type LogEvent struct {
	ID         uint64          `gorm:"primaryKey;column:id;autoIncrement"`
	EventID    string          `gorm:"column:event_id;size:36;uniqueIndex:uk_event_id"`
	Category   string          `gorm:"column:category;size:32"`
	Service    string          `gorm:"column:service;size:64"`
	Level      string          `gorm:"column:level;size:16"`
	EventType  string          `gorm:"column:event_type;size:128;index:idx_event_type_created,priority:1;index:ft_event_type,class:FULLTEXT,option:WITH PARSER ngram"`
	TraceID    string          `gorm:"column:trace_id;size:64"`
	UserID     int64           `gorm:"column:user_id"`
	IP         string          `gorm:"column:ip;size:64"`
	Source     string          `gorm:"column:source;size:32"`
	Detail     json.RawMessage `gorm:"column:detail;type:json"`
	OccurredAt time.Time       `gorm:"column:occurred_at;type:datetime(3)"`
	CreatedAt  time.Time       `gorm:"column:created_at;type:datetime(3);autoCreateTime;index:idx_event_type_created,priority:2"`
}

// TableName pins the physical table name.
func (LogEvent) TableName() string { return "log_event" }

// QueryFilter holds normalized query conditions.
type QueryFilter struct {
	Category  string
	Level     string
	Service   string
	EventType string
	UserID    int64
	TraceID   string
	Keyword   string
	From      time.Time
	To        time.Time
	Page      int
	PageSize  int
}

// ErrorRateItem is one event type's error count in a time window.
type ErrorRateItem struct {
	EventType string `json:"eventType"`
	Total     int64  `json:"total"`
	Errors    int64  `json:"errors"`
}

// Store is the persistence port consumed by logic.
type Store interface {
	InsertBatch(ctx context.Context, rows []LogEvent) error
	Query(ctx context.Context, f QueryFilter) ([]LogEvent, int64, error)
	ErrorRate(ctx context.Context, from, to time.Time) ([]ErrorRateItem, error)
	DeleteBefore(ctx context.Context, cutoff time.Time) (int64, error)
}

// GormStore implements Store on MySQL via GORM.
type GormStore struct{ db *gorm.DB }

// NewGormStore wraps a gorm DB handle.
func NewGormStore(db *gorm.DB) *GormStore { return &GormStore{db: db} }

// InsertBatch inserts rows idempotently (duplicate event_id rows are ignored).
func (s *GormStore) InsertBatch(ctx context.Context, rows []LogEvent) error {
	if len(rows) == 0 {
		return nil
	}
	return s.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&rows).Error
}

// Query returns one filtered page and the total count.
func (s *GormStore) Query(ctx context.Context, f QueryFilter) ([]LogEvent, int64, error) {
	q := s.db.WithContext(ctx).Model(&LogEvent{})
	if f.Category != "" {
		q = q.Where("category = ?", f.Category)
	}
	if f.Level != "" {
		q = q.Where("level = ?", f.Level)
	}
	if f.Service != "" {
		q = q.Where("service = ?", f.Service)
	}
	if f.EventType != "" {
		q = q.Where("event_type = ?", f.EventType)
	}
	if f.UserID > 0 {
		q = q.Where("user_id = ?", f.UserID)
	}
	if f.TraceID != "" {
		q = q.Where("trace_id = ?", f.TraceID)
	}
	if f.Keyword != "" {
		term := search.Parse(f.Keyword)
		if term.FullText {
			q = q.Where("MATCH(event_type) AGAINST(? IN NATURAL LANGUAGE MODE) AND event_type LIKE ?", term.Keyword, term.Pattern)
		} else {
			q = q.Where("event_type LIKE ?", term.Prefix)
		}
	}
	if !f.From.IsZero() {
		q = q.Where("created_at >= ?", f.From)
	}
	if !f.To.IsZero() {
		q = q.Where("created_at < ?", f.To)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []LogEvent
	offset := (f.Page - 1) * f.PageSize
	if err := q.Order("created_at DESC, id DESC").Offset(offset).Limit(f.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// ErrorRate aggregates totals/errors per event_type in [from, to).
func (s *GormStore) ErrorRate(ctx context.Context, from, to time.Time) ([]ErrorRateItem, error) {
	var items []ErrorRateItem
	err := s.db.WithContext(ctx).Model(&LogEvent{}).
		Select("event_type, COUNT(*) AS total, SUM(CASE WHEN level = 'error' THEN 1 ELSE 0 END) AS errors").
		Where("created_at >= ? AND created_at < ?", from, to).
		Group("event_type").Scan(&items).Error
	return items, err
}

// DeleteBefore removes rows older than cutoff in bounded batches.
func (s *GormStore) DeleteBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	res := s.db.WithContext(ctx).Exec("DELETE FROM log_event WHERE created_at < ? LIMIT 1000", cutoff)
	return res.RowsAffected, res.Error
}

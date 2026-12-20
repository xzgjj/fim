// Package model persists fim_system tables and exposes store ports to logic.
package model

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"fim/pkg/outbox"
)

// ErrNotFound is returned when a row does not exist.
var ErrNotFound = errors.New("system: not found")

// Admin is the gorm projection of sys_admin.
type Admin struct {
	ID                 uint64     `gorm:"primaryKey;column:id;autoIncrement"`
	Username           string     `gorm:"column:username;size:64;uniqueIndex:uk_username"`
	PasswordHash       string     `gorm:"column:password_hash;size:100"`
	Role               string     `gorm:"column:role;size:16"`
	Status             int8       `gorm:"column:status"`
	MustChangePassword bool       `gorm:"column:must_change_password"`
	LastLoginAt        *time.Time `gorm:"column:last_login_at;type:datetime(3)"`
	CreatedAt          time.Time  `gorm:"column:created_at;type:datetime(3)"`
	UpdatedAt          time.Time  `gorm:"column:updated_at;type:datetime(3)"`
}

// TableName pins the physical table name.
func (Admin) TableName() string { return "sys_admin" }

// Config is the gorm projection of sys_config.
type Config struct {
	Key         string          `gorm:"primaryKey;column:config_key;size:128"`
	Value       json.RawMessage `gorm:"column:config_value;type:json"`
	Description string          `gorm:"column:description;size:255"`
	UpdatedBy   int64           `gorm:"column:updated_by"`
	UpdatedAt   time.Time       `gorm:"column:updated_at;type:datetime(3)"`
}

// TableName pins the physical table name.
func (Config) TableName() string { return "sys_config" }

// Announcement statuses.
const (
	AnnouncementDraft     int8 = 0
	AnnouncementPublished int8 = 1
	AnnouncementOffline   int8 = 2
)

// Announcement is the gorm projection of sys_announcement.
type Announcement struct {
	ID          uint64     `gorm:"primaryKey;column:id;autoIncrement"`
	Title       string     `gorm:"column:title;size:128"`
	Content     string     `gorm:"column:content;type:text"`
	Status      int8       `gorm:"column:status"`
	PublisherID uint64     `gorm:"column:publisher_id"`
	PublishedAt *time.Time `gorm:"column:published_at;type:datetime(3)"`
	CreatedAt   time.Time  `gorm:"column:created_at;type:datetime(3)"`
	UpdatedAt   time.Time  `gorm:"column:updated_at;type:datetime(3)"`
}

// TableName pins the physical table name.
func (Announcement) TableName() string { return "sys_announcement" }

// StatDaily is the gorm projection of stat_daily.
type StatDaily struct {
	StatDate      time.Time `gorm:"primaryKey;column:stat_date;type:date"`
	NewUserCnt    int64     `gorm:"column:new_user_cnt"`
	ActiveUserCnt int64     `gorm:"column:active_user_cnt"`
	MessageCnt    int64     `gorm:"column:message_cnt"`
	GroupCnt      int64     `gorm:"column:group_cnt"`
	FileCnt       int64     `gorm:"column:file_cnt"`
	RecallCnt     int64     `gorm:"column:recall_cnt"`
	UpdatedAt     time.Time `gorm:"column:updated_at;type:datetime(3)"`
}

// TableName pins the physical table name.
func (StatDaily) TableName() string { return "stat_daily" }

// Stat fields accepted by IncrementStat.
const (
	StatNewUser = "new_user_cnt"
	StatActive  = "active_user_cnt"
	StatMessage = "message_cnt"
	StatGroup   = "group_cnt"
	StatFile    = "file_cnt"
	StatRecall  = "recall_cnt"
)

var statColumns = map[string]bool{
	StatNewUser: true, StatActive: true, StatMessage: true,
	StatGroup: true, StatFile: true, StatRecall: true,
}

// Store is the persistence port consumed by system logic.
type Store interface {
	AdminByUsername(ctx context.Context, username string) (*Admin, error)
	AdminByID(ctx context.Context, id uint64) (*Admin, error)
	UpdateAdminLogin(ctx context.Context, id uint64, now time.Time) error
	UpdateAdminPassword(ctx context.Context, id uint64, hash string) error

	ListConfigs(ctx context.Context) ([]Config, error)
	GetConfigs(ctx context.Context, keys []string) ([]Config, error)
	SetConfig(ctx context.Context, cfg Config) error
	DeleteConfig(ctx context.Context, key string) (bool, error)

	ListAnnouncements(ctx context.Context, offset, limit int) ([]Announcement, int64, error)
	GetAnnouncement(ctx context.Context, id uint64) (*Announcement, error)
	CreateAnnouncement(ctx context.Context, a *Announcement) error
	UpdateAnnouncement(ctx context.Context, id uint64, title, content string, now time.Time) error
	SetAnnouncementStatus(ctx context.Context, id uint64, status int8, now time.Time) error
	DeleteAnnouncement(ctx context.Context, id uint64) error
	ActiveAnnouncements(ctx context.Context, limit int) ([]Announcement, error)

	GetStat(ctx context.Context, date string) (*StatDaily, error)
	StatRange(ctx context.Context, from, to string) ([]StatDaily, error)
	IncrementStat(ctx context.Context, date, column string, delta int64) error

	EnqueueOutbox(ctx context.Context, ev outbox.Event) error
}

// GormStore implements Store on MySQL via GORM.
type GormStore struct{ db *gorm.DB }

// NewGormStore wraps a gorm DB handle.
func NewGormStore(db *gorm.DB) *GormStore { return &GormStore{db: db} }

func requireAffected(res *gorm.DB) error {
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func translate(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	}
	return err
}

// AdminByUsername loads one administrator by login name.
func (s *GormStore) AdminByUsername(ctx context.Context, username string) (*Admin, error) {
	var a Admin
	if err := s.db.WithContext(ctx).Where("username = ?", username).First(&a).Error; err != nil {
		return nil, translate(err)
	}
	return &a, nil
}

// AdminByID loads one administrator by primary key.
func (s *GormStore) AdminByID(ctx context.Context, id uint64) (*Admin, error) {
	var a Admin
	if err := s.db.WithContext(ctx).Where("id = ?", id).First(&a).Error; err != nil {
		return nil, translate(err)
	}
	return &a, nil
}

// UpdateAdminLogin records last_login_at.
func (s *GormStore) UpdateAdminLogin(ctx context.Context, id uint64, now time.Time) error {
	return s.db.WithContext(ctx).Model(&Admin{}).Where("id = ?", id).Update("last_login_at", now).Error
}

// UpdateAdminPassword replaces the bcrypt hash and clears the forced-change flag.
func (s *GormStore) UpdateAdminPassword(ctx context.Context, id uint64, hash string) error {
	return requireAffected(s.db.WithContext(ctx).Model(&Admin{}).Where("id = ?", id).
		Updates(map[string]any{"password_hash": hash, "must_change_password": false}))
}

// ListConfigs returns all config rows ordered by key.
func (s *GormStore) ListConfigs(ctx context.Context) ([]Config, error) {
	var rows []Config
	return rows, s.db.WithContext(ctx).Order("config_key").Find(&rows).Error
}

// GetConfigs returns selected keys.
func (s *GormStore) GetConfigs(ctx context.Context, keys []string) ([]Config, error) {
	var rows []Config
	return rows, s.db.WithContext(ctx).Where("config_key IN ?", keys).Find(&rows).Error
}

// SetConfig upserts one config row.
func (s *GormStore) SetConfig(ctx context.Context, cfg Config) error {
	return s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "config_key"}},
		DoUpdates: clause.AssignmentColumns([]string{"config_value", "description", "updated_by", "updated_at"}),
	}).Create(&cfg).Error
}

// DeleteConfig removes one config row.
func (s *GormStore) DeleteConfig(ctx context.Context, key string) (bool, error) {
	res := s.db.WithContext(ctx).Where("config_key = ?", key).Delete(&Config{})
	return res.RowsAffected > 0, res.Error
}

// ListAnnouncements pages announcements newest first.
func (s *GormStore) ListAnnouncements(ctx context.Context, offset, limit int) ([]Announcement, int64, error) {
	var total int64
	q := s.db.WithContext(ctx).Model(&Announcement{})
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []Announcement
	err := q.Order("id DESC").Offset(offset).Limit(limit).Find(&rows).Error
	return rows, total, err
}

// GetAnnouncement loads one announcement.
func (s *GormStore) GetAnnouncement(ctx context.Context, id uint64) (*Announcement, error) {
	var a Announcement
	if err := s.db.WithContext(ctx).First(&a, id).Error; err != nil {
		return nil, translate(err)
	}
	return &a, nil
}

// CreateAnnouncement inserts a row.
func (s *GormStore) CreateAnnouncement(ctx context.Context, a *Announcement) error {
	return s.db.WithContext(ctx).Create(a).Error
}

// UpdateAnnouncement edits title/content.
func (s *GormStore) UpdateAnnouncement(ctx context.Context, id uint64, title, content string, now time.Time) error {
	res := s.db.WithContext(ctx).Model(&Announcement{}).Where("id = ?", id).
		Updates(map[string]any{"title": title, "content": content, "updated_at": now})
	return requireAffected(res)
}

// SetAnnouncementStatus transitions status and stamps published_at when published.
func (s *GormStore) SetAnnouncementStatus(ctx context.Context, id uint64, status int8, now time.Time) error {
	updates := map[string]any{"status": status, "updated_at": now}
	if status == AnnouncementPublished {
		updates["published_at"] = now
	}
	res := s.db.WithContext(ctx).Model(&Announcement{}).Where("id = ?", id).Updates(updates)
	return requireAffected(res)
}

// DeleteAnnouncement removes one row.
func (s *GormStore) DeleteAnnouncement(ctx context.Context, id uint64) error {
	res := s.db.WithContext(ctx).Where("id = ?", id).Delete(&Announcement{})
	return requireAffected(res)
}

// ActiveAnnouncements lists published announcements newest first.
func (s *GormStore) ActiveAnnouncements(ctx context.Context, limit int) ([]Announcement, error) {
	var rows []Announcement
	err := s.db.WithContext(ctx).Where("status = ?", AnnouncementPublished).
		Order("published_at DESC, id DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

// GetStat reads one day's counters.
func (s *GormStore) GetStat(ctx context.Context, date string) (*StatDaily, error) {
	var row StatDaily
	err := s.db.WithContext(ctx).Raw("SELECT * FROM stat_daily WHERE stat_date = ?", date).Scan(&row).Error
	if err != nil {
		return nil, err
	}
	if row.StatDate.IsZero() {
		return nil, ErrNotFound
	}
	return &row, nil
}

// StatRange reads rows in [from, to] ordered by date.
func (s *GormStore) StatRange(ctx context.Context, from, to string) ([]StatDaily, error) {
	var rows []StatDaily
	err := s.db.WithContext(ctx).Raw(
		"SELECT * FROM stat_daily WHERE stat_date BETWEEN ? AND ? ORDER BY stat_date", from, to).Scan(&rows).Error
	return rows, err
}

// IncrementStat atomically increments one whitelisted counter for date.
func (s *GormStore) IncrementStat(ctx context.Context, date, column string, delta int64) error {
	if !statColumns[column] {
		return errors.New("system: invalid stat column")
	}
	sql := "INSERT INTO stat_daily (stat_date, " + column + ", updated_at) VALUES (?, ?, NOW(3)) " +
		"ON DUPLICATE KEY UPDATE " + column + " = " + column + " + ?, updated_at = NOW(3)"
	return s.db.WithContext(ctx).Exec(sql, date, delta, delta).Error
}

// EnqueueOutbox appends one event to fim_system.outbox_event.
func (s *GormStore) EnqueueOutbox(ctx context.Context, ev outbox.Event) error {
	return outbox.Enqueue(s.db.WithContext(ctx), ev)
}

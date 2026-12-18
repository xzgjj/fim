// Package model defines the file domain entity and persistence port
// (docs/fim数据模型与接口设计.md section 2.5).
package model

import (
	"context"
	"errors"
	"time"

	"fim/pkg/outbox"
)

// File categories (file_object.category).
const (
	CategoryImage  int8 = 1
	CategoryFile   int8 = 2
	CategoryVoice  int8 = 3
	CategoryVideo  int8 = 4
	CategoryAvatar int8 = 5
)

// File status values (file_object.status).
const (
	StatusActive  int8 = 0
	StatusDeleted int8 = 1
)

// ErrNotFound is returned when a requested row does not exist.
var ErrNotFound = errors.New("file: not found")

// FileObject maps the file_object table.
type FileObject struct {
	ID           uint64    `gorm:"primaryKey;column:id"`
	UploaderID   uint64    `gorm:"column:uploader_id"`
	Bucket       string    `gorm:"column:bucket;size:64"`
	ObjectKey    string    `gorm:"column:object_key;size:128;uniqueIndex:uk_object_key"`
	OriginalName string    `gorm:"column:original_name;size:255"`
	Size         int64     `gorm:"column:size"`
	Mime         string    `gorm:"column:mime;size:128"`
	Sha256       string    `gorm:"column:sha256;size:64"`
	Category     int8      `gorm:"column:category"`
	Status       int8      `gorm:"column:status"`
	ObjectPurged int8      `gorm:"column:object_purged"`
	CreatedAt    time.Time `gorm:"column:created_at;type:datetime(3)"`
	UpdatedAt    time.Time `gorm:"column:updated_at;type:datetime(3)"`
}

// TableName pins the table name.
func (FileObject) TableName() string { return "file_object" }

// Store is the persistence port of the file service.
type Store interface {
	// InsertWithOutbox inserts row and the outbox event in one transaction.
	InsertWithOutbox(ctx context.Context, row *FileObject, ev outbox.Event) error
	GetByID(ctx context.Context, id uint64) (*FileObject, error)
	GetByIDs(ctx context.Context, ids []uint64) ([]FileObject, error)
	// MarkDeletedWithOutbox flips status=1 and enqueues the event atomically.
	MarkDeletedWithOutbox(ctx context.Context, id uint64, now time.Time, ev outbox.Event) error
	// ListDeletedUnpurged lists status=1 rows whose object is not yet removed.
	ListDeletedUnpurged(ctx context.Context, limit int) ([]FileObject, error)
	// MarkObjectPurged records that the object-storage object is gone.
	MarkObjectPurged(ctx context.Context, id uint64, now time.Time) error
}

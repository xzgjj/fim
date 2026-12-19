package model

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"fim/pkg/outbox"
)

// GormStore implements Store on MySQL via GORM.
type GormStore struct {
	db *gorm.DB
}

// NewGormStore wraps a gorm DB handle.
func NewGormStore(db *gorm.DB) *GormStore { return &GormStore{db: db} }

func translate(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	}
	return err
}

// InsertWithOutbox inserts the file row and outbox event atomically.
func (s *GormStore) InsertWithOutbox(ctx context.Context, row *FileObject, ev outbox.Event) error {
	return translate(s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(row).Error; err != nil {
			return err
		}
		return outbox.Enqueue(tx, ev)
	}))
}

// GetByID loads one file row.
func (s *GormStore) GetByID(ctx context.Context, id uint64) (*FileObject, error) {
	var row FileObject
	if err := s.db.WithContext(ctx).Where("id = ?", id).First(&row).Error; err != nil {
		return nil, translate(err)
	}
	return &row, nil
}

// GetByIDs loads every existing row whose id is in ids.
func (s *GormStore) GetByIDs(ctx context.Context, ids []uint64) ([]FileObject, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var rows []FileObject
	if err := s.db.WithContext(ctx).Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return nil, translate(err)
	}
	return rows, nil
}

// MarkDeletedWithOutbox flips status=1 and enqueues the deleted event atomically.
func (s *GormStore) MarkDeletedWithOutbox(ctx context.Context, id uint64, now time.Time, ev outbox.Event) error {
	return translate(s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&FileObject{}).Where("id = ? AND status = ?", id, StatusActive).
			Updates(map[string]any{"status": StatusDeleted, "updated_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrNotFound
		}
		return outbox.Enqueue(tx, ev)
	}))
}

// ListDeletedUnpurged lists soft-deleted rows whose object still needs removal.
func (s *GormStore) ListDeletedUnpurged(ctx context.Context, limit int) ([]FileObject, error) {
	var rows []FileObject
	err := s.db.WithContext(ctx).
		Where("status = ? AND object_purged = ?", StatusDeleted, 0).
		Order("id ASC").Limit(limit).Find(&rows).Error
	return rows, translate(err)
}

// MarkObjectPurged records that the object was removed from storage.
func (s *GormStore) MarkObjectPurged(ctx context.Context, id uint64, now time.Time) error {
	return translate(s.db.WithContext(ctx).Model(&FileObject{}).Where("id = ?", id).
		Updates(map[string]any{"object_purged": 1, "updated_at": now}).Error)
}

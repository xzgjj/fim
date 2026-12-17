package model

import (
	"context"
	"errors"
	"time"

	mysqldriver "github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
)

// GormStore implements Store on MySQL via GORM.
type GormStore struct {
	db *gorm.DB
}

// NewGormStore wraps a gorm DB handle.
func NewGormStore(db *gorm.DB) *GormStore {
	return &GormStore{db: db}
}

func translate(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	}
	var mysqlErr *mysqldriver.MySQLError
	if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
		return ErrDuplicate
	}
	return err
}

// Create inserts a new user profile row.
func (s *GormStore) Create(ctx context.Context, u *User) error {
	return translate(s.db.WithContext(ctx).Create(u).Error)
}

// Get loads one profile by id.
func (s *GormStore) Get(ctx context.Context, id uint64) (*User, error) {
	var u User
	if err := s.db.WithContext(ctx).Where("id = ?", id).First(&u).Error; err != nil {
		return nil, translate(err)
	}
	return &u, nil
}

// Update applies whitelisted column updates then reloads the row.
func (s *GormStore) Update(ctx context.Context, id uint64, fields map[string]any, now time.Time) (*User, error) {
	update := make(map[string]any, len(fields)+1)
	for k, v := range fields {
		update[k] = v
	}
	update["updated_at"] = now
	var result *User
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&User{}).Where("id = ?", id).Updates(update)
		if res.Error != nil {
			return translate(res.Error)
		}
		if res.RowsAffected == 0 {
			// MySQL reports 0 affected rows when values are unchanged; distinguish missing rows.
			var exists int64
			if err := tx.Model(&User{}).Where("id = ?", id).Count(&exists).Error; err != nil {
				return translate(err)
			}
			if exists == 0 {
				return ErrNotFound
			}
		}
		var u User
		if err := tx.Where("id = ?", id).First(&u).Error; err != nil {
			return translate(err)
		}
		result = &u
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

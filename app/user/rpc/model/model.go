// Package model implements persistence for user profiles (fim_user.user).
package model

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
)

// Sentinel errors returned by Store implementations.
var (
	ErrNotFound  = errors.New("user: not found")
	ErrDuplicate = errors.New("user: duplicate account")
)

// UserStatus values stored in the user table.
const (
	StatusNormal int8 = 0
	StatusBanned int8 = 1
)

// User is the gorm projection of fim_user.user.
type User struct {
	ID           uint64         `gorm:"primaryKey;column:id"`
	Account      string         `gorm:"column:account"`
	Nickname     string         `gorm:"column:nickname"`
	AvatarFileID uint64         `gorm:"column:avatar_file_id"`
	Signature    string         `gorm:"column:signature"`
	Gender       int8           `gorm:"column:gender"`
	Status       int8           `gorm:"column:status"`
	CreatedAt    time.Time      `gorm:"column:created_at"`
	UpdatedAt    time.Time      `gorm:"column:updated_at"`
	DeletedAt    gorm.DeletedAt `gorm:"column:deleted_at;index"`
}

// TableName pins the physical table name.
func (User) TableName() string { return "user" }

// Store is the persistence port consumed by logic.
type Store interface {
	// Create inserts u; returns ErrDuplicate when the account already exists.
	Create(ctx context.Context, u *User) error
	// Get loads a non-deleted profile; returns ErrNotFound when absent.
	Get(ctx context.Context, id uint64) (*User, error)
	// Update applies column updates and returns the fresh row; ErrNotFound if absent.
	Update(ctx context.Context, id uint64, fields map[string]any, now time.Time) (*User, error)
}

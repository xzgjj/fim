// Package model defines the auth database entities and the persistence port.
package model

import (
	"context"
	"errors"
	"time"

	"fim/pkg/outbox"
)

// Sentinel errors mapped by logic into business codes.
var (
	ErrNotFound  = errors.New("model: not found")
	ErrDuplicate = errors.New("model: duplicate")
)

// Account status values stored in auth_account.status.
const (
	AccountStatusActive   int8 = 0
	AccountStatusDisabled int8 = 1
	AccountStatusPending  int8 = 2
)

// Session status values stored in auth_session.status.
const (
	SessionStatusActive  int8 = 0
	SessionStatusLogout  int8 = 1
	SessionStatusRevoked int8 = 2
)

// Account is the auth_account row.
type Account struct {
	ID           uint64    `gorm:"primaryKey;column:id;autoIncrement:false"`
	UserID       uint64    `gorm:"column:user_id"`
	Account      string    `gorm:"column:account"`
	PasswordHash string    `gorm:"column:password_hash"`
	Status       int8      `gorm:"column:status"`
	CreatedAt    time.Time `gorm:"column:created_at"`
	UpdatedAt    time.Time `gorm:"column:updated_at"`
}

// TableName pins the auth_account table.
func (Account) TableName() string { return "auth_account" }

// Session is the auth_session row.
type Session struct {
	ID               uint64    `gorm:"primaryKey;column:id;autoIncrement:false"`
	UserID           uint64    `gorm:"column:user_id"`
	DeviceID         string    `gorm:"column:device_id"`
	DeviceName       string    `gorm:"column:device_name"`
	IP               string    `gorm:"column:ip"`
	UserAgent        string    `gorm:"column:user_agent"`
	RefreshTokenHash string    `gorm:"column:refresh_token_hash"`
	ExpiresAt        time.Time `gorm:"column:expires_at"`
	Status           int8      `gorm:"column:status"`
	LastActiveAt     time.Time `gorm:"column:last_active_at"`
	CreatedAt        time.Time `gorm:"column:created_at"`
	UpdatedAt        time.Time `gorm:"column:updated_at"`
}

// TableName pins the auth_session table.
func (Session) TableName() string { return "auth_session" }

// AuthStore is the persistence port consumed by auth logic. Transactional
// methods persist business state and the outbox event atomically.
type AuthStore interface {
	CreateAccount(ctx context.Context, acc *Account) error
	RemovePendingAccount(ctx context.Context, id uint64) error
	ActivateAccount(ctx context.Context, id uint64, now time.Time) error
	AccountByAccount(ctx context.Context, account string) (*Account, error)
	AccountByUserID(ctx context.Context, userID uint64) (*Account, error)

	CreateSessionWithEvent(ctx context.Context, sess *Session, ev outbox.Event) error
	RotateSession(ctx context.Context, id uint64, oldHash, newHash string, expires, now time.Time) (bool, error)
	RevokeSessionsWithEvent(ctx context.Context, userID uint64, deviceID string, now time.Time, ev outbox.Event) ([]uint64, error)
	LogoutSessionWithEvent(ctx context.Context, userID uint64, deviceID string, now time.Time, ev outbox.Event) ([]uint64, error)
	SetAccountStatusWithEvent(ctx context.Context, userID uint64, status int8, now time.Time, ev outbox.Event) ([]uint64, error)
	SetAccountStatus(ctx context.Context, userID uint64, status int8, now time.Time) error
	UpdateSessionActivity(ctx context.Context, id uint64, ip, userAgent string, now time.Time) error
	ListActiveSessions(ctx context.Context, userID uint64, now time.Time) ([]Session, error)
	SessionByID(ctx context.Context, id uint64) (*Session, error)

	ListPendingAccounts(ctx context.Context, createdBefore time.Time, limit int) ([]Account, error)
	DeleteAccounts(ctx context.Context, ids []uint64) error
}

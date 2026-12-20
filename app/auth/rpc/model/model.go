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
	// ErrSessionActive means the user already holds an active, unexpired
	// session on the same device; a second login must be rejected.
	ErrSessionActive = errors.New("model: session already active on device")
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
	UserID       uint64    `gorm:"column:user_id;not null;uniqueIndex:uk_user_id"`
	Account      string    `gorm:"column:account;type:varchar(64);not null;uniqueIndex:uk_account"`
	PasswordHash string    `gorm:"column:password_hash;type:varchar(100);not null"`
	Status       int8      `gorm:"column:status;not null;default:2"`
	CreatedAt    time.Time `gorm:"column:created_at;type:datetime(3);not null"`
	UpdatedAt    time.Time `gorm:"column:updated_at;type:datetime(3);not null"`
}

// TableName pins the auth_account table.
func (Account) TableName() string { return "auth_account" }

// Session is the auth_session row.
type Session struct {
	ID               uint64    `gorm:"primaryKey;column:id;autoIncrement:false"`
	UserID           uint64    `gorm:"column:user_id;not null;index:idx_user_device_status,priority:1;index:idx_user_status_expires,priority:1;uniqueIndex:uk_active_device,priority:1"`
	DeviceID         string    `gorm:"column:device_id;type:varchar(64);not null;index:idx_user_device_status,priority:2;uniqueIndex:uk_active_device,priority:2"`
	DeviceName       string    `gorm:"column:device_name;type:varchar(128);not null;default:''"`
	IP               string    `gorm:"column:ip;type:varchar(64);not null;default:''"`
	UserAgent        string    `gorm:"column:user_agent;type:varchar(255);not null;default:''"`
	RefreshTokenHash string    `gorm:"column:refresh_token_hash;type:char(64);not null"`
	ExpiresAt        time.Time `gorm:"column:expires_at;type:datetime(3);not null;index:idx_expires_status,priority:1;index:idx_user_status_expires,priority:3"`
	Status           int8      `gorm:"column:status;not null;default:0;index:idx_user_device_status,priority:3;index:idx_expires_status,priority:2;index:idx_user_status_expires,priority:2"`
	ActiveKey        *int8     `gorm:"column:active_key;type:tinyint GENERATED ALWAYS AS (CASE WHEN status = 0 THEN 1 ELSE NULL END) STORED;->;uniqueIndex:uk_active_device,priority:3"`
	LastActiveAt     time.Time `gorm:"column:last_active_at;type:datetime(3);not null"`
	CreatedAt        time.Time `gorm:"column:created_at;type:datetime(3);not null"`
	UpdatedAt        time.Time `gorm:"column:updated_at;type:datetime(3);not null"`
}

// TableName pins the auth_session table.
func (Session) TableName() string { return "auth_session" }

// AuthStore is the persistence port consumed by auth logic. Transactional
// methods persist business state and the outbox event atomically.
type AuthStore interface {
	CreateAccount(ctx context.Context, acc *Account) error
	RemovePendingAccount(ctx context.Context, id uint64) error
	ActivateAccount(ctx context.Context, id uint64, now time.Time) error
	// ActivateAccountWithEvent atomically activates the account and enqueues
	// the user.register outbox event (required production port).
	ActivateAccountWithEvent(ctx context.Context, id uint64, now time.Time, ev outbox.Event) error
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
	CleanupSessions(ctx context.Context, now time.Time, limit int) (int64, error)
}

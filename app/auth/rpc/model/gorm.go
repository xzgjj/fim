package model

import (
	"context"
	"errors"
	"strings"
	"time"

	mysqldriver "github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"fim/pkg/dbtx"
	"fim/pkg/outbox"
)

// GormStore implements AuthStore on MySQL via GORM.
type GormStore struct {
	db *gorm.DB
}

// NewGormStore wraps a gorm DB handle.
func NewGormStore(db *gorm.DB) *GormStore {
	return &GormStore{db: db}
}

// translate normalizes gorm/driver errors into model sentinels.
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

// CreateAccount inserts a new account row.
func (s *GormStore) CreateAccount(ctx context.Context, acc *Account) error {
	return translate(s.db.WithContext(ctx).Create(acc).Error)
}

// RemovePendingAccount compensates a failed registration only while pending.
func (s *GormStore) RemovePendingAccount(ctx context.Context, id uint64) error {
	return translate(s.db.WithContext(ctx).
		Where("id = ? AND status = ?", id, AccountStatusPending).
		Delete(&Account{}).Error)
}

// ActivateAccount flips a pending account to active.
func (s *GormStore) ActivateAccount(ctx context.Context, id uint64, now time.Time) error {
	result := s.db.WithContext(ctx).Model(&Account{}).
		Where("id = ? AND status = ?", id, AccountStatusPending).
		Updates(map[string]any{"status": AccountStatusActive, "updated_at": now})
	return translate(result.Error)
}

// AccountByAccount looks up an account by login name.
func (s *GormStore) AccountByAccount(ctx context.Context, account string) (*Account, error) {
	var acc Account
	if err := s.db.WithContext(ctx).Where("account = ?", account).First(&acc).Error; err != nil {
		return nil, translate(err)
	}
	return &acc, nil
}

// AccountByUserID looks up an account by its user id.
func (s *GormStore) AccountByUserID(ctx context.Context, userID uint64) (*Account, error) {
	var acc Account
	if err := s.db.WithContext(ctx).Where("user_id = ?", userID).First(&acc).Error; err != nil {
		return nil, translate(err)
	}
	return &acc, nil
}

// CreateSessionWithEvent inserts the session and its outbox event atomically.
// It first locks the active sessions of the same user+device, so a second
// login on one device is rejected with ErrSessionActive even when concurrent.
func (s *GormStore) CreateSessionWithEvent(ctx context.Context, sess *Session, ev outbox.Event) error {
	return translate(dbtx.Retry(ctx, dbtx.DefaultAttempts, func() error {
		return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			var active []Session
			err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Select("id").
				Where("user_id = ? AND device_id = ? AND status = ? AND expires_at > ?",
					sess.UserID, sess.DeviceID, SessionStatusActive, sess.CreatedAt).
				Limit(1).
				Find(&active).Error
			if err != nil {
				return err
			}
			if len(active) > 0 {
				return ErrSessionActive
			}
			if err := tx.Create(sess).Error; err != nil {
				if IsActiveDeviceConflict(err) {
					return ErrSessionActive
				}
				return err
			}
			return outbox.Enqueue(tx, ev)
		})
	}))
}

// IsActiveDeviceConflict reports whether err is the MySQL duplicate-key error
// raised by the active-session unique constraint uk_active_device.
func IsActiveDeviceConflict(err error) bool {
	var mysqlErr *mysqldriver.MySQLError
	return errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 &&
		strings.Contains(mysqlErr.Message, "uk_active_device")
}

// RotateSession swaps the refresh hash only when the presented old hash is still
// current and the session is active and unexpired.
func (s *GormStore) RotateSession(ctx context.Context, id uint64, oldHash, newHash string, expires, now time.Time) (bool, error) {
	result := s.db.WithContext(ctx).Model(&Session{}).
		Where("id = ? AND refresh_token_hash = ? AND status = ? AND expires_at > ?",
			id, oldHash, SessionStatusActive, now).
		Updates(map[string]any{
			"refresh_token_hash": newHash,
			"expires_at":         expires,
			"last_active_at":     now,
			"updated_at":         now,
		})
	if result.Error != nil {
		return false, translate(result.Error)
	}
	return result.RowsAffected == 1, nil
}

// RevokeSessionsWithEvent revokes active sessions (one device, or all when
// deviceID is empty) and writes the event in the same transaction.
func (s *GormStore) RevokeSessionsWithEvent(ctx context.Context, userID uint64, deviceID string, now time.Time, ev outbox.Event) ([]uint64, error) {
	var ids []uint64
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		query := tx.Model(&Session{}).
			Where("user_id = ? AND status = ?", userID, SessionStatusActive)
		if deviceID != "" {
			query = query.Where("device_id = ?", deviceID)
		}
		if err := query.Pluck("id", &ids).Error; err != nil {
			return err
		}
		if err := tx.Model(&Session{}).
			Where("user_id = ? AND status = ?", userID, SessionStatusActive).
			Scopes(scopeDevice(deviceID)).
			Updates(map[string]any{"status": SessionStatusRevoked, "updated_at": now}).Error; err != nil {
			return err
		}
		return outbox.Enqueue(tx, ev)
	})
	return ids, translate(err)
}

// LogoutSessionWithEvent marks the device's active sessions logged out.
func (s *GormStore) LogoutSessionWithEvent(ctx context.Context, userID uint64, deviceID string, now time.Time, ev outbox.Event) ([]uint64, error) {
	var ids []uint64
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&Session{}).
			Where("user_id = ? AND device_id = ? AND status = ?", userID, deviceID, SessionStatusActive).
			Pluck("id", &ids).Error; err != nil {
			return err
		}
		if err := tx.Model(&Session{}).
			Where("user_id = ? AND device_id = ? AND status = ?", userID, deviceID, SessionStatusActive).
			Updates(map[string]any{"status": SessionStatusLogout, "updated_at": now}).Error; err != nil {
			return err
		}
		return outbox.Enqueue(tx, ev)
	})
	return ids, translate(err)
}

// SetAccountStatusWithEvent updates account status, revokes all active sessions
// and appends the event atomically (used for ban).
func (s *GormStore) SetAccountStatusWithEvent(ctx context.Context, userID uint64, status int8, now time.Time, ev outbox.Event) ([]uint64, error) {
	var ids []uint64
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&Account{}).Where("user_id = ?", userID).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return ErrNotFound
		}
		if err := tx.Model(&Account{}).Where("user_id = ?", userID).
			Updates(map[string]any{"status": status, "updated_at": now}).Error; err != nil {
			return err
		}
		if err := tx.Model(&Session{}).
			Where("user_id = ? AND status = ?", userID, SessionStatusActive).
			Pluck("id", &ids).Error; err != nil {
			return err
		}
		if err := tx.Model(&Session{}).
			Where("user_id = ? AND status = ?", userID, SessionStatusActive).
			Updates(map[string]any{"status": SessionStatusRevoked, "updated_at": now}).Error; err != nil {
			return err
		}
		return outbox.Enqueue(tx, ev)
	})
	return ids, translate(err)
}

// SetAccountStatus updates only the account status (used for unban). It
// verifies the account exists because MySQL reports 0 rows for a no-op update.
func (s *GormStore) SetAccountStatus(ctx context.Context, userID uint64, status int8, now time.Time) error {
	var count int64
	if err := s.db.WithContext(ctx).Model(&Account{}).Where("user_id = ?", userID).Count(&count).Error; err != nil {
		return translate(err)
	}
	if count == 0 {
		return ErrNotFound
	}
	return translate(s.db.WithContext(ctx).Model(&Account{}).Where("user_id = ?", userID).
		Updates(map[string]any{"status": status, "updated_at": now}).Error)
}

// UpdateSessionActivity refreshes last_active_at and client metadata.
func (s *GormStore) UpdateSessionActivity(ctx context.Context, id uint64, ip, userAgent string, now time.Time) error {
	updates := map[string]any{"last_active_at": now, "updated_at": now}
	if ip != "" {
		updates["ip"] = ip
	}
	if userAgent != "" {
		updates["user_agent"] = userAgent
	}
	return translate(s.db.WithContext(ctx).Model(&Session{}).Where("id = ?", id).Updates(updates).Error)
}

// maxActiveSessionsPerUser caps one user's active session read so a runaway
// device_id generator can never force an unbounded scan/list (BIZ-010).
const maxActiveSessionsPerUser = 200

// ListActiveSessions lists active, unexpired sessions newest first (capped).
func (s *GormStore) ListActiveSessions(ctx context.Context, userID uint64, now time.Time) ([]Session, error) {
	var sessions []Session
	err := s.db.WithContext(ctx).
		Where("user_id = ? AND status = ? AND expires_at > ?", userID, SessionStatusActive, now).
		Order("last_active_at DESC").Limit(maxActiveSessionsPerUser).Find(&sessions).Error
	return sessions, translate(err)
}

// SessionByID loads one session row.
func (s *GormStore) SessionByID(ctx context.Context, id uint64) (*Session, error) {
	var sess Session
	if err := s.db.WithContext(ctx).Where("id = ?", id).First(&sess).Error; err != nil {
		return nil, translate(err)
	}
	return &sess, nil
}

// ListPendingAccounts returns stale pending accounts for the cleanup job.
func (s *GormStore) ListPendingAccounts(ctx context.Context, createdBefore time.Time, limit int) ([]Account, error) {
	var accounts []Account
	err := s.db.WithContext(ctx).
		Where("status = ? AND created_at < ?", AccountStatusPending, createdBefore).
		Order("id").Limit(limit).Find(&accounts).Error
	return accounts, translate(err)
}

// DeleteAccounts removes rows by primary key.
func (s *GormStore) DeleteAccounts(ctx context.Context, ids []uint64) error {
	if len(ids) == 0 {
		return nil
	}
	return translate(s.db.WithContext(ctx).Where("id IN ?", ids).Delete(&Account{}).Error)
}

// CleanupSessions deletes expired rows and terminal (logout/revoked) rows in
// bounded batches; both statements are index-friendly.
func (s *GormStore) CleanupSessions(ctx context.Context, now time.Time, limit int) (int64, error) {
	if limit <= 0 {
		return 0, nil
	}
	db := s.db.WithContext(ctx)
	res := db.Exec("DELETE FROM auth_session WHERE expires_at <= ? ORDER BY expires_at LIMIT ?", now, limit)
	if res.Error != nil {
		return 0, translate(res.Error)
	}
	total := res.RowsAffected
	rest := limit - int(total)
	if rest <= 0 {
		return total, nil
	}
	res = db.Exec(
		"DELETE FROM auth_session WHERE status <> ? AND expires_at > ? ORDER BY status, expires_at LIMIT ?",
		SessionStatusActive, now, rest,
	)
	if res.Error != nil {
		return total, translate(res.Error)
	}
	return total + res.RowsAffected, nil
}

func scopeDevice(deviceID string) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		if deviceID == "" {
			return db
		}
		return db.Where("device_id = ?", deviceID)
	}
}

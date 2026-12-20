package model

import (
	"context"
	"time"

	"gorm.io/gorm"

	"fim/pkg/outbox"
)

// ActivateAccountWithEvent flips a pending account to active and enqueues its
// outbox event in one transaction so user.register is never lost.
func (s *GormStore) ActivateAccountWithEvent(ctx context.Context, id uint64, now time.Time, ev outbox.Event) error {
	return translate(s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&Account{}).
			Where("id = ? AND status = ?", id, AccountStatusPending).
			Updates(map[string]any{"status": AccountStatusActive, "updated_at": now})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return nil
		}
		ev.Topic = "im.event.user"
		return outbox.Enqueue(tx, ev)
	}))
}

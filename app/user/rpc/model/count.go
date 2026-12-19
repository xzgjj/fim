package model

import (
	"context"
)

// Counter is the optional aggregate port used by admin statistics.
type Counter interface {
	CountUsers(ctx context.Context) (int64, error)
}

// CountUsers returns the number of non-deleted profiles.
func (s *GormStore) CountUsers(ctx context.Context) (int64, error) {
	var n int64
	if err := s.db.WithContext(ctx).Model(&User{}).Count(&n).Error; err != nil {
		return 0, err
	}
	return n, nil
}

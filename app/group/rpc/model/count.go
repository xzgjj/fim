package model

import "context"

// Counter is the optional aggregate port used by admin statistics.
type Counter interface {
	CountGroups(ctx context.Context) (int64, error)
}

// CountGroups returns the number of non-deleted groups.
func (s *GormStore) CountGroups(ctx context.Context) (int64, error) {
	var n int64
	if err := s.db.WithContext(ctx).Model(&GroupInfo{}).Count(&n).Error; err != nil {
		return 0, err
	}
	return n, nil
}

package model

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"fim/pkg/dbtx"
	"fim/pkg/outbox"
	"fim/pkg/search"
)

// Friend request status values (spec3-1 §1.1). Transitions are one-way:
// pending -> accepted/rejected/canceled/expired.
const (
	ReqPending  int8 = 0
	ReqAccepted int8 = 1
	ReqRejected int8 = 2
	ReqCanceled int8 = 3
	ReqExpired  int8 = 4
)

// FriendRequest maps fim_user.friend_request.
type FriendRequest struct {
	ID         uint64 `gorm:"primaryKey;column:id"`
	FromUserID uint64 `gorm:"column:from_user_id;not null;index:idx_from_status,priority:1"`
	ToUserID   uint64 `gorm:"column:to_user_id;not null;index:idx_to_status,priority:1"`
	Message    string `gorm:"column:message;type:varchar(255);not null;default:''"`
	Status     int8   `gorm:"column:status;not null;index:idx_to_status,priority:2;index:idx_from_status,priority:2"`
	// ActiveKey is "<from>:<to>" only while status is pending and NULL afterwards,
	// so the unique index allows at most one pending request per direction but
	// keeps arbitrary history rows.
	ActiveKey *string    `gorm:"column:active_key;type:varchar(64);uniqueIndex:uk_pending"`
	CreatedAt time.Time  `gorm:"column:created_at;type:datetime(3);not null"`
	HandledAt *time.Time `gorm:"column:handled_at;type:datetime(3)"`
}

// TableName pins the physical table name.
func (FriendRequest) TableName() string { return "friend_request" }

// UserFriend maps one direction of a friendship (bilateral = two rows).
type UserFriend struct {
	ID        uint64    `gorm:"primaryKey;column:id"`
	UserID    uint64    `gorm:"column:user_id;not null;uniqueIndex:uk_user_friend,priority:1"`
	FriendID  uint64    `gorm:"column:friend_id;not null;uniqueIndex:uk_user_friend,priority:2"`
	Alias     string    `gorm:"column:alias;type:varchar(64);not null;default:''"`
	CreatedAt time.Time `gorm:"column:created_at;type:datetime(3);not null"`
}

// TableName pins the physical table name.
func (UserFriend) TableName() string { return "user_friend" }

// UserBlock maps a blocklist entry.
type UserBlock struct {
	ID            uint64    `gorm:"primaryKey;column:id"`
	UserID        uint64    `gorm:"column:user_id;not null;uniqueIndex:uk_user_blocked,priority:1"`
	BlockedUserID uint64    `gorm:"column:blocked_user_id;not null;uniqueIndex:uk_user_blocked,priority:2"`
	CreatedAt     time.Time `gorm:"column:created_at;type:datetime(3);not null"`
}

// TableName pins the physical table name.
func (UserBlock) TableName() string { return "user_block" }

// FriendView is a friend row joined with the friend's public profile.
type FriendView struct {
	UserID       uint64
	Account      string
	Nickname     string
	AvatarFileID uint64
	Signature    string
	Alias        string
	CreatedAt    time.Time
	BlockedByMe  bool
}

// RequestView is a request row joined with both users' brief profiles.
type RequestView struct {
	FriendRequest
	FromNickname string
	FromAccount  string
	ToNickname   string
	ToAccount    string
}

// SocialStore is the persistence port for relationships (spec3-1).
// Transaction binds tx to the callback so state changes and outbox rows commit
// atomically.
type SocialStore interface {
	Transaction(ctx context.Context, fn func(tx SocialStore) error) error
	EnqueueOutbox(ctx context.Context, ev outbox.Event) error

	GetUsers(ctx context.Context, ids []uint64) ([]User, error)
	SearchUsers(ctx context.Context, meID uint64, keyword string, limit int) ([]User, error)
	PendingRequest(ctx context.Context, from, to uint64) (*FriendRequest, error)
	CreateFriendRequest(ctx context.Context, req *FriendRequest) error
	LockRequest(ctx context.Context, id uint64) (*FriendRequest, error)
	UpdateRequestStatus(ctx context.Context, id uint64, status int8, handledAt time.Time) error
	InsertFriendPair(ctx context.Context, a, b uint64, now time.Time) error
	IsFriend(ctx context.Context, a, b uint64) (bool, error)
	ListFriends(ctx context.Context, uid uint64, offset, limit int) ([]FriendView, error)
	ListFriendIDs(ctx context.Context, uid uint64) ([]int64, error)
	DeleteFriendPair(ctx context.Context, a, b uint64) error
	HasBlockEither(ctx context.Context, a, b uint64) (bool, error)
	BlockedTargets(ctx context.Context, a uint64, targets []uint64) ([]uint64, error)
	CreateBlock(ctx context.Context, uid, target uint64, now time.Time) (bool, error)
	DeleteBlock(ctx context.Context, uid, target uint64) (bool, error)
	ListRequests(ctx context.Context, uid uint64, incoming bool, status *int8, offset, limit int) ([]RequestView, error)
	ExpireRequests(ctx context.Context, before time.Time) (int64, error)
	SetStatus(ctx context.Context, uid uint64, status int8, now time.Time) error
	ListUsers(ctx context.Context, keyword string, status *int8, offset, limit int) ([]User, int64, error)
}

// GormSocialStore implements SocialStore on MySQL via GORM. A transaction-bound
// copy shares the same db handle wrapped in a gorm transaction.
type GormSocialStore struct {
	db *gorm.DB
}

// NewGormSocialStore wraps db.
func NewGormSocialStore(db *gorm.DB) *GormSocialStore { return &GormSocialStore{db: db} }

// Transaction runs fn inside one database transaction.
func (s *GormSocialStore) Transaction(ctx context.Context, fn func(tx SocialStore) error) error {
	return translate(dbtx.Retry(ctx, dbtx.DefaultAttempts, func() error {
		return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			return fn(&GormSocialStore{db: tx})
		})
	}))
}

// EnqueueOutbox inserts an outbox row in the current transaction.
func (s *GormSocialStore) EnqueueOutbox(ctx context.Context, ev outbox.Event) error {
	return outbox.Enqueue(s.db.WithContext(ctx), ev)
}

// GetUsers loads profiles by ids (missing/deleted ids are omitted).
func (s *GormSocialStore) GetUsers(ctx context.Context, ids []uint64) ([]User, error) {
	if len(ids) == 0 {
		return []User{}, nil
	}
	var users []User
	err := s.db.WithContext(ctx).Where("id IN ?", ids).Find(&users).Error
	return users, translate(err)
}

// SearchUsers matches account exact, then account/nickname substring; excluded
// are self, banned, deleted and users with any block relation to meID.
// 精确账号走唯一索引单独查询；其余关键词按 ngram 全文索引（至少两个字母/数字）
// 或前缀索引收敛，再由 LIKE 做包含过滤，避免 account/nickname 全表模糊扫描。
func (s *GormSocialStore) SearchUsers(ctx context.Context, meID uint64, keyword string, limit int) ([]User, error) {
	if limit <= 0 {
		return []User{}, nil
	}
	const base = `
FROM user u
WHERE u.status = 0 AND u.deleted_at IS NULL AND u.id <> ?
  AND NOT EXISTS (SELECT 1 FROM user_block b WHERE (b.user_id = ? AND b.blocked_user_id = u.id) OR (b.user_id = u.id AND b.blocked_user_id = ?))`
	var exact []User
	err := s.db.WithContext(ctx).Raw("SELECT u.*"+base+" AND u.account = ? LIMIT 1",
		meID, meID, meID, keyword).Scan(&exact).Error
	if err != nil {
		return nil, translate(err)
	}
	remaining := limit - len(exact)
	if remaining <= 0 {
		return exact, nil
	}
	term := search.Parse(keyword)
	var extra []User
	if term.FullText {
		err = s.db.WithContext(ctx).Raw("SELECT u.*"+base+`
  AND u.account <> ?
  AND MATCH(u.account, u.nickname) AGAINST(? IN NATURAL LANGUAGE MODE)
  AND (u.account LIKE ? OR u.nickname LIKE ?)
ORDER BY CASE WHEN u.account LIKE ? THEN 1 WHEN u.nickname LIKE ? THEN 2 ELSE 3 END,
         u.id DESC
LIMIT ?`, meID, meID, meID, keyword, term.Keyword, term.Pattern, term.Pattern, term.Prefix, term.Pattern, remaining).Scan(&extra).Error
	} else {
		err = s.db.WithContext(ctx).Raw("SELECT u.*"+base+`
  AND u.account <> ?
  AND (u.account LIKE ? OR u.nickname LIKE ?)
ORDER BY CASE WHEN u.account LIKE ? THEN 1 WHEN u.nickname LIKE ? THEN 2 ELSE 3 END,
         u.id DESC
LIMIT ?`, meID, meID, meID, keyword, term.Prefix, term.Prefix, term.Prefix, term.Prefix, remaining).Scan(&extra).Error
	}
	if err != nil {
		return nil, translate(err)
	}
	return append(exact, extra...), nil
}

// PendingRequest returns the latest pending request from -> to, or nil.
func (s *GormSocialStore) PendingRequest(ctx context.Context, from, to uint64) (*FriendRequest, error) {
	var req FriendRequest
	err := s.db.WithContext(ctx).Where("from_user_id = ? AND to_user_id = ? AND status = ?", from, to, ReqPending).
		Order("id DESC").First(&req).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, translate(err)
	}
	return &req, nil
}

// CreateFriendRequest inserts a request row.
func (s *GormSocialStore) CreateFriendRequest(ctx context.Context, req *FriendRequest) error {
	return translate(s.db.WithContext(ctx).Create(req).Error)
}

// LockRequest loads a request with SELECT ... FOR UPDATE.
func (s *GormSocialStore) LockRequest(ctx context.Context, id uint64) (*FriendRequest, error) {
	var req FriendRequest
	err := s.db.WithContext(ctx).Raw("SELECT * FROM friend_request WHERE id = ? FOR UPDATE", id).Scan(&req).Error
	if err != nil {
		return nil, translate(err)
	}
	if req.ID == 0 {
		return nil, ErrNotFound
	}
	return &req, nil
}

// UpdateRequestStatus moves a request to a terminal status.
func (s *GormSocialStore) UpdateRequestStatus(ctx context.Context, id uint64, status int8, handledAt time.Time) error {
	return translate(s.db.WithContext(ctx).Model(&FriendRequest{}).Where("id = ?", id).
		Updates(map[string]any{"status": status, "handled_at": handledAt, "active_key": nil}).Error)
}

// InsertFriendPair writes both directions atomically, keeping existing rows.
// Rows are emitted in ascending (user_id, friend_id) order so concurrent
// accepts between the same two users acquire unique-index locks consistently
// and cannot deadlock on opposite write order.
func (s *GormSocialStore) InsertFriendPair(ctx context.Context, a, b uint64, now time.Time) error {
	first, second := a, b
	if first > second {
		first, second = second, first
	}
	err := dbtx.Retry(ctx, dbtx.DefaultAttempts, func() error {
		return s.db.WithContext(ctx).Exec(
			`INSERT INTO user_friend (user_id, friend_id, alias, created_at)
VALUES (?, ?, '', ?), (?, ?, '', ?) ON DUPLICATE KEY UPDATE user_id = user_id`,
			first, second, now, second, first, now).Error
	})
	return translate(err)
}

// IsFriend reports whether both (or at least one) direction rows exist. A
// healthy pair always has both; checking one direction is sufficient.
func (s *GormSocialStore) IsFriend(ctx context.Context, a, b uint64) (bool, error) {
	var n int64
	err := s.db.WithContext(ctx).Model(&UserFriend{}).Where("user_id = ? AND friend_id = ?", a, b).Count(&n).Error
	return n > 0, translate(err)
}

// ListFriends returns active friends with profile fields; banned/deleted users
// are filtered out (R-03). BlockedByMe tells the client which friends the
// caller currently blocks so the blacklist survives a page reload.
func (s *GormSocialStore) ListFriends(ctx context.Context, uid uint64, offset, limit int) ([]FriendView, error) {
	var out []FriendView
	err := s.db.WithContext(ctx).Raw(`
SELECT uf.friend_id AS user_id, u.account, u.nickname, u.avatar_file_id, u.signature, uf.alias, uf.created_at,
       EXISTS(SELECT 1 FROM user_block b WHERE b.user_id = ? AND b.blocked_user_id = uf.friend_id) AS blocked_by_me
FROM user_friend uf JOIN user u ON u.id = uf.friend_id
WHERE uf.user_id = ? AND u.status = 0 AND u.deleted_at IS NULL
ORDER BY uf.created_at DESC, uf.id DESC LIMIT ? OFFSET ?`, uid, uid, limit, offset).Scan(&out).Error
	return out, translate(err)
}

// ListFriendIDs returns accepted friend ids whose profiles are active.
func (s *GormSocialStore) ListFriendIDs(ctx context.Context, uid uint64) ([]int64, error) {
	var ids []int64
	err := s.db.WithContext(ctx).Raw(`
SELECT uf.friend_id FROM user_friend uf JOIN user u ON u.id = uf.friend_id
WHERE uf.user_id = ? AND u.status = 0 AND u.deleted_at IS NULL ORDER BY uf.friend_id`, uid).Scan(&ids).Error
	return ids, translate(err)
}

// DeleteFriendPair removes both directions (idempotent).
func (s *GormSocialStore) DeleteFriendPair(ctx context.Context, a, b uint64) error {
	err := dbtx.Retry(ctx, dbtx.DefaultAttempts, func() error {
		return s.db.WithContext(ctx).Where(
			"(user_id = ? AND friend_id = ?) OR (user_id = ? AND friend_id = ?)", a, b, b, a,
		).Delete(&UserFriend{}).Error
	})
	return translate(err)
}

// HasBlockEither reports whether either user blocks the other.
func (s *GormSocialStore) HasBlockEither(ctx context.Context, a, b uint64) (bool, error) {
	var n int64
	err := s.db.WithContext(ctx).Model(&UserBlock{}).Where(
		"(user_id = ? AND blocked_user_id = ?) OR (user_id = ? AND blocked_user_id = ?)", a, b, b, a,
	).Count(&n).Error
	return n > 0, translate(err)
}

// BlockedTargets returns the subset of targets with a block in either direction
// against a in one query. Empty input returns nil without touching the DB.
func (s *GormSocialStore) BlockedTargets(ctx context.Context, a uint64, targets []uint64) ([]uint64, error) {
	if len(targets) == 0 {
		return nil, nil
	}
	var rows []uint64
	err := s.db.WithContext(ctx).Model(&UserBlock{}).
		Where("(user_id = ? AND blocked_user_id IN ?) OR (blocked_user_id = ? AND user_id IN ?)",
			a, targets, a, targets).
		Pluck("CASE WHEN user_id = ? THEN blocked_user_id ELSE user_id END", &rows).
		Error
	if err != nil {
		return nil, translate(err)
	}
	return rows, nil
}

// CreateBlock inserts a block row; returns true when a new row was written.
func (s *GormSocialStore) CreateBlock(ctx context.Context, uid, target uint64, now time.Time) (bool, error) {
	res := s.db.WithContext(ctx).Exec(
		"INSERT IGNORE INTO user_block (user_id, blocked_user_id, created_at) VALUES (?, ?, ?)",
		uid, target, now)
	return res.RowsAffected > 0, translate(res.Error)
}

// DeleteBlock removes a block row; returns true when a row existed.
func (s *GormSocialStore) DeleteBlock(ctx context.Context, uid, target uint64) (bool, error) {
	res := s.db.WithContext(ctx).Where("user_id = ? AND blocked_user_id = ?", uid, target).Delete(&UserBlock{})
	return res.RowsAffected > 0, translate(res.Error)
}

// ListRequests lists sent or received requests with profile summaries.
func (s *GormSocialStore) ListRequests(ctx context.Context, uid uint64, incoming bool, status *int8, offset, limit int) ([]RequestView, error) {
	column := "fr.from_user_id"
	if incoming {
		column = "fr.to_user_id"
	}
	q := s.db.WithContext(ctx).Table("friend_request fr").
		Select(`fr.id, fr.from_user_id, fr.to_user_id, fr.message, fr.status, fr.created_at, fr.handled_at,
fu.nickname AS from_nickname, fu.account AS from_account, tu.nickname AS to_nickname, tu.account AS to_account`).
		Joins("JOIN user fu ON fu.id = fr.from_user_id").
		Joins("LEFT JOIN user tu ON tu.id = fr.to_user_id").
		Where(column+" = ?", uid)
	if status != nil {
		q = q.Where("fr.status = ?", *status)
	}
	var out []RequestView
	err := q.Order("fr.created_at DESC, fr.id DESC").Limit(limit).Offset(offset).Scan(&out).Error
	return out, translate(err)
}

// ExpireRequests marks pending requests older than before as expired.
func (s *GormSocialStore) ExpireRequests(ctx context.Context, before time.Time) (int64, error) {
	res := s.db.WithContext(ctx).Model(&FriendRequest{}).
		Where("status = ? AND created_at < ?", ReqPending, before).
		Updates(map[string]any{"status": ReqExpired, "handled_at": before, "active_key": nil})
	return res.RowsAffected, translate(res.Error)
}

// SetStatus updates user.status (ban sync / admin unban).
func (s *GormSocialStore) SetStatus(ctx context.Context, uid uint64, status int8, now time.Time) error {
	res := s.db.WithContext(ctx).Model(&User{}).Where("id = ?", uid).Updates(map[string]any{"status": status, "updated_at": now})
	if res.Error != nil {
		return translate(res.Error)
	}
	if res.RowsAffected == 0 {
		var n int64
		if err := s.db.WithContext(ctx).Model(&User{}).Where("id = ?", uid).Count(&n).Error; err != nil {
			return translate(err)
		}
		if n == 0 {
			return ErrNotFound
		}
	}
	return nil
}

// ListUsers lists profiles for admin filtering with total count.
func (s *GormSocialStore) ListUsers(ctx context.Context, keyword string, status *int8, offset, limit int) ([]User, int64, error) {
	q := s.db.WithContext(ctx).Model(&User{})
	if keyword != "" {
		term := search.Parse(keyword)
		if term.FullText {
			q = q.Where("MATCH(account, nickname) AGAINST(? IN NATURAL LANGUAGE MODE) AND (account LIKE ? OR nickname LIKE ?)",
				term.Keyword, term.Pattern, term.Pattern)
		} else {
			q = q.Where("(account LIKE ? OR nickname LIKE ?)", term.Prefix, term.Prefix)
		}
	}
	if status != nil {
		q = q.Where("status = ?", *status)
	}
	var total int64
	if err := q.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, translate(err)
	}
	var users []User
	if err := q.Session(&gorm.Session{}).Order("id DESC").Limit(limit).Offset(offset).Find(&users).Error; err != nil {
		return nil, 0, translate(err)
	}
	return users, total, nil
}

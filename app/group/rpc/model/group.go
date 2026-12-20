// Package model defines the group domain entities and database port (spec3-2).
package model

import (
	"context"
	"errors"
	"sort"
	"time"

	mysqldriver "github.com/go-sql-driver/mysql"
	"gorm.io/gorm"

	"fim/pkg/dbtx"
	"fim/pkg/outbox"
	"fim/pkg/search"
)

// Group and membership state constants.
const (
	GroupActive    int8 = 0
	GroupDisbanded int8 = 1
	GroupBanned    int8 = 2

	RoleOwner int8 = 1
	RoleAdmin int8 = 2
	RoleUser  int8 = 3

	MemberActive int8 = 0
	MemberLeft   int8 = 1
	MemberKicked int8 = 2

	JoinPending  int8 = 0
	JoinAccepted int8 = 1
	JoinRejected int8 = 2
)

// ErrNotFound is returned when a row does not exist.
var ErrNotFound = errors.New("group: not found")

// ErrDuplicate is returned for unique-key conflicts.
var ErrDuplicate = errors.New("group: duplicate key")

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

// GroupInfo maps fim_group.group_info.
type GroupInfo struct {
	ID             uint64    `gorm:"primaryKey;column:id"`
	GroupNo        string    `gorm:"column:group_no;size:16;uniqueIndex:uk_group_no;index:ft_name_no,class:FULLTEXT,option:WITH PARSER ngram,priority:2"`
	ConversationID uint64    `gorm:"column:conversation_id;index:idx_conversation"`
	Name           string    `gorm:"column:name;size:64;index:idx_name;index:ft_name_no,class:FULLTEXT,option:WITH PARSER ngram,priority:1"`
	AvatarFileID   uint64    `gorm:"column:avatar_file_id"`
	OwnerID        uint64    `gorm:"column:owner_id;index:idx_owner"`
	MemberCount    int32     `gorm:"column:member_count"`
	MaxMember      int32     `gorm:"column:max_member"`
	MuteAll        int8      `gorm:"column:mute_all"`
	Status         int8      `gorm:"column:status;index:idx_status"`
	BanReason      string    `gorm:"column:ban_reason;size:255"`
	CreatedAt      time.Time `gorm:"column:created_at;type:datetime(3)"`
	UpdatedAt      time.Time `gorm:"column:updated_at;type:datetime(3)"`
}

// TableName pins the physical table name.
func (GroupInfo) TableName() string { return "group_info" }

// GroupMember maps fim_group.group_member.
type GroupMember struct {
	ID            uint64     `gorm:"primaryKey;column:id"`
	GroupID       uint64     `gorm:"column:group_id;uniqueIndex:uk_group_user"`
	UserID        uint64     `gorm:"column:user_id;uniqueIndex:uk_group_user"`
	Role          int8       `gorm:"column:role"`
	Status        int8       `gorm:"column:status"`
	MuteUntil     *time.Time `gorm:"column:mute_until;type:datetime(3)"`
	NicknameInGrp string     `gorm:"column:nickname_in_group;size:64"`
	JoinedAt      time.Time  `gorm:"column:joined_at;type:datetime(3)"`
	UpdatedAt     time.Time  `gorm:"column:updated_at;type:datetime(3)"`
}

// TableName pins the physical table name.
func (GroupMember) TableName() string { return "group_member" }

// GroupJoinRequest maps fim_group.group_join_request.
type GroupJoinRequest struct {
	ID        uint64     `gorm:"primaryKey;column:id"`
	GroupID   uint64     `gorm:"column:group_id;index:idx_group_status,priority:1"`
	UserID    uint64     `gorm:"column:user_id;index:idx_user_status,priority:1"`
	InviterID uint64     `gorm:"column:inviter_id"`
	Message   string     `gorm:"column:message;size:255"`
	Status    int8       `gorm:"column:status;index:idx_group_status,priority:2;index:idx_user_status,priority:2"`
	ActiveKey *string    `gorm:"column:active_key;size:64;uniqueIndex:uk_pending"`
	CreatedAt time.Time  `gorm:"column:created_at;type:datetime(3)"`
	HandledAt *time.Time `gorm:"column:handled_at;type:datetime(3)"`
	HandledBy uint64     `gorm:"column:handled_by"`
}

// TableName pins the physical table name.
func (GroupJoinRequest) TableName() string { return "group_join_request" }

// JoinRequestRow joins a request with its group name.
type JoinRequestRow struct {
	GroupJoinRequest
	GroupName string
}

// GroupNotice maps fim_group.group_notice.
type GroupNotice struct {
	ID          uint64    `gorm:"primaryKey;column:id"`
	GroupID     uint64    `gorm:"column:group_id;index:idx_group_created"`
	PublisherID uint64    `gorm:"column:publisher_id"`
	Content     string    `gorm:"column:content;size:1000"`
	CreatedAt   time.Time `gorm:"column:created_at;type:datetime(3)"`
}

// TableName pins the physical table name.
func (GroupNotice) TableName() string { return "group_notice" }

// Store is the persistence port for the group service.
type Store interface {
	Transaction(ctx context.Context, fn func(tx Store) error) error
	EnqueueOutbox(ctx context.Context, ev outbox.Event) error

	InsertGroup(ctx context.Context, g *GroupInfo) error
	GetGroup(ctx context.Context, id uint64) (*GroupInfo, error)
	GetGroupsByIDs(ctx context.Context, ids []uint64) ([]GroupInfo, error)
	LockGroup(ctx context.Context, id uint64) (*GroupInfo, error)
	UpdateGroup(ctx context.Context, id uint64, fields map[string]any, now time.Time) error
	SetGroupStatus(ctx context.Context, id uint64, status int8, reason string, now time.Time) error
	SearchGroups(ctx context.Context, keyword string, limit int) ([]GroupInfo, error)
	ListMyCreated(ctx context.Context, uid uint64, offset, limit int) ([]GroupInfo, error)
	ListMyJoined(ctx context.Context, uid uint64, offset, limit int) ([]GroupInfo, error)
	ListAdminGroups(ctx context.Context, keyword string, status *int8, offset, limit int) ([]GroupInfo, int64, error)

	InsertMember(ctx context.Context, m *GroupMember) error
	GetMember(ctx context.Context, groupID, userID uint64) (*GroupMember, error)
	// MembersForViewer returns the viewer's member rows for the given groups in
	// one IN query (list/search batch, eliminates per-row GetMember N+1).
	MembersForViewer(ctx context.Context, viewerID uint64, groupIDs []uint64) (map[uint64]*GroupMember, error)
	LockMember(ctx context.Context, groupID, userID uint64) (*GroupMember, error)
	LockMembers(ctx context.Context, groupID uint64, userIDs []uint64) (map[uint64]*GroupMember, error)
	UpdateMember(ctx context.Context, groupID, userID uint64, fields map[string]any) error
	ListActiveMembers(ctx context.Context, groupID uint64) ([]GroupMember, error)
	ListActiveMembersPage(ctx context.Context, groupID uint64, offset, limit int) ([]GroupMember, error)
	ListManagerIDs(ctx context.Context, groupID uint64) ([]int64, error)
	ListMemberIDs(ctx context.Context, groupID uint64) ([]int64, error)

	PendingJoinRequest(ctx context.Context, groupID, userID uint64) (*GroupJoinRequest, error)
	CreateJoinRequest(ctx context.Context, r *GroupJoinRequest) error
	LockJoinRequest(ctx context.Context, id uint64) (*GroupJoinRequest, error)
	UpdateJoinRequest(ctx context.Context, id uint64, status int8, handledBy uint64, now time.Time) error
	ListJoinRequestsReceived(ctx context.Context, managerID uint64, status *int8, offset, limit int) ([]JoinRequestRow, error)
	ListJoinRequestsSent(ctx context.Context, userID uint64, status *int8, offset, limit int) ([]JoinRequestRow, error)

	InsertNotice(ctx context.Context, n *GroupNotice) error
	CountNotices(ctx context.Context, groupID uint64) (int64, error)
	GetNotice(ctx context.Context, groupID, noticeID uint64) (*GroupNotice, error)
	UpdateNotice(ctx context.Context, groupID, noticeID uint64, content string) error
	DeleteNotice(ctx context.Context, groupID, noticeID uint64) error
	ListNotices(ctx context.Context, groupID uint64, offset, limit int) ([]GroupNotice, error)
}

// GormStore implements Store on MySQL.
type GormStore struct {
	db *gorm.DB
}

// NewGormStore wraps db.
func NewGormStore(db *gorm.DB) *GormStore { return &GormStore{db: db} }

// Transaction runs fn inside one database transaction.
func (s *GormStore) Transaction(ctx context.Context, fn func(tx Store) error) error {
	return translate(dbtx.Retry(ctx, dbtx.DefaultAttempts, func() error {
		return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			return fn(&GormStore{db: tx})
		})
	}))
}

// EnqueueOutbox inserts an outbox row in the current transaction.
func (s *GormStore) EnqueueOutbox(ctx context.Context, ev outbox.Event) error {
	return outbox.Enqueue(s.db.WithContext(ctx), ev)
}

// InsertGroup inserts a group row.
func (s *GormStore) InsertGroup(ctx context.Context, g *GroupInfo) error {
	return translate(s.db.WithContext(ctx).Create(g).Error)
}

// GetGroup loads a group by id.
func (s *GormStore) GetGroup(ctx context.Context, id uint64) (*GroupInfo, error) {
	var g GroupInfo
	if err := s.db.WithContext(ctx).First(&g, "id = ?", id).Error; err != nil {
		return nil, translate(err)
	}
	return &g, nil
}

// LockGroup loads a group row with FOR UPDATE.
func (s *GormStore) LockGroup(ctx context.Context, id uint64) (*GroupInfo, error) {
	var g GroupInfo
	if err := s.db.WithContext(ctx).Raw("SELECT * FROM group_info WHERE id = ? FOR UPDATE", id).Scan(&g).Error; err != nil {
		return nil, translate(err)
	}
	if g.ID == 0 {
		return nil, ErrNotFound
	}
	return &g, nil
}

// UpdateGroup updates whitelisted group_info fields.
func (s *GormStore) UpdateGroup(ctx context.Context, id uint64, fields map[string]any, now time.Time) error {
	fields["updated_at"] = now
	return translate(s.db.WithContext(ctx).Model(&GroupInfo{}).Where("id = ?", id).Updates(fields).Error)
}

// SetGroupStatus sets status/ban_reason/updated_at.
func (s *GormStore) SetGroupStatus(ctx context.Context, id uint64, status int8, reason string, now time.Time) error {
	return translate(s.db.WithContext(ctx).Model(&GroupInfo{}).Where("id = ?", id).
		Updates(map[string]any{"status": status, "ban_reason": reason, "updated_at": now}).Error)
}

// SearchGroups matches active groups: exact group_no (unique index) first, then
// name prefix/substring via ngram full-text index or prefix index.
func (s *GormStore) SearchGroups(ctx context.Context, keyword string, limit int) ([]GroupInfo, error) {
	if limit <= 0 {
		return []GroupInfo{}, nil
	}
	var exact []GroupInfo
	err := s.db.WithContext(ctx).Raw(
		"SELECT * FROM group_info WHERE status = 0 AND group_no = ? LIMIT 1", keyword).Scan(&exact).Error
	if err != nil {
		return nil, translate(err)
	}
	remaining := limit - len(exact)
	if remaining <= 0 {
		return exact, nil
	}
	term := search.Parse(keyword)
	var extra []GroupInfo
	if term.FullText {
		// 复合全文索引 (name, group_no) 负责召回，name LIKE 负责精确包含过滤。
		err = s.db.WithContext(ctx).Raw(`
SELECT * FROM group_info
WHERE status = 0 AND group_no <> ?
  AND MATCH(name, group_no) AGAINST(? IN NATURAL LANGUAGE MODE)
  AND name LIKE ?
ORDER BY CASE WHEN name LIKE ? THEN 1 ELSE 2 END, id DESC
LIMIT ?`, keyword, term.Keyword, term.Pattern, term.Prefix, remaining).Scan(&extra).Error
	} else {
		err = s.db.WithContext(ctx).Raw(`
SELECT * FROM group_info
WHERE status = 0 AND group_no <> ? AND name LIKE ?
ORDER BY CASE WHEN name LIKE ? THEN 1 ELSE 2 END, id DESC
LIMIT ?`, keyword, term.Prefix, term.Prefix, remaining).Scan(&extra).Error
	}
	if err != nil {
		return nil, translate(err)
	}
	return append(exact, extra...), nil
}

// ListMyCreated lists groups owned by uid, newest first.
func (s *GormStore) ListMyCreated(ctx context.Context, uid uint64, offset, limit int) ([]GroupInfo, error) {
	var groups []GroupInfo
	err := s.db.WithContext(ctx).Where("owner_id = ?", uid).Order("created_at DESC, id DESC").
		Limit(limit).Offset(offset).Find(&groups).Error
	return groups, translate(err)
}

// ListMyJoined lists active memberships in active groups not owned by uid, newest join first.
// Banned (status=2) and disbanded groups stay hidden, matching SearchGroups (review P2-10).
func (s *GormStore) ListMyJoined(ctx context.Context, uid uint64, offset, limit int) ([]GroupInfo, error) {
	var groups []GroupInfo
	err := s.db.WithContext(ctx).Raw(`
SELECT g.* FROM group_member gm JOIN group_info g ON g.id = gm.group_id
WHERE gm.user_id = ? AND gm.status = 0 AND g.owner_id <> ? AND g.status = 0
ORDER BY gm.joined_at DESC, g.id DESC LIMIT ? OFFSET ?`, uid, uid, limit, offset).Scan(&groups).Error
	return groups, translate(err)
}

// ListAdminGroups lists groups with keyword/status filters and total count.
func (s *GormStore) ListAdminGroups(ctx context.Context, keyword string, status *int8, offset, limit int) ([]GroupInfo, int64, error) {
	base := func() *gorm.DB {
		q := s.db.WithContext(ctx).Model(&GroupInfo{})
		if keyword != "" {
			term := search.Parse(keyword)
			if term.FullText {
				q = q.Where("MATCH(name, group_no) AGAINST(? IN NATURAL LANGUAGE MODE) AND (name LIKE ? OR group_no LIKE ?)",
					term.Keyword, term.Pattern, term.Pattern)
			} else {
				q = q.Where("(name LIKE ? OR group_no LIKE ?)", term.Prefix, term.Prefix)
			}
		}
		if status != nil {
			q = q.Where("status = ?", *status)
		}
		return q
	}
	var total int64
	if err := base().Count(&total).Error; err != nil {
		return nil, 0, translate(err)
	}
	var groups []GroupInfo
	if err := base().Order("id DESC").Limit(limit).Offset(offset).Find(&groups).Error; err != nil {
		return nil, 0, translate(err)
	}
	return groups, total, nil
}

// InsertMember inserts a member row.
func (s *GormStore) InsertMember(ctx context.Context, m *GroupMember) error {
	return translate(s.db.WithContext(ctx).Create(m).Error)
}

// GetMember loads a member row (any status).
func (s *GormStore) GetMember(ctx context.Context, groupID, userID uint64) (*GroupMember, error) {
	var m GroupMember
	if err := s.db.WithContext(ctx).Where("group_id = ? AND user_id = ?", groupID, userID).First(&m).Error; err != nil {
		return nil, translate(err)
	}
	return &m, nil
}

// MembersForViewer batch-loads the viewer's active member rows for groupIDs.
func (s *GormStore) MembersForViewer(ctx context.Context, viewerID uint64, groupIDs []uint64) (map[uint64]*GroupMember, error) {
	out := make(map[uint64]*GroupMember, len(groupIDs))
	if len(groupIDs) == 0 {
		return out, nil
	}
	var rows []GroupMember
	err := s.db.WithContext(ctx).
		Where("group_id IN ? AND user_id = ? AND status = ?", groupIDs, viewerID, MemberActive).
		Find(&rows).Error
	if err != nil {
		return nil, translate(err)
	}
	for i := range rows {
		out[rows[i].GroupID] = &rows[i]
	}
	return out, nil
}

// LockMember loads a member row with FOR UPDATE.
func (s *GormStore) LockMember(ctx context.Context, groupID, userID uint64) (*GroupMember, error) {
	var m GroupMember
	if err := s.db.WithContext(ctx).Raw("SELECT * FROM group_member WHERE group_id = ? AND user_id = ? FOR UPDATE", groupID, userID).
		Scan(&m).Error; err != nil {
		return nil, translate(err)
	}
	if m.ID == 0 {
		return nil, ErrNotFound
	}
	return &m, nil
}

// LockMembers loads up to 500 member rows with one FOR UPDATE query ordered by
// user_id, keeping lock acquisition order deterministic across concurrent invites.
func (s *GormStore) LockMembers(ctx context.Context, groupID uint64, userIDs []uint64) (map[uint64]*GroupMember, error) {
	out := map[uint64]*GroupMember{}
	if len(userIDs) == 0 {
		return out, nil
	}
	ids := append([]uint64(nil), userIDs...)
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	var rows []GroupMember
	if err := s.db.WithContext(ctx).Raw(
		"SELECT * FROM group_member WHERE group_id = ? AND user_id IN ? ORDER BY user_id FOR UPDATE",
		groupID, ids).Scan(&rows).Error; err != nil {
		return nil, translate(err)
	}
	for i := range rows {
		out[rows[i].UserID] = &rows[i]
	}
	return out, nil
}

// UpdateMember updates whitelisted fields of a member row.
func (s *GormStore) UpdateMember(ctx context.Context, groupID, userID uint64, fields map[string]any) error {
	return translate(s.db.WithContext(ctx).Model(&GroupMember{}).
		Where("group_id = ? AND user_id = ?", groupID, userID).Updates(fields).Error)
}

// ListActiveMembersPage returns one page of active members in display order.
func (s *GormStore) ListActiveMembersPage(ctx context.Context, groupID uint64, offset, limit int) ([]GroupMember, error) {
	var rows []GroupMember
	err := s.db.WithContext(ctx).Where("group_id = ? AND status = 0", groupID).
		Order("role ASC, joined_at ASC, id ASC").Limit(limit).Offset(offset).Find(&rows).Error
	return rows, translate(err)
}

// ListManagerIDs lists active owner/admin user ids without scanning all members.
func (s *GormStore) ListManagerIDs(ctx context.Context, groupID uint64) ([]int64, error) {
	var ids []int64
	err := s.db.WithContext(ctx).Model(&GroupMember{}).
		Where("group_id = ? AND status = 0 AND role IN ?", groupID, []int8{RoleOwner, RoleAdmin}).
		Order("id ASC").Pluck("user_id", &ids).Error
	return ids, translate(err)
}

// ListActiveMembers lists active members, owner first then admins, by join order.
func (s *GormStore) ListActiveMembers(ctx context.Context, groupID uint64) ([]GroupMember, error) {
	var rows []GroupMember
	err := s.db.WithContext(ctx).Where("group_id = ? AND status = 0", groupID).
		Order("role ASC, joined_at ASC, id ASC").Find(&rows).Error
	return rows, translate(err)
}

// ListMemberIDs returns active member ids (bounded to protect memory).
func (s *GormStore) ListMemberIDs(ctx context.Context, groupID uint64) ([]int64, error) {
	var ids []int64
	err := s.db.WithContext(ctx).Model(&GroupMember{}).Where("group_id = ? AND status = 0", groupID).
		Order("id ASC").Limit(1000).Pluck("user_id", &ids).Error
	return ids, translate(err)
}

// GetGroupsByIDs batch-loads groups by primary key.
func (s *GormStore) GetGroupsByIDs(ctx context.Context, ids []uint64) ([]GroupInfo, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var groups []GroupInfo
	err := s.db.WithContext(ctx).Where("id IN ?", ids).Find(&groups).Error
	return groups, translate(err)
}

// PendingJoinRequest returns the latest pending request for (group, user).
func (s *GormStore) PendingJoinRequest(ctx context.Context, groupID, userID uint64) (*GroupJoinRequest, error) {
	var r GroupJoinRequest
	err := s.db.WithContext(ctx).Where("group_id = ? AND user_id = ? AND status = ?", groupID, userID, JoinPending).
		Order("id DESC").First(&r).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, translate(err)
	}
	return &r, nil
}

// CreateJoinRequest inserts a join request.
func (s *GormStore) CreateJoinRequest(ctx context.Context, r *GroupJoinRequest) error {
	return translate(s.db.WithContext(ctx).Create(r).Error)
}

// LockJoinRequest loads a request with FOR UPDATE.
func (s *GormStore) LockJoinRequest(ctx context.Context, id uint64) (*GroupJoinRequest, error) {
	var r GroupJoinRequest
	if err := s.db.WithContext(ctx).Raw("SELECT * FROM group_join_request WHERE id = ? FOR UPDATE", id).Scan(&r).Error; err != nil {
		return nil, translate(err)
	}
	if r.ID == 0 {
		return nil, ErrNotFound
	}
	return &r, nil
}

// UpdateJoinRequest moves a request to a terminal status.
func (s *GormStore) UpdateJoinRequest(ctx context.Context, id uint64, status int8, handledBy uint64, now time.Time) error {
	return translate(s.db.WithContext(ctx).Model(&GroupJoinRequest{}).Where("id = ?", id).
		Updates(map[string]any{"status": status, "handled_by": handledBy, "handled_at": now, "active_key": nil}).Error)
}

// ListJoinRequestsReceived lists pending/history requests for groups managed by managerID.
//
//nolint:dupl // Received/sent queries share the same projection and ordering.
func (s *GormStore) ListJoinRequestsReceived(ctx context.Context, managerID uint64, status *int8, offset, limit int) ([]JoinRequestRow, error) {
	q := s.db.WithContext(ctx).Table("group_join_request jr").
		Select("jr.*, g.name AS group_name").
		Joins("JOIN group_info g ON g.id = jr.group_id").
		Joins("JOIN group_member gm ON gm.group_id = jr.group_id AND gm.user_id = ? AND gm.status = 0 AND gm.role IN (1, 2)", managerID)
	if status != nil {
		q = q.Where("jr.status = ?", *status)
	}
	var rows []JoinRequestRow
	err := q.Order("jr.created_at DESC, jr.id DESC").Limit(limit).Offset(offset).Scan(&rows).Error
	return rows, translate(err)
}

// ListJoinRequestsSent lists requests created by userID.
//
//nolint:dupl // Received/sent queries share the same projection and ordering.
func (s *GormStore) ListJoinRequestsSent(ctx context.Context, userID uint64, status *int8, offset, limit int) ([]JoinRequestRow, error) {
	q := s.db.WithContext(ctx).Table("group_join_request jr").
		Select("jr.*, g.name AS group_name").
		Joins("JOIN group_info g ON g.id = jr.group_id").
		Where("jr.user_id = ?", userID)
	if status != nil {
		q = q.Where("jr.status = ?", *status)
	}
	var rows []JoinRequestRow
	err := q.Order("jr.created_at DESC, jr.id DESC").Limit(limit).Offset(offset).Scan(&rows).Error
	return rows, translate(err)
}

// InsertNotice inserts a notice.
func (s *GormStore) InsertNotice(ctx context.Context, n *GroupNotice) error {
	return translate(s.db.WithContext(ctx).Create(n).Error)
}

// CountNotices returns how many notices a group currently holds.
func (s *GormStore) CountNotices(ctx context.Context, groupID uint64) (int64, error) {
	var count int64
	err := s.db.WithContext(ctx).Model(&GroupNotice{}).Where("group_id = ?", groupID).Count(&count).Error
	return count, translate(err)
}

// GetNotice loads one notice scoped to its group.
func (s *GormStore) GetNotice(ctx context.Context, groupID, noticeID uint64) (*GroupNotice, error) {
	var n GroupNotice
	if err := s.db.WithContext(ctx).Where("id = ? AND group_id = ?", noticeID, groupID).First(&n).Error; err != nil {
		return nil, translate(err)
	}
	return &n, nil
}

// UpdateNotice replaces notice content. Existence is checked by the caller
// inside the same transaction; MySQL reports 0 affected rows for identical
// content, so RowsAffected must not be treated as a missing row here.
func (s *GormStore) UpdateNotice(ctx context.Context, groupID, noticeID uint64, content string) error {
	res := s.db.WithContext(ctx).Model(&GroupNotice{}).Where("id = ? AND group_id = ?", noticeID, groupID).
		Update("content", content)
	return translate(res.Error)
}

// DeleteNotice removes one notice; missing rows map to ErrNotFound.
func (s *GormStore) DeleteNotice(ctx context.Context, groupID, noticeID uint64) error {
	res := s.db.WithContext(ctx).Where("id = ? AND group_id = ?", noticeID, groupID).Delete(&GroupNotice{})
	if res.Error != nil {
		return translate(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// ListNotices pages notices newest first.
func (s *GormStore) ListNotices(ctx context.Context, groupID uint64, offset, limit int) ([]GroupNotice, error) {
	var rows []GroupNotice
	err := s.db.WithContext(ctx).Where("group_id = ?", groupID).
		Order("created_at DESC, id DESC").Limit(limit).Offset(offset).Find(&rows).Error
	return rows, translate(err)
}

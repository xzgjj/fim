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

// GormStore implements Store on MySQL via GORM.
type GormStore struct {
	db *gorm.DB
}

// NewGormStore wraps a gorm DB handle.
func NewGormStore(db *gorm.DB) *GormStore { return &GormStore{db: db} }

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

// ErrDuplicate is returned for unique-key conflicts.
var ErrDuplicate = errors.New("conversation: duplicate key")

// Transaction runs fn against a transaction-bound store.
func (s *GormStore) Transaction(ctx context.Context, fn func(tx Store) error) error {
	return translate(dbtx.Retry(ctx, dbtx.DefaultAttempts, func() error {
		return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			return fn(&GormStore{db: tx})
		})
	}))
}

// LockConversation selects the conversation row FOR UPDATE (seq allocation).
func (s *GormStore) LockConversation(ctx context.Context, id uint64) (*Conversation, error) {
	var c Conversation
	err := s.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ?", id).First(&c).Error
	if err != nil {
		return nil, translate(err)
	}
	return &c, nil
}

// GetConversation loads one conversation by id.
func (s *GormStore) GetConversation(ctx context.Context, id uint64) (*Conversation, error) {
	var c Conversation
	if err := s.db.WithContext(ctx).Where("id = ?", id).First(&c).Error; err != nil {
		return nil, translate(err)
	}
	return &c, nil
}

// CreateSingleConversation inserts a single-chat conversation and its two
// member rows idempotently on unique_key.
func (s *GormStore) CreateSingleConversation(ctx context.Context, conv *Conversation, members []*ConversationMember) (*Conversation, error) {
	return s.createConversationWithMembers(ctx, conv, members)
}

// CreateGroupConversation creates one conversation per group (unique_key
// "g:<groupId>") together with its active members; repeated calls return the
// existing conversation and ignore duplicate member rows.
func (s *GormStore) CreateGroupConversation(ctx context.Context, conv *Conversation, members []*ConversationMember) (*Conversation, error) {
	return s.createConversationWithMembers(ctx, conv, members)
}

func (s *GormStore) createConversationWithMembers(ctx context.Context, conv *Conversation, members []*ConversationMember) (*Conversation, error) {
	var result Conversation
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(conv).Error; err != nil {
			return err
		}
		if err := tx.Where("unique_key = ?", conv.UniqueKey).First(&result).Error; err != nil {
			return err
		}
		for _, member := range members {
			member.ConversationID = result.ID
			if member.LastMessageAt.IsZero() {
				member.LastMessageAt = result.LastMessageAt
			}
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(member).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, translate(err)
	}
	return &result, nil
}

// DisbandGroupConversation sets a group's conversation status dissolved.
func (s *GormStore) DisbandGroupConversation(ctx context.Context, groupID uint64, now time.Time) error {
	return translate(s.db.WithContext(ctx).Model(&Conversation{}).
		Where("unique_key = ?", groupKey(groupID)).
		Updates(map[string]any{"status": ConversationDissolved, "updated_at": now}).Error)
}

// UpsertMemberActive inserts or reactivates a group conversation member.
func (s *GormStore) UpsertMemberActive(ctx context.Context, convID, userID uint64, now time.Time) error {
	var m ConversationMember
	err := s.db.WithContext(ctx).Where("conversation_id = ? AND user_id = ?", convID, userID).First(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		tail := s.conversationTail(ctx, convID, now)
		return translate(s.db.WithContext(ctx).Create(&ConversationMember{
			ID: uint64(now.UnixNano()) + userID, ConversationID: convID, UserID: userID,
			Status: MemberActive, LastMessageAt: tail, JoinedAt: now, UpdatedAt: now,
		}).Error)
	}
	if err != nil {
		return translate(err)
	}
	if m.Status == MemberActive {
		return nil
	}
	tail := s.conversationTail(ctx, convID, now)
	return translate(s.db.WithContext(ctx).Model(&ConversationMember{}).Where("id = ?", m.ID).
		Updates(map[string]any{"status": MemberActive, "last_message_at": tail, "updated_at": now}).Error)
}

func (s *GormStore) conversationTail(ctx context.Context, convID uint64, fallback time.Time) time.Time {
	var tail time.Time
	err := s.db.WithContext(ctx).Model(&Conversation{}).Where("id = ?", convID).
		Pluck("last_message_at", &tail).Error
	if err != nil || tail.IsZero() {
		return fallback
	}
	return tail
}

// ListMemberIDsPage lists active member ids greater than cursor.
func (s *GormStore) ListMemberIDsPage(ctx context.Context, convID uint64, cursor uint64, limit int) ([]uint64, error) {
	var ids []uint64
	err := s.db.WithContext(ctx).Model(&ConversationMember{}).
		Where("conversation_id = ? AND status = ? AND user_id > ?", convID, MemberActive, cursor).
		Order("user_id ASC").Limit(limit).Pluck("user_id", &ids).Error
	return ids, translate(err)
}

func groupKey(groupID uint64) string {
	return "g:" + utoa(groupID)
}

func utoa(v uint64) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

// GetMember loads one member row.
func (s *GormStore) GetMember(ctx context.Context, convID, userID uint64) (*ConversationMember, error) {
	var m ConversationMember
	err := s.db.WithContext(ctx).Where("conversation_id = ? AND user_id = ?", convID, userID).First(&m).Error
	if err != nil {
		return nil, translate(err)
	}
	return &m, nil
}

// LockMember selects the member row FOR UPDATE.
func (s *GormStore) LockMember(ctx context.Context, convID, userID uint64) (*ConversationMember, error) {
	var m ConversationMember
	err := s.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("conversation_id = ? AND user_id = ?", convID, userID).First(&m).Error
	if err != nil {
		return nil, translate(err)
	}
	return &m, nil
}

// ActiveMemberIDs lists active member user ids in ascending order.
const memberFanoutQueryLimit = 200

// ActiveMemberIDs lists active member user ids in ascending order. The result
// is bounded to memberFanoutQueryLimit+1 rows (fanoutMemberIDs treats more
// than the threshold as overflow and omits inline ids), so large groups never
// load the full member list just to discard it.
func (s *GormStore) ActiveMemberIDs(ctx context.Context, convID uint64) ([]uint64, error) {
	var ids []uint64
	err := s.db.WithContext(ctx).Model(&ConversationMember{}).
		Where("conversation_id = ? AND status = ?", convID, MemberActive).
		Order("user_id ASC").Limit(memberFanoutQueryLimit+1).Pluck("user_id", &ids).Error
	return ids, translate(err)
}

// SingleChatPeers resolves the other member of each single conversation in
// one IN query, bounded by the caller's page size.
func (s *GormStore) SingleChatPeers(ctx context.Context, userID uint64, convIDs []uint64) (map[uint64]uint64, error) {
	out := make(map[uint64]uint64, len(convIDs))
	if len(convIDs) == 0 {
		return out, nil
	}
	type row struct {
		ConversationID uint64
		PeerID         uint64
	}
	var rows []row
	err := s.db.WithContext(ctx).Model(&ConversationMember{}).
		Select("conversation_id, MIN(user_id) AS peer_id").
		Where("conversation_id IN ? AND user_id <> ? AND status = ?", convIDs, userID, MemberActive).
		Group("conversation_id").Scan(&rows).Error
	if err != nil {
		return nil, translate(err)
	}
	for _, r := range rows {
		out[r.ConversationID] = r.PeerID
	}
	return out, nil
}

// UpdateReadSeq advances read_seq monotonically; it returns the effective seq
// and whether a row changed.
func (s *GormStore) UpdateReadSeq(ctx context.Context, convID, userID uint64, readSeq int64, now time.Time) (int64, bool, error) {
	m, err := s.LockMember(ctx, convID, userID)
	if err != nil {
		return 0, false, err
	}
	if m.Status != MemberActive {
		return 0, false, ErrNotFound
	}
	if readSeq <= m.ReadSeq {
		return m.ReadSeq, false, nil
	}
	res := s.db.WithContext(ctx).Model(&ConversationMember{}).
		Where("id = ? AND read_seq < ?", m.ID, readSeq).
		Updates(map[string]any{"read_seq": readSeq, "updated_at": now})
	if res.Error != nil {
		return 0, false, translate(res.Error)
	}
	return readSeq, res.RowsAffected == 1, nil
}

// UpdatePin sets pinned/pinned_at on an active member row.
func (s *GormStore) UpdatePin(ctx context.Context, convID, userID uint64, pinned bool, now time.Time) (*ConversationMember, error) {
	m, err := s.LockMember(ctx, convID, userID)
	if err != nil {
		return nil, err
	}
	if m.Status != MemberActive {
		return nil, ErrNotFound
	}
	flag := int8(0)
	var pinnedAt *time.Time
	if pinned {
		flag = 1
		pinnedAt = &now
	}
	if err := s.db.WithContext(ctx).Model(&ConversationMember{}).Where("id = ?", m.ID).
		Updates(map[string]any{"pinned": flag, "pinned_at": pinnedAt, "updated_at": now}).Error; err != nil {
		return nil, translate(err)
	}
	m.Pinned, m.PinnedAt, m.UpdatedAt = flag, pinnedAt, now
	return m, nil
}

// SetMemberStatus updates conversation_member.status.
func (s *GormStore) SetMemberStatus(ctx context.Context, convID, userID uint64, status int8, now time.Time) (*ConversationMember, error) {
	m, err := s.LockMember(ctx, convID, userID)
	if err != nil {
		return nil, err
	}
	if err := s.db.WithContext(ctx).Model(&ConversationMember{}).Where("id = ?", m.ID).
		Updates(map[string]any{"status": status, "updated_at": now}).Error; err != nil {
		return nil, translate(err)
	}
	m.Status, m.UpdatedAt = status, now
	return m, nil
}

// ReactivateSingleMembers restores locally hidden single-chat members when a
// new message arrives (spec2-1 1.1 C-11).
func (s *GormStore) ReactivateSingleMembers(ctx context.Context, convID uint64, now time.Time) error {
	return translate(s.db.WithContext(ctx).Model(&ConversationMember{}).
		Where("conversation_id = ? AND status = ?", convID, MemberLeft).
		Updates(map[string]any{"status": MemberActive, "updated_at": now}).Error)
}

// UpdateConversationTail advances last_seq / last_message_id / last_message_at
// and mirrors last_message_at onto every member row so the member list index
// (user_id, status, pinned, pinned_at, last_message_at, conversation_id)
// provides ordering without temporary filesort.
func (s *GormStore) UpdateConversationTail(ctx context.Context, id uint64, seq int64, msgID uint64, at time.Time) error {
	if err := s.db.WithContext(ctx).Model(&Conversation{}).Where("id = ?", id).
		Updates(map[string]any{
			"last_seq": seq, "last_message_id": msgID, "last_message_at": at, "updated_at": at,
		}).Error; err != nil {
		return translate(err)
	}
	// Member rows mirror last_message_at only for small conversations. Large
	// groups read the ordering column from conversation.last_message_at
	// directly, avoiding O(M) row writes per message.
	var memberCount int64
	if err := s.db.WithContext(ctx).Model(&ConversationMember{}).
		Where("conversation_id = ? AND status = ?", id, MemberActive).
		Count(&memberCount).Error; err != nil {
		return translate(err)
	}
	if memberCount > memberFanoutQueryLimit {
		return nil
	}
	return translate(s.db.WithContext(ctx).Model(&ConversationMember{}).
		Where("conversation_id = ?", id).
		Updates(map[string]any{"last_message_at": at}).Error)
}

// InsertMessage inserts a message row.
func (s *GormStore) InsertMessage(ctx context.Context, m *Message) error {
	return translate(s.db.WithContext(ctx).Create(m).Error)
}

// GetMessage loads one message.
func (s *GormStore) GetMessage(ctx context.Context, id uint64) (*Message, error) {
	var m Message
	if err := s.db.WithContext(ctx).Where("id = ?", id).First(&m).Error; err != nil {
		return nil, translate(err)
	}
	return &m, nil
}

// LockMessage selects a message row FOR UPDATE.
func (s *GormStore) LockMessage(ctx context.Context, id uint64) (*Message, error) {
	var m Message
	err := s.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ?", id).First(&m).Error
	if err != nil {
		return nil, translate(err)
	}
	return &m, nil
}

// FindByClientMsgID looks up the idempotency key
// (conversation_id, sender_id, client_msg_id).
func (s *GormStore) FindByClientMsgID(ctx context.Context, conversationID, senderID uint64, clientMsgID string) (*Message, error) {
	var m Message
	err := s.db.WithContext(ctx).Where("conversation_id = ? AND sender_id = ? AND client_msg_id = ?", conversationID, senderID, clientMsgID).First(&m).Error
	if err != nil {
		return nil, translate(err)
	}
	return &m, nil
}

// MarkMessageRecalled flips status=1, records recalled_at and replaces the
// body with an empty JSON object so recalled content is not retained.
func (s *GormStore) MarkMessageRecalled(ctx context.Context, id uint64, at time.Time) error {
	return translate(s.db.WithContext(ctx).Model(&Message{}).Where("id = ?", id).
		Updates(map[string]any{
			"status":      MessageRecalled,
			"recalled_at": at,
			"updated_at":  at,
			"content":     []byte(RecalledContentJSON),
		}).Error)
}

// MarkMessageEdited replaces the content of an unrecalled text message and
// records edited_at. updated_at is touched explicitly to keep DB/event times aligned.
func (s *GormStore) MarkMessageEdited(ctx context.Context, id uint64, content []byte, at time.Time) error {
	return translate(s.db.WithContext(ctx).Model(&Message{}).Where("id = ? AND status = ?", id, MessageNormal).
		Updates(map[string]any{
			"content":    content,
			"edited_at":  at,
			"updated_at": at,
		}).Error)
}

// ListMessagesBefore returns up to limit messages with seq < beforeSeq
// (newest first). beforeSeq <= 0 means no upper bound.
func (s *GormStore) ListMessagesBefore(ctx context.Context, convID uint64, beforeSeq int64, limit int) ([]Message, error) {
	query := s.db.WithContext(ctx).Where("conversation_id = ?", convID)
	if beforeSeq > 0 {
		query = query.Where("seq < ?", beforeSeq)
	}
	var out []Message
	err := query.Order("seq DESC").Limit(limit).Find(&out).Error
	return out, translate(err)
}

// ListMessagesAfter returns up to limit messages with seq > afterSeq (oldest first).
func (s *GormStore) ListMessagesAfter(ctx context.Context, convID uint64, afterSeq int64, limit int) ([]Message, error) {
	var out []Message
	err := s.db.WithContext(ctx).Where("conversation_id = ? AND seq > ?", convID, afterSeq).
		Order("seq ASC").Limit(limit).Find(&out).Error
	return out, translate(err)
}

// ListConversationRows joins member + conversation ordered by pin then tail time.
func (s *GormStore) ListConversationRows(ctx context.Context, userID uint64, offset, limit int) ([]ConversationRow, error) {
	var rows []ConversationRow
	err := s.db.WithContext(ctx).Table("conversation_member AS m").
		Select("c.id, c.type, c.unique_key, c.group_id, c.last_seq, c.last_message_id, "+
			"c.last_message_at, c.status, c.created_at, c.updated_at, "+
			"m.read_seq, m.pinned, m.pinned_at").
		Joins("JOIN conversation AS c ON c.id = m.conversation_id").
		Where("m.user_id = ? AND m.status = ? AND c.status = ?", userID, MemberActive, ConversationNormal).
		Order("m.pinned DESC, m.pinned_at DESC, c.last_message_at DESC, m.conversation_id DESC").
		Limit(limit).Offset(offset).Scan(&rows).Error
	return rows, translate(err)
}

// EnqueueOutbox appends an outbox row on the current transaction handle.
func (s *GormStore) EnqueueOutbox(ctx context.Context, ev outbox.Event) error {
	return outbox.Enqueue(s.db.WithContext(ctx), ev)
}

// fileRefColumns are the indexed STORED generated columns extracted from
// message.content (fileId and posterFileId), avoiding full-table JSON_EXTRACT.
var fileRefColumns = []string{"file_ref_id", "poster_ref_id"}

// IsFileReferenced checks the generated reference columns for fileId and
// posterFileId references written by MediaGuard. Each probe is an indexed
// look-up on idx_file_ref / idx_poster_ref.
func (s *GormStore) IsFileReferenced(ctx context.Context, fileID int64) (bool, error) {
	for _, col := range fileRefColumns {
		var found []int
		err := s.db.WithContext(ctx).Raw(
			"SELECT 1 FROM message WHERE "+col+" = ? LIMIT 1", fileID).Scan(&found).Error
		if err != nil {
			return false, translate(err)
		}
		if len(found) > 0 {
			return true, nil
		}
	}
	return false, nil
}

// CanAccessFile allows a user when any message in an active conversation they
// are an active member of references the file via fileId or posterFileId.
func (s *GormStore) CanAccessFile(ctx context.Context, userID, fileID int64) (bool, error) {
	for _, col := range fileRefColumns {
		var found []int
		err := s.db.WithContext(ctx).Raw(
			"SELECT 1 FROM message AS m "+
				"JOIN conversation_member AS cm ON cm.conversation_id = m.conversation_id "+
				"JOIN conversation AS c ON c.id = m.conversation_id "+
				"WHERE cm.user_id = ? AND cm.status = ? AND c.status = ? AND m."+col+" = ? LIMIT 1",
			userID, MemberActive, ConversationNormal, fileID).Scan(&found).Error
		if err != nil {
			return false, translate(err)
		}
		if len(found) > 0 {
			return true, nil
		}
	}
	return false, nil
}

// likePattern 转义 LIKE 通配符，避免用户输入 % 或 _ 把检索范围放大。
func likePattern(keyword string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + replacer.Replace(keyword) + "%"
}

const chatFileSelect = "m.id, m.conversation_id, m.seq, m.sender_id, m.msg_type, m.content, " +
	"m.client_msg_id, m.reply_to_id, m.status, m.created_at, m.updated_at, m.recalled_at, m.edited_at"

// ListChatFiles 返回用户可读的富媒体消息（2=图片 3=文件 4=语音 5=视频），
// 按 id 倒序分页，供“聊天文件”面板使用。
func (s *GormStore) ListChatFiles(ctx context.Context, userID, conversationID int64, keyword string, beforeID uint64, limit int) ([]Message, error) {
	query := "SELECT " + chatFileSelect + " FROM message AS m " +
		"JOIN conversation_member AS cm ON cm.conversation_id = m.conversation_id " +
		"JOIN conversation AS c ON c.id = m.conversation_id " +
		"WHERE cm.user_id = ? AND cm.status = ? AND c.status = ? AND m.status = ? " +
		"AND m.msg_type IN (?, ?, ?, ?)"
	args := []any{userID, MemberActive, ConversationNormal, MessageNormal, MsgTypeImage, MsgTypeFile, MsgTypeVoice, MsgTypeVideo}
	if conversationID > 0 {
		query += " AND m.conversation_id = ?"
		args = append(args, conversationID)
	}
	if keyword != "" {
		query += " AND JSON_UNQUOTE(JSON_EXTRACT(m.content, '$.name')) LIKE ?"
		args = append(args, likePattern(keyword))
	}
	if beforeID > 0 {
		query += " AND m.id < ?"
		args = append(args, beforeID)
	}
	query += " ORDER BY m.id DESC LIMIT ?"
	args = append(args, limit)
	var out []Message
	err := s.db.WithContext(ctx).Raw(query, args...).Scan(&out).Error
	return out, translate(err)
}

// InsertFavorite 幂等写入收藏：命中 (user_id, message_id) 唯一键时返回已有记录。
func (s *GormStore) InsertFavorite(ctx context.Context, fav *Favorite) (*Favorite, error) {
	err := translate(s.db.WithContext(ctx).Create(fav).Error)
	if err == nil {
		return fav, nil
	}
	if !errors.Is(err, ErrDuplicate) {
		return nil, err
	}
	var existing Favorite
	lookupErr := s.db.WithContext(ctx).Where("user_id = ? AND message_id = ?", fav.UserID, fav.MessageID).
		First(&existing).Error
	if lookupErr != nil {
		return nil, translate(lookupErr)
	}
	return &existing, nil
}

// ListFavorites 按 id 倒序分页。
func (s *GormStore) ListFavorites(ctx context.Context, userID uint64, beforeID uint64, limit int) ([]Favorite, error) {
	query := s.db.WithContext(ctx).Where("user_id = ?", userID)
	if beforeID > 0 {
		query = query.Where("id < ?", beforeID)
	}
	var out []Favorite
	err := query.Order("id DESC").Limit(limit).Find(&out).Error
	return out, translate(err)
}

// DeleteFavorite 只允许删除自己的收藏。
func (s *GormStore) DeleteFavorite(ctx context.Context, userID, favoriteID uint64) (bool, error) {
	res := s.db.WithContext(ctx).
		Where("id = ? AND user_id = ?", favoriteID, userID).
		Delete(&Favorite{})
	if res.Error != nil {
		return false, translate(res.Error)
	}
	return res.RowsAffected > 0, nil
}

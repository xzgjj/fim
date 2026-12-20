// Package model defines the conversation domain entities and persistence port
// (docs/fim数据模型与接口设计.md section 2.3).
package model

import (
	"context"
	"errors"
	"time"

	"fim/pkg/outbox"
)

// RecalledContentJSON is the placeholder persisted in message.content after a
// recall so the original body is not retained in plaintext.
const RecalledContentJSON = "{}"

// Conversation types (conversation.type).
const (
	TypeSingle int8 = 1
	TypeGroup  int8 = 2
)

// Conversation status values (conversation.status).
const (
	ConversationNormal    int8 = 0
	ConversationDissolved int8 = 1
	ConversationDisbanded int8 = 1
)

// Conversation member status values (conversation_member.status).
const (
	MemberActive int8 = 0
	MemberLeft   int8 = 1
)

// Message status values (message.status) and msg_type (M2 text + recall tip,
// spec4-1 rich media 2..5, spec4-2 call record 8).
const (
	MessageNormal     int8 = 0
	MessageRecalled   int8 = 1
	MsgTypeText       int8 = 1
	MsgTypeImage      int8 = 2
	MsgTypeFile       int8 = 3
	MsgTypeVoice      int8 = 4
	MsgTypeVideo      int8 = 5
	MsgTypeRecall     int8 = 6
	MsgTypeSystem     int8 = 7
	MsgTypeCallRecord int8 = 8
)

// ErrNotFound is returned when a requested row does not exist.
var ErrNotFound = errors.New("conversation: not found")

// Conversation maps the conversation table (the seq allocation row).
type Conversation struct {
	ID            uint64    `gorm:"primaryKey;column:id"`
	Type          int8      `gorm:"column:type"`
	UniqueKey     string    `gorm:"column:unique_key;size:128;uniqueIndex:uk_unique_key"`
	GroupID       uint64    `gorm:"column:group_id"`
	LastSeq       int64     `gorm:"column:last_seq"`
	LastMessageID uint64    `gorm:"column:last_message_id"`
	LastMessageAt time.Time `gorm:"column:last_message_at;type:datetime(3)"`
	Status        int8      `gorm:"column:status"`
	CreatedAt     time.Time `gorm:"column:created_at;type:datetime(3)"`
	UpdatedAt     time.Time `gorm:"column:updated_at;type:datetime(3)"`
}

// TableName pins the table name.
func (Conversation) TableName() string { return "conversation" }

// ConversationMember maps conversation_member (read seq, pin, local hide).
type ConversationMember struct {
	ID             uint64     `gorm:"primaryKey;column:id"`
	ConversationID uint64     `gorm:"column:conversation_id;uniqueIndex:uk_conv_user"`
	UserID         uint64     `gorm:"column:user_id;uniqueIndex:uk_conv_user"`
	ReadSeq        int64      `gorm:"column:read_seq"`
	Pinned         int8       `gorm:"column:pinned"`
	PinnedAt       *time.Time `gorm:"column:pinned_at;type:datetime(3)"`
	LastMessageAt  time.Time  `gorm:"column:last_message_at;type:datetime(3)"`
	Status         int8       `gorm:"column:status"`
	JoinedAt       time.Time  `gorm:"column:joined_at;type:datetime(3)"`
	UpdatedAt      time.Time  `gorm:"column:updated_at;type:datetime(3)"`
}

// TableName pins the table name.
func (ConversationMember) TableName() string { return "conversation_member" }

// Message maps the message table.
type Message struct {
	ID             uint64     `gorm:"primaryKey;column:id"`
	ConversationID uint64     `gorm:"column:conversation_id;uniqueIndex:uk_conv_seq;uniqueIndex:uk_conv_sender_client,priority:1"`
	Seq            int64      `gorm:"column:seq;uniqueIndex:uk_conv_seq;index:idx_conv_seq,priority:2"`
	SenderID       uint64     `gorm:"column:sender_id;uniqueIndex:uk_conv_sender_client,priority:2"`
	MsgType        int8       `gorm:"column:msg_type"`
	Content        []byte     `gorm:"column:content;type:json"`
	ClientMsgID    string     `gorm:"column:client_msg_id;size:64;uniqueIndex:uk_conv_sender_client,priority:3"`
	ReplyToID      uint64     `gorm:"column:reply_to_id"`
	Status         int8       `gorm:"column:status"`
	CreatedAt      time.Time  `gorm:"column:created_at;type:datetime(3)"`
	UpdatedAt      time.Time  `gorm:"column:updated_at;type:datetime(3)"`
	RecalledAt     *time.Time `gorm:"column:recalled_at;type:datetime(3)"`
	EditedAt       *time.Time `gorm:"column:edited_at;type:datetime(3)"`
	FileRefID      *uint64    `gorm:"column:file_ref_id;type:bigint unsigned GENERATED ALWAYS AS (CAST(JSON_UNQUOTE(JSON_EXTRACT(content, '$.fileId')) AS UNSIGNED)) STORED;->;index:idx_file_ref"`
	PosterRefID    *uint64    `gorm:"column:poster_ref_id;type:bigint unsigned GENERATED ALWAYS AS (CAST(JSON_UNQUOTE(JSON_EXTRACT(content, '$.posterFileId')) AS UNSIGNED)) STORED;->;index:idx_poster_ref"`
	// FileName 是 content.name 的生成列，供聊天文件按名称检索走全文/前缀索引。
	FileName *string `gorm:"column:file_name;type:varchar(255) GENERATED ALWAYS AS (NULLIF(JSON_UNQUOTE(JSON_EXTRACT(content, '$.name')), 'NULL')) STORED;->;index:idx_file_name;index:ft_file_name,class:FULLTEXT,option:WITH PARSER ngram"`
}

// TableName pins the table name.
func (Message) TableName() string { return "message" }

// ConversationRow is a member-joined conversation list row.
type ConversationRow struct {
	Conversation
	ReadSeq  int64      `gorm:"column:read_seq"`
	Pinned   int8       `gorm:"column:pinned"`
	PinnedAt *time.Time `gorm:"column:pinned_at"`
}

// Favorite is a user-scoped snapshot of one message (spec4-7 收藏).
// 保存快照而不是只存 message_id，消息撤回或清理后收藏内容仍然可读。
type Favorite struct {
	ID             uint64    `gorm:"primaryKey;column:id"`
	UserID         uint64    `gorm:"column:user_id;uniqueIndex:uk_user_message"`
	MessageID      uint64    `gorm:"column:message_id;uniqueIndex:uk_user_message"`
	ConversationID uint64    `gorm:"column:conversation_id"`
	SenderID       uint64    `gorm:"column:sender_id"`
	MsgType        int8      `gorm:"column:msg_type"`
	Content        []byte    `gorm:"column:content;type:json"`
	CreatedAt      time.Time `gorm:"column:created_at;type:datetime(3)"`
}

// TableName pins the table name.
func (Favorite) TableName() string { return "user_favorite" }

// Store is the persistence port; Transaction hands the same port bound to a
// database transaction to fn, so all writes commit or roll back together.
type Store interface {
	Transaction(ctx context.Context, fn func(tx Store) error) error
	LockConversation(ctx context.Context, id uint64) (*Conversation, error)
	GetConversation(ctx context.Context, id uint64) (*Conversation, error)
	CreateSingleConversation(ctx context.Context, conv *Conversation, members []*ConversationMember) (*Conversation, error)
	CreateGroupConversation(ctx context.Context, conv *Conversation, members []*ConversationMember) (*Conversation, error)
	DisbandGroupConversation(ctx context.Context, groupID uint64, now time.Time) error
	UpsertMemberActive(ctx context.Context, convID, userID uint64, now time.Time) error
	ListMemberIDsPage(ctx context.Context, convID uint64, cursor uint64, limit int) ([]uint64, error)
	GetMember(ctx context.Context, convID, userID uint64) (*ConversationMember, error)
	LockMember(ctx context.Context, convID, userID uint64) (*ConversationMember, error)
	ActiveMemberIDs(ctx context.Context, convID uint64) ([]uint64, error)
	// SingleChatPeers returns conversation_id -> peer user_id for the given
	// single conversations in one query (eliminates per-row member N+1).
	SingleChatPeers(ctx context.Context, userID uint64, convIDs []uint64) (map[uint64]uint64, error)
	UpdateReadSeq(ctx context.Context, convID, userID uint64, readSeq int64, now time.Time) (int64, bool, error)
	UpdatePin(ctx context.Context, convID, userID uint64, pinned bool, now time.Time) (*ConversationMember, error)
	SetMemberStatus(ctx context.Context, convID, userID uint64, status int8, now time.Time) (*ConversationMember, error)
	ReactivateSingleMembers(ctx context.Context, convID uint64, now time.Time) error
	UpdateConversationTail(ctx context.Context, id uint64, seq int64, msgID uint64, at time.Time) error
	InsertMessage(ctx context.Context, m *Message) error
	GetMessage(ctx context.Context, id uint64) (*Message, error)
	LockMessage(ctx context.Context, id uint64) (*Message, error)
	FindByClientMsgID(ctx context.Context, conversationID, senderID uint64, clientMsgID string) (*Message, error)
	MarkMessageRecalled(ctx context.Context, id uint64, at time.Time) error
	// MarkMessageEdited replaces content and records edited_at within one UPDATE.
	MarkMessageEdited(ctx context.Context, id uint64, content []byte, at time.Time) error
	ListMessagesBefore(ctx context.Context, convID uint64, beforeSeq int64, limit int) ([]Message, error)
	ListMessagesAfter(ctx context.Context, convID uint64, afterSeq int64, limit int) ([]Message, error)
	ListConversationRows(ctx context.Context, userID uint64, offset, limit int) ([]ConversationRow, error)
	EnqueueOutbox(ctx context.Context, ev outbox.Event) error
	// CanAccessFile reports whether fileID is referenced by a message in an
	// active conversation the user belongs to (spec4-1 F-06).
	CanAccessFile(ctx context.Context, userID, fileID int64) (bool, error)
	// IsFileReferenced reports whether any message content references fileID.
	IsFileReferenced(ctx context.Context, fileID int64) (bool, error)
	// ListChatFiles pages rich-media messages (msg_type 2..5) the user can read
	// (spec4-7 聊天文件)。conversationID<=0 表示跨会话；keyword 匹配文件名。
	ListChatFiles(ctx context.Context, userID, conversationID int64, keyword string, beforeID uint64, limit int) ([]Message, error)
	// InsertFavorite 幂等写入收藏：同一用户对同一消息只保留一条。
	InsertFavorite(ctx context.Context, fav *Favorite) (*Favorite, error)
	// ListFavorites 按 id 倒序分页返回用户收藏。
	ListFavorites(ctx context.Context, userID uint64, beforeID uint64, limit int) ([]Favorite, error)
	// DeleteFavorite 删除用户自己的收藏，返回是否命中。
	DeleteFavorite(ctx context.Context, userID, favoriteID uint64) (bool, error)
}

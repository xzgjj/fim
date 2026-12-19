// Package imdto defines the JSON wire contracts shared by the conversation
// service, Kafka events, gateway push and the web client. Field names and
// shapes mirror docs/fim数据模型与接口设计.md section 4.3.
package imdto

import "encoding/json"

// MessageDTO is the single message representation used by REST, WS push and
// Kafka events.
type MessageDTO struct {
	ID             int64           `json:"id"`
	ConversationID int64           `json:"conversationId"`
	Seq            int64           `json:"seq"`
	SenderID       int64           `json:"senderId"`
	MsgType        int32           `json:"msgType"`
	Content        json.RawMessage `json:"content"`
	ClientMsgID    string          `json:"clientMsgId"`
	ReplyToID      int64           `json:"replyToId"`
	Status         int32           `json:"status"`
	CreatedAt      int64           `json:"createdAt"`
	EditedAt       int64           `json:"editedAt,omitempty"`
}

// UserDTO is the profile projection embedded in conversation items.
type UserDTO struct {
	UserID       int64  `json:"userId"`
	Account      string `json:"account"`
	Nickname     string `json:"nickname"`
	AvatarFileID int64  `json:"avatarFileId"`
	Signature    string `json:"signature"`
	Gender       int32  `json:"gender"`
}

// GroupDTO is the group projection embedded in conversation items (spec3-2).
type GroupDTO struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	AvatarFileID int64  `json:"avatarFileId"`
	MemberCount  int32  `json:"memberCount"`
}

// ConversationDTO is the conversation list item shared with the web client.
type ConversationDTO struct {
	ID            int64       `json:"id"`
	Type          int32       `json:"type"`
	UniqueKey     string      `json:"uniqueKey,omitempty"`
	GroupID       int64       `json:"groupId"`
	LastSeq       int64       `json:"lastSeq"`
	LastMessageID int64       `json:"lastMessageId"`
	LastMessageAt int64       `json:"lastMessageAt"`
	UnreadCount   int64       `json:"unreadCount"`
	Pinned        bool        `json:"pinned"`
	PinnedAt      int64       `json:"pinnedAt"`
	Status        int32       `json:"status,omitempty"`
	Peer          *UserDTO    `json:"peer,omitempty"`
	Group         *GroupDTO   `json:"group,omitempty"`
	LastMessage   *MessageDTO `json:"lastMessage,omitempty"`
}

// ConversationSummary is the compact conversation snapshot carried by
// message.created / message.recalled events.
type ConversationSummary struct {
	ID            int64 `json:"id"`
	GroupID       int64 `json:"groupId"`
	LastSeq       int64 `json:"lastSeq"`
	LastMessageID int64 `json:"lastMessageId"`
	LastMessageAt int64 `json:"lastMessageAt"`
}

// Package pb defines the Conversation RPC contract (see conversation.proto).
package pb

import (
	"context"
	"encoding/json"

	"google.golang.org/grpc"

	"fim/pkg/imdto"
	"fim/pkg/rpcx"
)

// Conversation RPC method paths.
const (
	MethodSendMessage              = "/fim.conversation.Conversation/SendMessage"
	MethodRecallMessage            = "/fim.conversation.Conversation/RecallMessage"
	MethodEditMessage              = "/fim.conversation.Conversation/EditMessage"
	MethodMarkRead                 = "/fim.conversation.Conversation/MarkRead"
	MethodSyncMessages             = "/fim.conversation.Conversation/SyncMessages"
	MethodListMessages             = "/fim.conversation.Conversation/ListMessages"
	MethodListConversations        = "/fim.conversation.Conversation/ListConversations"
	MethodCreateSingleConversation = "/fim.conversation.Conversation/CreateSingleConversation"
	MethodPinConversation          = "/fim.conversation.Conversation/PinConversation"
	MethodDeleteConversation       = "/fim.conversation.Conversation/DeleteConversation"
	MethodGetMessage               = "/fim.conversation.Conversation/GetMessage"
	MethodCreateGroupConversation  = "/fim.conversation.Conversation/CreateGroupConversation"
	MethodDisbandGroupConversation = "/fim.conversation.Conversation/DisbandGroupConversation"
	MethodListMemberIDs            = "/fim.conversation.Conversation/ListMemberIDs"
	MethodAppendCallRecord         = "/fim.conversation.Conversation/AppendCallRecord"
	MethodCanAccessFile            = "/fim.conversation.Conversation/CanAccessFile"
	MethodIsFileReferenced         = "/fim.conversation.Conversation/IsFileReferenced"
	MethodListChatFiles            = "/fim.conversation.Conversation/ListChatFiles"
	MethodAddFavorite              = "/fim.conversation.Conversation/AddFavorite"
	MethodListFavorites            = "/fim.conversation.Conversation/ListFavorites"
	MethodDeleteFavorite           = "/fim.conversation.Conversation/DeleteFavorite"
)

// SendMessageReq is the message send input (sender comes from auth context).
type SendMessageReq struct {
	ConversationID int64           `json:"conversationId"`
	SenderID       int64           `json:"senderId"`
	DeviceID       string          `json:"deviceId,omitempty"`
	ClientMsgID    string          `json:"clientMsgId"`
	MsgType        int32           `json:"msgType"`
	Content        json.RawMessage `json:"content"`
	ReplyToID      int64           `json:"replyToId,omitempty"`
}

// SendMessageResp carries the persisted message identity.
type SendMessageResp struct {
	rpcx.Base
	MessageID      int64 `json:"messageId"`
	Seq            int64 `json:"seq"`
	ConversationID int64 `json:"conversationId"`
	CreatedAt      int64 `json:"createdAt"`
	// Message carries the persisted DTO so REST callers avoid a second RPC.
	Message *imdto.MessageDTO `json:"message,omitempty"`
}

// RespBase implements rpcx.Envelope.
func (r *SendMessageResp) RespBase() *rpcx.Base { return &r.Base }

// RecallMessageReq asks to recall one message.
type RecallMessageReq struct {
	UserID    int64 `json:"userId"`
	MessageID int64 `json:"messageId"`
}

// RecallMessageResp reports the recalled message and tip sequence.
type RecallMessageResp struct {
	rpcx.Base
	MessageID      int64 `json:"messageId"`
	ConversationID int64 `json:"conversationId"`
	OperatorID     int64 `json:"operatorId"`
	RecalledAt     int64 `json:"recalledAt"`
}

// RespBase implements rpcx.Envelope.
func (r *RecallMessageResp) RespBase() *rpcx.Base { return &r.Base }

// EditMessageReq replaces the text content of a message within the edit window.
// Content uses the same {"text":"..."} shape as SendMessageReq.
type EditMessageReq struct {
	UserID    int64           `json:"userId"`
	MessageID int64           `json:"messageId"`
	Content   json.RawMessage `json:"content"`
}

// EditMessageResp returns the updated message DTO for direct UI merge.
type EditMessageResp struct {
	rpcx.Base
	MessageID      int64             `json:"messageId"`
	ConversationID int64             `json:"conversationId"`
	OperatorID     int64             `json:"operatorId"`
	EditedAt       int64             `json:"editedAt"`
	Message        *imdto.MessageDTO `json:"message,omitempty"`
}

// RespBase implements rpcx.Envelope.
func (r *EditMessageResp) RespBase() *rpcx.Base { return &r.Base }

// MarkReadReq advances the caller's read cursor.
type MarkReadReq struct {
	UserID         int64 `json:"userId"`
	ConversationID int64 `json:"conversationId"`
	ReadSeq        int64 `json:"readSeq"`
}

// MarkReadResp returns the effective monotonic read seq.
type MarkReadResp struct {
	rpcx.Base
	ConversationID int64 `json:"conversationId"`
	UserID         int64 `json:"userId"`
	ReadSeq        int64 `json:"readSeq"`
}

// RespBase implements rpcx.Envelope.
func (r *MarkReadResp) RespBase() *rpcx.Base { return &r.Base }

// SyncItem asks for messages after afterSeq in one conversation.
type SyncItem struct {
	ConversationID int64 `json:"conversationId"`
	AfterSeq       int64 `json:"afterSeq"`
	Limit          int32 `json:"limit,omitempty"`
}

// SyncMessagesReq batches per-conversation catch-up requests.
type SyncMessagesReq struct {
	UserID int64      `json:"userId"`
	Items  []SyncItem `json:"items"`
}

// SyncResult is one conversation's catch-up slice.
type SyncResult struct {
	ConversationID int64              `json:"conversationId"`
	LastSeq        int64              `json:"lastSeq"`
	HasMore        bool               `json:"hasMore"`
	Messages       []imdto.MessageDTO `json:"messages"`
}

// SyncMessagesResp carries catch-up results in request order.
type SyncMessagesResp struct {
	rpcx.Base
	Results []SyncResult `json:"results"`
}

// RespBase implements rpcx.Envelope.
func (r *SyncMessagesResp) RespBase() *rpcx.Base { return &r.Base }

// ListMessagesReq requests reverse-cursor history.
type ListMessagesReq struct {
	UserID         int64 `json:"userId"`
	ConversationID int64 `json:"conversationId"`
	BeforeSeq      int64 `json:"beforeSeq,omitempty"`
	Limit          int32 `json:"limit,omitempty"`
}

// ListMessagesResp carries newest-first history items.
type ListMessagesResp struct {
	rpcx.Base
	Items      []imdto.MessageDTO `json:"items"`
	HasMore    bool               `json:"hasMore"`
	NextCursor int64              `json:"nextCursor"`
}

// RespBase implements rpcx.Envelope.
func (r *ListMessagesResp) RespBase() *rpcx.Base { return &r.Base }

// ListConversationsReq lists the caller's conversations.
type ListConversationsReq struct {
	UserID int64  `json:"userId"`
	Cursor string `json:"cursor,omitempty"`
	Limit  int32  `json:"limit,omitempty"`
}

// ListConversationsResp carries ordered conversation items.
type ListConversationsResp struct {
	rpcx.Base
	Items      []imdto.ConversationDTO `json:"items"`
	HasMore    bool                    `json:"hasMore"`
	NextCursor string                  `json:"nextCursor"`
}

// RespBase implements rpcx.Envelope.
func (r *ListConversationsResp) RespBase() *rpcx.Base { return &r.Base }

// CreateSingleConversationReq gets or creates a single chat.
type CreateSingleConversationReq struct {
	UserID     int64 `json:"userId"`
	PeerUserID int64 `json:"peerUserId"`
}

// CreateSingleConversationResp returns the conversation id.
type CreateSingleConversationResp struct {
	rpcx.Base
	ConversationID int64 `json:"conversationId"`
}

// RespBase implements rpcx.Envelope.
func (r *CreateSingleConversationResp) RespBase() *rpcx.Base { return &r.Base }

// PinConversationReq pins/unpins a conversation for the caller.
type PinConversationReq struct {
	UserID         int64 `json:"userId"`
	ConversationID int64 `json:"conversationId"`
	Pinned         bool  `json:"pinned"`
}

// PinConversationResp reports the effective pin state.
type PinConversationResp struct {
	rpcx.Base
	ConversationID int64 `json:"conversationId"`
	Pinned         bool  `json:"pinned"`
	PinnedAt       int64 `json:"pinnedAt"`
}

// RespBase implements rpcx.Envelope.
func (r *PinConversationResp) RespBase() *rpcx.Base { return &r.Base }

// DeleteConversationReq hides a conversation for the caller.
type DeleteConversationReq struct {
	UserID         int64 `json:"userId"`
	ConversationID int64 `json:"conversationId"`
}

// DeleteConversationResp is empty on success.
type DeleteConversationResp struct {
	rpcx.Base
}

// RespBase implements rpcx.Envelope.
func (r *DeleteConversationResp) RespBase() *rpcx.Base { return &r.Base }

// GetMessageReq fetches a single message (reply-to completion).
type GetMessageReq struct {
	UserID    int64 `json:"userId"`
	MessageID int64 `json:"messageId"`
}

// GetMessageResp carries one message.
type GetMessageResp struct {
	rpcx.Base
	Message *imdto.MessageDTO `json:"message"`
}

// RespBase implements rpcx.Envelope.
func (r *GetMessageResp) RespBase() *rpcx.Base { return &r.Base }

// CreateGroupConversationReq creates the conversation row for a group.
type CreateGroupConversationReq struct {
	GroupID   int64   `json:"groupId"`
	MemberIDs []int64 `json:"memberIds"`
}

// CreateGroupConversationResp carries the conversation id (idempotent per group).
type CreateGroupConversationResp struct {
	rpcx.Base
	ConversationID int64 `json:"conversationId"`
}

// RespBase implements rpcx.Envelope.
func (r *CreateGroupConversationResp) RespBase() *rpcx.Base { return &r.Base }

// DisbandGroupConversationReq marks a group conversation dissolved.
type DisbandGroupConversationReq struct {
	GroupID int64 `json:"groupId"`
}

// DisbandGroupConversationResp is empty on success.
type DisbandGroupConversationResp struct {
	rpcx.Base
}

// RespBase implements rpcx.Envelope.
func (r *DisbandGroupConversationResp) RespBase() *rpcx.Base { return &r.Base }

// ListMemberIDsReq pages active member ids of a conversation.
type ListMemberIDsReq struct {
	ConversationID int64 `json:"conversationId"`
	Cursor         int64 `json:"cursor"`
	Limit          int32 `json:"limit"`
}

// ListMemberIDsResp carries member ids and the next cursor (0 = done).
type ListMemberIDsResp struct {
	rpcx.Base
	UserIDs    []int64 `json:"userIds"`
	NextCursor int64   `json:"nextCursor"`
}

// RespBase implements rpcx.Envelope.
func (r *ListMemberIDsResp) RespBase() *rpcx.Base { return &r.Base }

// AppendCallRecordReq writes a msg_type=8 call record into the caller/callee
// single conversation, idempotent by clientMsgId=call:<callId> (spec4-2).
type AppendCallRecordReq struct {
	CallerID int64  `json:"callerId"`
	CalleeID int64  `json:"calleeId"`
	CallID   string `json:"callId"`
	Media    string `json:"media"`
	Duration int64  `json:"duration"`
	Status   int32  `json:"status"`
}

// AppendCallRecordResp mirrors SendMessageResp.
type AppendCallRecordResp struct {
	rpcx.Base
	MessageID      int64             `json:"messageId"`
	Seq            int64             `json:"seq"`
	ConversationID int64             `json:"conversationId"`
	CreatedAt      int64             `json:"createdAt"`
	Message        *imdto.MessageDTO `json:"message,omitempty"`
}

// RespBase implements rpcx.Envelope.
func (r *AppendCallRecordResp) RespBase() *rpcx.Base { return &r.Base }

// CanAccessFileReq asks whether userID may read fileID through conversation
// membership (spec4-1 F-06).
type CanAccessFileReq struct {
	UserID int64 `json:"userId"`
	FileID int64 `json:"fileId"`
}

// CanAccessFileResp reports the access decision.
type CanAccessFileResp struct {
	rpcx.Base
	Allowed bool `json:"allowed"`
}

// RespBase implements rpcx.Envelope.
func (r *CanAccessFileResp) RespBase() *rpcx.Base { return &r.Base }

// IsFileReferencedReq asks whether any message references fileID.
type IsFileReferencedReq struct {
	FileID int64 `json:"fileId"`
}

// IsFileReferencedResp reports the reference decision.
type IsFileReferencedResp struct {
	rpcx.Base
	Referenced bool `json:"referenced"`
}

// RespBase implements rpcx.Envelope.
func (r *IsFileReferencedResp) RespBase() *rpcx.Base { return &r.Base }

// ConversationServer is the implementation interface of fim.conversation.Conversation.
type ConversationServer interface {
	SendMessage(ctx context.Context, req *SendMessageReq) (*SendMessageResp, error)
	RecallMessage(ctx context.Context, req *RecallMessageReq) (*RecallMessageResp, error)
	EditMessage(ctx context.Context, req *EditMessageReq) (*EditMessageResp, error)
	MarkRead(ctx context.Context, req *MarkReadReq) (*MarkReadResp, error)
	SyncMessages(ctx context.Context, req *SyncMessagesReq) (*SyncMessagesResp, error)
	ListMessages(ctx context.Context, req *ListMessagesReq) (*ListMessagesResp, error)
	ListConversations(ctx context.Context, req *ListConversationsReq) (*ListConversationsResp, error)
	CreateSingleConversation(ctx context.Context, req *CreateSingleConversationReq) (*CreateSingleConversationResp, error)
	CreateGroupConversation(ctx context.Context, req *CreateGroupConversationReq) (*CreateGroupConversationResp, error)
	DisbandGroupConversation(ctx context.Context, req *DisbandGroupConversationReq) (*DisbandGroupConversationResp, error)
	ListMemberIDs(ctx context.Context, req *ListMemberIDsReq) (*ListMemberIDsResp, error)
	PinConversation(ctx context.Context, req *PinConversationReq) (*PinConversationResp, error)
	DeleteConversation(ctx context.Context, req *DeleteConversationReq) (*DeleteConversationResp, error)
	GetMessage(ctx context.Context, req *GetMessageReq) (*GetMessageResp, error)
	AppendCallRecord(ctx context.Context, req *AppendCallRecordReq) (*AppendCallRecordResp, error)
	CanAccessFile(ctx context.Context, req *CanAccessFileReq) (*CanAccessFileResp, error)
	IsFileReferenced(ctx context.Context, req *IsFileReferencedReq) (*IsFileReferencedResp, error)
	ListChatFiles(ctx context.Context, req *ListChatFilesReq) (*ListChatFilesResp, error)
	AddFavorite(ctx context.Context, req *AddFavoriteReq) (*AddFavoriteResp, error)
	ListFavorites(ctx context.Context, req *ListFavoritesReq) (*ListFavoritesResp, error)
	DeleteFavorite(ctx context.Context, req *DeleteFavoriteReq) (*DeleteFavoriteResp, error)
}

// RegisterConversationServer registers srv on the gRPC server.
func RegisterConversationServer(s grpc.ServiceRegistrar, srv ConversationServer) {
	s.RegisterService(&ConversationServiceDesc, srv)
}

// ConversationServiceDesc is the hand-written grpc.ServiceDesc.
var ConversationServiceDesc = grpc.ServiceDesc{
	ServiceName: "fim.conversation.Conversation",
	HandlerType: (*ConversationServer)(nil),
	Methods: []grpc.MethodDesc{
		{MethodName: "SendMessage", Handler: rpcx.UnaryHandler(newSendResp, ConversationServer.SendMessage)},
		{MethodName: "RecallMessage", Handler: rpcx.UnaryHandler(newRecallResp, ConversationServer.RecallMessage)},
		{MethodName: "EditMessage", Handler: rpcx.UnaryHandler(newEditResp, ConversationServer.EditMessage)},
		{MethodName: "MarkRead", Handler: rpcx.UnaryHandler(newReadResp, ConversationServer.MarkRead)},
		{MethodName: "SyncMessages", Handler: rpcx.UnaryHandler(newSyncResp, ConversationServer.SyncMessages)},
		{MethodName: "ListMessages", Handler: rpcx.UnaryHandler(newListResp, ConversationServer.ListMessages)},
		{MethodName: "ListConversations", Handler: rpcx.UnaryHandler(newListConvResp, ConversationServer.ListConversations)},
		{MethodName: "CreateSingleConversation", Handler: rpcx.UnaryHandler(newCreateSingleResp, ConversationServer.CreateSingleConversation)},
		{MethodName: "CreateGroupConversation", Handler: rpcx.UnaryHandler(newCreateGroupConvResp, ConversationServer.CreateGroupConversation)},
		{MethodName: "DisbandGroupConversation", Handler: rpcx.UnaryHandler(newDisbandGroupConvResp, ConversationServer.DisbandGroupConversation)},
		{MethodName: "ListMemberIDs", Handler: rpcx.UnaryHandler(newListMemberIDsResp, ConversationServer.ListMemberIDs)},
		{MethodName: "PinConversation", Handler: rpcx.UnaryHandler(newPinResp, ConversationServer.PinConversation)},
		{MethodName: "DeleteConversation", Handler: rpcx.UnaryHandler(newDeleteResp, ConversationServer.DeleteConversation)},
		{MethodName: "GetMessage", Handler: rpcx.UnaryHandler(newGetMessageResp, ConversationServer.GetMessage)},
		{MethodName: "AppendCallRecord", Handler: rpcx.UnaryHandler(newAppendCallRecordResp, ConversationServer.AppendCallRecord)},
		{MethodName: "CanAccessFile", Handler: rpcx.UnaryHandler(newCanAccessFileResp, ConversationServer.CanAccessFile)},
		{MethodName: "IsFileReferenced", Handler: rpcx.UnaryHandler(newIsFileReferencedResp, ConversationServer.IsFileReferenced)},
		{MethodName: "ListChatFiles", Handler: rpcx.UnaryHandler(newListChatFilesResp, ConversationServer.ListChatFiles)},
		{MethodName: "AddFavorite", Handler: rpcx.UnaryHandler(newAddFavoriteResp, ConversationServer.AddFavorite)},
		{MethodName: "ListFavorites", Handler: rpcx.UnaryHandler(newListFavoritesResp, ConversationServer.ListFavorites)},
		{MethodName: "DeleteFavorite", Handler: rpcx.UnaryHandler(newDeleteFavoriteResp, ConversationServer.DeleteFavorite)},
	},
	Streams:  []grpc.StreamDesc{},
	Metadata: "app/conversation/rpc/conversation.proto",
}

func newSendResp() *SendMessageResp                      { return &SendMessageResp{} }
func newRecallResp() *RecallMessageResp                  { return &RecallMessageResp{} }
func newEditResp() *EditMessageResp                      { return &EditMessageResp{} }
func newReadResp() *MarkReadResp                         { return &MarkReadResp{} }
func newSyncResp() *SyncMessagesResp                     { return &SyncMessagesResp{} }
func newListResp() *ListMessagesResp                     { return &ListMessagesResp{} }
func newListConvResp() *ListConversationsResp            { return &ListConversationsResp{} }
func newCreateSingleResp() *CreateSingleConversationResp { return &CreateSingleConversationResp{} }
func newCreateGroupConvResp() *CreateGroupConversationResp {
	return &CreateGroupConversationResp{}
}
func newDisbandGroupConvResp() *DisbandGroupConversationResp {
	return &DisbandGroupConversationResp{}
}
func newListMemberIDsResp() *ListMemberIDsResp { return &ListMemberIDsResp{} }
func newPinResp() *PinConversationResp         { return &PinConversationResp{} }
func newDeleteResp() *DeleteConversationResp   { return &DeleteConversationResp{} }
func newGetMessageResp() *GetMessageResp       { return &GetMessageResp{} }
func newAppendCallRecordResp() *AppendCallRecordResp {
	return &AppendCallRecordResp{}
}
func newCanAccessFileResp() *CanAccessFileResp       { return &CanAccessFileResp{} }
func newIsFileReferencedResp() *IsFileReferencedResp { return &IsFileReferencedResp{} }

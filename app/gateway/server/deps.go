// Package server wires the gateway HTTP routes, middleware and RPC clients.
package server

import (
	"context"
	"crypto/rsa"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/redis/go-redis/v9"

	authpb "fim/app/auth/rpc/pb"
	convpb "fim/app/conversation/rpc/pb"
	filepb "fim/app/file/rpc/pb"
	"fim/app/gateway/config"
	grouppb "fim/app/group/rpc/pb"
	userpb "fim/app/user/rpc/pb"
	"fim/pkg/ratelimit"
	"fim/pkg/wsproto"
)

// AuthClient is the auth RPC surface consumed by gateway handlers.
type AuthClient interface {
	Register(ctx context.Context, req *authpb.RegisterReq) (*authpb.RegisterResp, error)
	Login(ctx context.Context, req *authpb.LoginReq) (*authpb.LoginResp, error)
	Refresh(ctx context.Context, req *authpb.RefreshReq) (*authpb.RefreshResp, error)
	Logout(ctx context.Context, req *authpb.LogoutReq) (*authpb.LogoutResp, error)
	ListSessions(ctx context.Context, req *authpb.ListSessionsReq) (*authpb.ListSessionsResp, error)
	KickSession(ctx context.Context, req *authpb.KickSessionReq) (*authpb.KickSessionResp, error)
	CreateWsTicket(ctx context.Context, req *authpb.CreateWsTicketReq) (*authpb.CreateWsTicketResp, error)
	CheckToken(ctx context.Context, req *authpb.CheckTokenReq) (*authpb.CheckTokenResp, error)
}

// UserClient is the user RPC surface consumed by gateway handlers.
type UserClient interface {
	CreateUser(ctx context.Context, req *userpb.CreateUserReq) (*userpb.CreateUserResp, error)
	GetUser(ctx context.Context, req *userpb.GetUserReq) (*userpb.GetUserResp, error)
	UpdateUser(ctx context.Context, req *userpb.UpdateUserReq) (*userpb.UpdateUserResp, error)
	SearchUsers(ctx context.Context, req *userpb.SearchUsersReq) (*userpb.SearchUsersResp, error)
	ListFriends(ctx context.Context, req *userpb.ListFriendsReq) (*userpb.ListFriendsResp, error)
	ApplyFriend(ctx context.Context, req *userpb.ApplyFriendReq) (*userpb.ApplyFriendResp, error)
	HandleFriendRequest(ctx context.Context, req *userpb.HandleFriendRequestReq) (*userpb.HandleFriendRequestResp, error)
	ListFriendRequests(ctx context.Context, req *userpb.ListFriendRequestsReq) (*userpb.ListFriendRequestsResp, error)
	CancelFriendRequest(ctx context.Context, req *userpb.CancelFriendRequestReq) (*userpb.CancelFriendRequestResp, error)
	DeleteFriend(ctx context.Context, req *userpb.DeleteFriendReq) (*userpb.DeleteFriendResp, error)
	BlockUser(ctx context.Context, req *userpb.BlockUserReq) (*userpb.BlockUserResp, error)
	UnblockUser(ctx context.Context, req *userpb.UnblockUserReq) (*userpb.UnblockUserResp, error)
}

// ConversationClient is the conversation RPC surface consumed by gateway.
type ConversationClient interface {
	SendMessage(ctx context.Context, req *convpb.SendMessageReq) (*convpb.SendMessageResp, error)
	RecallMessage(ctx context.Context, req *convpb.RecallMessageReq) (*convpb.RecallMessageResp, error)
	EditMessage(ctx context.Context, req *convpb.EditMessageReq) (*convpb.EditMessageResp, error)
	MarkRead(ctx context.Context, req *convpb.MarkReadReq) (*convpb.MarkReadResp, error)
	SyncMessages(ctx context.Context, req *convpb.SyncMessagesReq) (*convpb.SyncMessagesResp, error)
	ListMessages(ctx context.Context, req *convpb.ListMessagesReq) (*convpb.ListMessagesResp, error)
	ListConversations(ctx context.Context, req *convpb.ListConversationsReq) (*convpb.ListConversationsResp, error)
	CreateSingleConversation(ctx context.Context, req *convpb.CreateSingleConversationReq) (*convpb.CreateSingleConversationResp, error)
	PinConversation(ctx context.Context, req *convpb.PinConversationReq) (*convpb.PinConversationResp, error)
	DeleteConversation(ctx context.Context, req *convpb.DeleteConversationReq) (*convpb.DeleteConversationResp, error)
	GetMessage(ctx context.Context, req *convpb.GetMessageReq) (*convpb.GetMessageResp, error)
	AppendCallRecord(ctx context.Context, req *convpb.AppendCallRecordReq) (*convpb.AppendCallRecordResp, error)
	ListChatFiles(ctx context.Context, req *convpb.ListChatFilesReq) (*convpb.ListChatFilesResp, error)
	AddFavorite(ctx context.Context, req *convpb.AddFavoriteReq) (*convpb.AddFavoriteResp, error)
	ListFavorites(ctx context.Context, req *convpb.ListFavoritesReq) (*convpb.ListFavoritesResp, error)
	DeleteFavorite(ctx context.Context, req *convpb.DeleteFavoriteReq) (*convpb.DeleteFavoriteResp, error)
}

// FileClient is the file RPC surface consumed by gateway (spec4-1/spec4-2).
type FileClient interface {
	Upload(ctx context.Context, meta *filepb.UploadMeta, r io.Reader, chunkSize int) (*filepb.UploadResp, error)
	GetFile(ctx context.Context, req *filepb.GetFileReq) (*filepb.GetFileResp, error)
	GetFileMeta(ctx context.Context, req *filepb.GetFileMetaReq) (*filepb.GetFileMetaResp, error)
	DeleteFile(ctx context.Context, req *filepb.DeleteFileReq) (*filepb.DeleteFileResp, error)
	GetFiles(ctx context.Context, req *filepb.GetFilesReq) (*filepb.GetFilesResp, error)
}

// CallSignaler routes call.* WebSocket frames (spec4-2).
type CallSignaler interface {
	HandleFrame(ctx context.Context, userID int64, deviceID string, f *wsproto.Frame) [][]byte
}

// GroupClient is the group RPC surface consumed by gateway handlers.
type GroupClient interface {
	CreateGroup(ctx context.Context, req *grouppb.CreateGroupReq) (*grouppb.CreateGroupResp, error)
	GetGroup(ctx context.Context, req *grouppb.GetGroupReq) (*grouppb.GetGroupResp, error)
	UpdateGroup(ctx context.Context, req *grouppb.UpdateGroupReq) (*grouppb.UpdateGroupResp, error)
	SearchGroups(ctx context.Context, req *grouppb.SearchGroupsReq) (*grouppb.SearchGroupsResp, error)
	ListMyGroups(ctx context.Context, req *grouppb.ListMyGroupsReq) (*grouppb.ListMyGroupsResp, error)
	ListMembers(ctx context.Context, req *grouppb.ListMembersReq) (*grouppb.ListMembersResp, error)
	InviteMembers(ctx context.Context, req *grouppb.InviteMembersReq) (*grouppb.InviteMembersResp, error)
	ApplyJoin(ctx context.Context, req *grouppb.ApplyJoinReq) (*grouppb.ApplyJoinResp, error)
	HandleJoinRequest(ctx context.Context, req *grouppb.HandleJoinRequestReq) (*grouppb.HandleJoinRequestResp, error)
	ListJoinRequests(ctx context.Context, req *grouppb.ListJoinRequestsReq) (*grouppb.ListJoinRequestsResp, error)
	KickMember(ctx context.Context, req *grouppb.KickMemberReq) (*grouppb.KickMemberResp, error)
	LeaveGroup(ctx context.Context, req *grouppb.LeaveGroupReq) (*grouppb.LeaveGroupResp, error)
	SetMemberRole(ctx context.Context, req *grouppb.SetMemberRoleReq) (*grouppb.SetMemberRoleResp, error)
	MuteMember(ctx context.Context, req *grouppb.MuteMemberReq) (*grouppb.MuteMemberResp, error)
	SetMuteAll(ctx context.Context, req *grouppb.SetMuteAllReq) (*grouppb.SetMuteAllResp, error)
	PublishNotice(ctx context.Context, req *grouppb.PublishNoticeReq) (*grouppb.PublishNoticeResp, error)
	UpdateNotice(ctx context.Context, req *grouppb.UpdateNoticeReq) (*grouppb.UpdateNoticeResp, error)
	DeleteNotice(ctx context.Context, req *grouppb.DeleteNoticeReq) (*grouppb.DeleteNoticeResp, error)
	ListNotices(ctx context.Context, req *grouppb.ListNoticesReq) (*grouppb.ListNoticesResp, error)
	DisbandGroup(ctx context.Context, req *grouppb.DisbandGroupReq) (*grouppb.DisbandGroupResp, error)
}

// PresenceState is the REST presence projection.
type PresenceState struct {
	UserID       int64 `json:"userId"`
	Online       bool  `json:"online"`
	LastActiveAt int64 `json:"lastActiveAt"`
	// Hidden marks another user's presence as unavailable by product policy;
	// Online and LastActiveAt are always zero when Hidden is true.
	Hidden bool `json:"hidden,omitempty"`
}

// PresenceQuerier resolves presence for REST (friend-gated).
type PresenceQuerier interface {
	QueryPresence(ctx context.Context, callerID, targetID int64) (PresenceState, error)
}

// Options carries the dependencies needed to build the gateway app.
type Options struct {
	Config    config.Config
	Redis     redis.Cmdable
	Auth      AuthClient
	Users     UserClient
	Conv      ConversationClient
	Group     GroupClient
	File      FileClient
	System    SystemClient
	LogQuery  LogQueryClient
	LogPub    LogPublisher
	Online    func(ctx context.Context) int64
	Call      CallSignaler
	Presence  PresenceQuerier
	PublicKey *rsa.PublicKey
	Logger    *slog.Logger
	Limiter   *ratelimit.Limiter
	Now       func() time.Time
	WSHandler http.Handler // optional GET /ws handler (hub)
}

// Package server wires the gateway HTTP routes, middleware and RPC clients.
package server

import (
	"context"
	"crypto/rsa"
	"log/slog"
	"net/http"
	"time"

	"github.com/redis/go-redis/v9"

	authpb "fim/app/auth/rpc/pb"
	convpb "fim/app/conversation/rpc/pb"
	"fim/app/gateway/config"
	userpb "fim/app/user/rpc/pb"
	"fim/pkg/ratelimit"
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
}

// ConversationClient is the conversation RPC surface consumed by gateway.
type ConversationClient interface {
	SendMessage(ctx context.Context, req *convpb.SendMessageReq) (*convpb.SendMessageResp, error)
	RecallMessage(ctx context.Context, req *convpb.RecallMessageReq) (*convpb.RecallMessageResp, error)
	MarkRead(ctx context.Context, req *convpb.MarkReadReq) (*convpb.MarkReadResp, error)
	SyncMessages(ctx context.Context, req *convpb.SyncMessagesReq) (*convpb.SyncMessagesResp, error)
	ListMessages(ctx context.Context, req *convpb.ListMessagesReq) (*convpb.ListMessagesResp, error)
	ListConversations(ctx context.Context, req *convpb.ListConversationsReq) (*convpb.ListConversationsResp, error)
	CreateSingleConversation(ctx context.Context, req *convpb.CreateSingleConversationReq) (*convpb.CreateSingleConversationResp, error)
	PinConversation(ctx context.Context, req *convpb.PinConversationReq) (*convpb.PinConversationResp, error)
	DeleteConversation(ctx context.Context, req *convpb.DeleteConversationReq) (*convpb.DeleteConversationResp, error)
	GetMessage(ctx context.Context, req *convpb.GetMessageReq) (*convpb.GetMessageResp, error)
}

// PresenceState is the REST presence projection.
type PresenceState struct {
	UserID       int64 `json:"userId"`
	Online       bool  `json:"online"`
	LastActiveAt int64 `json:"lastActiveAt"`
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
	Presence  PresenceQuerier
	PublicKey *rsa.PublicKey
	Logger    *slog.Logger
	Limiter   *ratelimit.Limiter
	Now       func() time.Time
	WSHandler http.Handler // optional GET /ws handler (hub)
}

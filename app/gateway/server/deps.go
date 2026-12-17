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

// Options carries the dependencies needed to build the gateway app.
type Options struct {
	Config    config.Config
	Redis     redis.Cmdable
	Auth      AuthClient
	Users     UserClient
	PublicKey *rsa.PublicKey
	Logger    *slog.Logger
	Limiter   *ratelimit.Limiter
	Now       func() time.Time
	WSHandler http.Handler // optional GET /ws handler (hub)
}

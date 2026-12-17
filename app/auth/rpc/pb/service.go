package pb

import (
	"context"

	"google.golang.org/grpc"

	"fim/pkg/rpcx"
)

// AuthServer is the handwritten implementation interface of fim.auth.Auth.
type AuthServer interface {
	Register(ctx context.Context, req *RegisterReq) (*RegisterResp, error)
	Login(ctx context.Context, req *LoginReq) (*LoginResp, error)
	Refresh(ctx context.Context, req *RefreshReq) (*RefreshResp, error)
	Logout(ctx context.Context, req *LogoutReq) (*LogoutResp, error)
	ListSessions(ctx context.Context, req *ListSessionsReq) (*ListSessionsResp, error)
	KickSession(ctx context.Context, req *KickSessionReq) (*KickSessionResp, error)
	CreateWsTicket(ctx context.Context, req *CreateWsTicketReq) (*CreateWsTicketResp, error)
	CheckToken(ctx context.Context, req *CheckTokenReq) (*CheckTokenResp, error)
	BanAccount(ctx context.Context, req *BanAccountReq) (*BanAccountResp, error)
}

// RegisterAuthServer registers srv on the gRPC server (zRPC register callback).
func RegisterAuthServer(s grpc.ServiceRegistrar, srv AuthServer) {
	s.RegisterService(&AuthServiceDesc, srv)
}

// AuthServiceDesc is the hand-written grpc.ServiceDesc for fim.auth.Auth.
var AuthServiceDesc = grpc.ServiceDesc{
	ServiceName: "fim.auth.Auth",
	HandlerType: (*AuthServer)(nil),
	Methods: []grpc.MethodDesc{
		{MethodName: "Register", Handler: rpcx.UnaryHandler(newRegisterResp, AuthServer.Register)},
		{MethodName: "Login", Handler: rpcx.UnaryHandler(newLoginResp, AuthServer.Login)},
		{MethodName: "Refresh", Handler: rpcx.UnaryHandler(newRefreshResp, AuthServer.Refresh)},
		{MethodName: "Logout", Handler: rpcx.UnaryHandler(newLogoutResp, AuthServer.Logout)},
		{MethodName: "ListSessions", Handler: rpcx.UnaryHandler(newListSessionsResp, AuthServer.ListSessions)},
		{MethodName: "KickSession", Handler: rpcx.UnaryHandler(newKickSessionResp, AuthServer.KickSession)},
		{MethodName: "CreateWsTicket", Handler: rpcx.UnaryHandler(newCreateWsTicketResp, AuthServer.CreateWsTicket)},
		{MethodName: "CheckToken", Handler: rpcx.UnaryHandler(newCheckTokenResp, AuthServer.CheckToken)},
		{MethodName: "BanAccount", Handler: rpcx.UnaryHandler(newBanAccountResp, AuthServer.BanAccount)},
	},
	Streams:  []grpc.StreamDesc{},
	Metadata: "app/auth/rpc/auth.proto",
}

func newRegisterResp() *RegisterResp             { return &RegisterResp{} }
func newLoginResp() *LoginResp                   { return &LoginResp{} }
func newRefreshResp() *RefreshResp               { return &RefreshResp{} }
func newLogoutResp() *LogoutResp                 { return &LogoutResp{} }
func newListSessionsResp() *ListSessionsResp     { return &ListSessionsResp{} }
func newKickSessionResp() *KickSessionResp       { return &KickSessionResp{} }
func newCreateWsTicketResp() *CreateWsTicketResp { return &CreateWsTicketResp{} }
func newCheckTokenResp() *CheckTokenResp         { return &CheckTokenResp{} }
func newBanAccountResp() *BanAccountResp         { return &BanAccountResp{} }

package fakes

import (
	"context"
	"sync"

	"google.golang.org/grpc/metadata"

	authpb "fim/app/auth/rpc/pb"
	userpb "fim/app/user/rpc/pb"
)

// GatewayAuth is a scriptable AuthClient double for gateway tests.
type GatewayAuth struct {
	mu           sync.Mutex
	RegisterResp *authpb.RegisterResp
	LoginResp    *authpb.LoginResp
	RefreshResp  *authpb.RefreshResp
	ListResp     *authpb.ListSessionsResp
	TicketResp   *authpb.CreateWsTicketResp
	CheckResp    *authpb.CheckTokenResp
	Err          error
	CheckErr     error
	LastLogin    authpb.LoginReq
	LastRefresh  authpb.RefreshReq
	LastLogout   authpb.LogoutReq
	LastTicket   authpb.CreateWsTicketReq
	LastKick     authpb.KickSessionReq
	LastList     authpb.ListSessionsReq
}

func (f *GatewayAuth) fail() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Err
}

// Register returns RegisterResp or Err.
func (f *GatewayAuth) Register(_ context.Context, _ *authpb.RegisterReq) (*authpb.RegisterResp, error) {
	if err := f.fail(); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.RegisterResp != nil {
		return f.RegisterResp, nil
	}
	return &authpb.RegisterResp{}, nil
}

// Login records the request and returns LoginResp or Err.
func (f *GatewayAuth) Login(_ context.Context, req *authpb.LoginReq) (*authpb.LoginResp, error) {
	f.mu.Lock()
	f.LastLogin = *req
	f.mu.Unlock()
	if err := f.fail(); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.LoginResp != nil {
		return f.LoginResp, nil
	}
	return &authpb.LoginResp{}, nil
}

// Refresh records the request and returns RefreshResp or Err.
func (f *GatewayAuth) Refresh(_ context.Context, req *authpb.RefreshReq) (*authpb.RefreshResp, error) {
	f.mu.Lock()
	f.LastRefresh = *req
	f.mu.Unlock()
	if err := f.fail(); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.RefreshResp != nil {
		return f.RefreshResp, nil
	}
	return &authpb.RefreshResp{}, nil
}

// Logout records the request and returns Err when set.
func (f *GatewayAuth) Logout(_ context.Context, req *authpb.LogoutReq) (*authpb.LogoutResp, error) {
	f.mu.Lock()
	f.LastLogout = *req
	f.mu.Unlock()
	if err := f.fail(); err != nil {
		return nil, err
	}
	return &authpb.LogoutResp{}, nil
}

// ListSessions records the request and returns ListResp or Err.
func (f *GatewayAuth) ListSessions(_ context.Context, req *authpb.ListSessionsReq) (*authpb.ListSessionsResp, error) {
	f.mu.Lock()
	f.LastList = *req
	f.mu.Unlock()
	if err := f.fail(); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ListResp != nil {
		return f.ListResp, nil
	}
	return &authpb.ListSessionsResp{}, nil
}

// KickSession records the request and returns Err when set.
func (f *GatewayAuth) KickSession(_ context.Context, req *authpb.KickSessionReq) (*authpb.KickSessionResp, error) {
	f.mu.Lock()
	f.LastKick = *req
	f.mu.Unlock()
	if err := f.fail(); err != nil {
		return nil, err
	}
	return &authpb.KickSessionResp{}, nil
}

// CreateWsTicket records the request and returns TicketResp or Err.
func (f *GatewayAuth) CreateWsTicket(_ context.Context, req *authpb.CreateWsTicketReq) (*authpb.CreateWsTicketResp, error) {
	f.mu.Lock()
	f.LastTicket = *req
	f.mu.Unlock()
	if err := f.fail(); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.TicketResp != nil {
		return f.TicketResp, nil
	}
	return &authpb.CreateWsTicketResp{}, nil
}

// CheckToken returns CheckResp (or CheckErr) for session fallback tests.
func (f *GatewayAuth) CheckToken(_ context.Context, _ *authpb.CheckTokenReq) (*authpb.CheckTokenResp, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.CheckErr != nil {
		return nil, f.CheckErr
	}
	if f.CheckResp != nil {
		return f.CheckResp, nil
	}
	return &authpb.CheckTokenResp{}, nil
}

// GatewayUsers is a scriptable UserClient double for gateway tests.
type GatewayUsers struct {
	mu           sync.Mutex
	GetResp      *userpb.GetUserResp
	UpdateResp   *userpb.UpdateUserResp
	Err          error
	LastGetID    int64
	LastUpdate   userpb.UpdateUserReq
	LastMetadata metadata.MD
	Social       GatewayUsersSocial
}

func (f *GatewayUsers) fail() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Err
}

// GetUser records id/outgoing metadata and returns GetResp or Err.
func (f *GatewayUsers) GetUser(ctx context.Context, req *userpb.GetUserReq) (*userpb.GetUserResp, error) {
	f.mu.Lock()
	f.LastGetID = req.UserID
	f.LastMetadata, _ = metadata.FromOutgoingContext(ctx)
	f.mu.Unlock()
	if err := f.fail(); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.GetResp != nil {
		return f.GetResp, nil
	}
	return &userpb.GetUserResp{User: &userpb.UserDTO{UserID: req.UserID, Account: "account", Nickname: "user"}}, nil
}

// UpdateUser records the request and returns UpdateResp or Err.
func (f *GatewayUsers) UpdateUser(ctx context.Context, req *userpb.UpdateUserReq) (*userpb.UpdateUserResp, error) {
	f.mu.Lock()
	f.LastUpdate = *req
	f.LastMetadata, _ = metadata.FromOutgoingContext(ctx)
	f.mu.Unlock()
	if err := f.fail(); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.UpdateResp != nil {
		return f.UpdateResp, nil
	}
	return &userpb.UpdateUserResp{}, nil
}

// CreateUser returns Err when set (unused by M1 gateway handlers).
func (f *GatewayUsers) CreateUser(_ context.Context, _ *userpb.CreateUserReq) (*userpb.CreateUserResp, error) {
	if err := f.fail(); err != nil {
		return nil, err
	}
	return &userpb.CreateUserResp{}, nil
}

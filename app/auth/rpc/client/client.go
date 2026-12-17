// Package client is the typed Auth RPC client used by gateway and tests.
package client

import (
	"context"
	"time"

	"google.golang.org/grpc"

	authpb "fim/app/auth/rpc/pb"
	"fim/pkg/rpcx"
)

// Client calls fim.auth.Auth over go-zero zRPC + JSON codec.
type Client struct {
	conn *grpc.ClientConn
}

// New dials the direct endpoints.
func New(endpoints []string, timeout time.Duration) (*Client, error) {
	conn, cleanup, err := rpcx.Dial(endpoints, timeout)
	if err != nil {
		return nil, err
	}
	_ = cleanup
	return &Client{conn: conn}, nil
}

// Close closes the underlying connection.
func (c *Client) Close() error { return c.conn.Close() }

// Register creates an account and profile.
func (c *Client) Register(ctx context.Context, req *authpb.RegisterReq) (*authpb.RegisterResp, error) {
	resp := &authpb.RegisterResp{}
	if err := rpcx.Call(ctx, c.conn, authpb.MethodRegister, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// Login authenticates and creates a session.
func (c *Client) Login(ctx context.Context, req *authpb.LoginReq) (*authpb.LoginResp, error) {
	resp := &authpb.LoginResp{}
	if err := rpcx.Call(ctx, c.conn, authpb.MethodLogin, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// Refresh rotates the refresh token.
func (c *Client) Refresh(ctx context.Context, req *authpb.RefreshReq) (*authpb.RefreshResp, error) {
	resp := &authpb.RefreshResp{}
	if err := rpcx.Call(ctx, c.conn, authpb.MethodRefresh, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// Logout logs out the current device session.
func (c *Client) Logout(ctx context.Context, req *authpb.LogoutReq) (*authpb.LogoutResp, error) {
	resp := &authpb.LogoutResp{}
	if err := rpcx.Call(ctx, c.conn, authpb.MethodLogout, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// ListSessions lists active sessions of the user.
func (c *Client) ListSessions(ctx context.Context, req *authpb.ListSessionsReq) (*authpb.ListSessionsResp, error) {
	resp := &authpb.ListSessionsResp{}
	if err := rpcx.Call(ctx, c.conn, authpb.MethodListSessions, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// KickSession revokes a device's sessions.
func (c *Client) KickSession(ctx context.Context, req *authpb.KickSessionReq) (*authpb.KickSessionResp, error) {
	resp := &authpb.KickSessionResp{}
	if err := rpcx.Call(ctx, c.conn, authpb.MethodKickSession, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// CreateWsTicket issues a one-time WS ticket.
func (c *Client) CreateWsTicket(ctx context.Context, req *authpb.CreateWsTicketReq) (*authpb.CreateWsTicketResp, error) {
	resp := &authpb.CreateWsTicketResp{}
	if err := rpcx.Call(ctx, c.conn, authpb.MethodCreateWsTicket, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// CheckToken is the session check fallback.
func (c *Client) CheckToken(ctx context.Context, req *authpb.CheckTokenReq) (*authpb.CheckTokenResp, error) {
	resp := &authpb.CheckTokenResp{}
	if err := rpcx.Call(ctx, c.conn, authpb.MethodCheckToken, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// BanAccount bans or unbans an account.
func (c *Client) BanAccount(ctx context.Context, req *authpb.BanAccountReq) (*authpb.BanAccountResp, error) {
	resp := &authpb.BanAccountResp{}
	if err := rpcx.Call(ctx, c.conn, authpb.MethodBanAccount, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}
